'use strict';

/**
 * 租户监督进程：每位用户一个子进程跑 tenant-runtime，仅通过白名单 env 注入
 * BOT_TOKEN / ADMIN_ID / DB_PATH（绝不透传 PLATFORM_SECRET / HOST_BOT_TOKEN）。
 *
 * 特性：
 *  - 按行缓冲正则脱敏日志 + 5 MB 自动轮转（保留 1 份 .old）
 *  - 子进程内存上限（--max-old-space-size）
 *  - 精准 401 Unauthorized 判定（避免用户 ID 含 401 误杀）
 *  - 每租户串行操作锁，防止并发启停产生双实例 409 冲突
 */

const fs = require('node:fs');
const path = require('node:path');
const { spawn } = require('node:child_process');
const { redactToken } = require('./token');

const MAX_CONSECUTIVE_FAILS = 5;
const STABLE_MS = 60_000;
const MAX_LOG_BYTES = 5 * 1024 * 1024; // 单租户日志上限 5 MB
const TENANT_MAX_HEAP_MB = 160;
const UNAUTHORIZED_RE = /(?:401:\s*Unauthorized|error_code["']?\s*[:=]\s*401|Call to '[^']+' failed!\s*\(401)/i;

const ENV_ALLOWLIST = [
  'PATH', 'Path', 'HOME', 'USERPROFILE', 'SYSTEMROOT', 'SystemRoot',
  'COMSPEC', 'ComSpec', 'LANG', 'LC_ALL', 'TZ', 'NODE_ENV',
];

function buildTenantEnv({ token, ownerId, dir, extraEnv = {} }) {
  const env = {};
  for (const key of ENV_ALLOWLIST) {
    if (process.env[key] !== undefined) env[key] = process.env[key];
  }
  return {
    ...env,
    ...extraEnv,
    BOT_TOKEN: token,
    ADMIN_ID: String(ownerId),
    DB_PATH: path.join(dir, 'bot.db'),
    TMPDIR: dir,
    TMP: dir,
    TEMP: dir,
  };
}

function assertValidOwnerId(ownerId) {
  const n = Number(ownerId);
  if (!Number.isSafeInteger(n) || n <= 0) {
    throw new Error(`非法 ownerId: ${ownerId}`);
  }
  return n;
}

class Supervisor {
  constructor({
    runtimeEntry,
    dataDir,
    onTenantError = () => {},
    spawnImpl = spawn,
    nodeBin = process.execPath,
    extraEnv = {},
    maxLogBytes = MAX_LOG_BYTES,
  }) {
    this.runtimeEntry = runtimeEntry;
    this.dataDir = dataDir;
    this.onTenantError = onTenantError;
    this.spawnImpl = spawnImpl;
    this.nodeBin = nodeBin;
    this.extraEnv = extraEnv;
    this.maxLogBytes = maxLogBytes;
    this.procs = new Map(); // ownerId -> state
    this.locks = new Map(); // ownerId -> Promise chain
  }

  tenantDir(ownerId) {
    const id = assertValidOwnerId(ownerId);
    return path.join(this.dataDir, 'tenants', String(id));
  }

  isRunning(ownerId) {
    return !!this.procs.get(Number(ownerId))?.child;
  }

  /** 按 ownerId 串行化启停操作，避免并发 stop/start 产生双实例 */
  _enqueue(ownerId, fn) {
    const id = assertValidOwnerId(ownerId);
    const prev = this.locks.get(id) || Promise.resolve();
    const next = prev.then(fn, fn);
    const tracked = next.finally(() => {
      if (this.locks.get(id) === tracked) this.locks.delete(id);
    });
    this.locks.set(id, tracked);
    return next;
  }

  _rotateLogIfNeeded(logPath) {
    try {
      if (fs.existsSync(logPath) && fs.statSync(logPath).size >= this.maxLogBytes) {
        fs.renameSync(logPath, `${logPath}.old`);
      }
    } catch { /* 轮转失败不阻塞启动 */ }
  }

  start(ownerId, token) {
    const id = assertValidOwnerId(ownerId);
    return this._startNow(id, token);
  }

  _startNow(id, token) {
    if (this.isRunning(id)) return false;
    const dir = this.tenantDir(id);
    fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
    const logPath = path.join(dir, 'tenant.log');
    this._rotateLogIfNeeded(logPath);

    let logStream = fs.createWriteStream(logPath, { flags: 'a', mode: 0o600 });
    let logBytes = 0;
    try { logBytes = fs.existsSync(logPath) ? fs.statSync(logPath).size : 0; } catch { /* 忽略 */ }
    let streamClosed = false;

    const attachStreamError = (s) => {
      s.on('error', (err) => {
        console.error(`[supervisor] 租户 ${id} 日志流错误:`, err.message);
      });
    };
    attachStreamError(logStream);

    const writeLog = (text) => {
      if (streamClosed || !text) return;
      const bytes = Buffer.byteLength(text, 'utf8');
      if (logBytes + bytes > this.maxLogBytes) {
        try {
          logStream.end();
          this._rotateLogIfNeeded(logPath);
          logStream = fs.createWriteStream(logPath, { flags: 'a', mode: 0o600 });
          attachStreamError(logStream);
          logBytes = 0;
        } catch { /* 忽略轮转错误 */ }
      }
      logBytes += bytes;
      logStream.write(text);
    };

    const closeLog = () => {
      if (streamClosed) return;
      streamClosed = true;
      try { logStream.end(); } catch { /* 忽略 */ }
    };

    const state = this.procs.get(id) || { fails: 0 };
    clearTimeout(state.restartTimer);
    clearTimeout(state.stableTimer);
    Object.assign(state, { token, intentional: false, tail: '' });
    this.procs.set(id, state);

    const child = this.spawnImpl(
      this.nodeBin,
      [`--max-old-space-size=${TENANT_MAX_HEAP_MB}`, this.runtimeEntry],
      {
        cwd: path.dirname(path.dirname(this.runtimeEntry)),
        env: buildTenantEnv({ token, ownerId: id, dir, extraEnv: this.extraEnv }),
        stdio: ['ignore', 'pipe', 'pipe'],
      }
    );
    state.child = child;

    // 按行缓冲后再脱敏，避免 Token 跨 Buffer chunk 边界漏抹
    let lineBuf = '';
    const flushLines = (final = false) => {
      if (!lineBuf) return;
      if (final) {
        const cleaned = redactToken(lineBuf, token);
        state.tail = (state.tail + cleaned).slice(-4000);
        writeLog(cleaned);
        lineBuf = '';
        return;
      }
      const idx = lineBuf.lastIndexOf('\n');
      if (idx === -1) {
        // 单行过长时兜底截断落盘，防止内存积压
        if (lineBuf.length > 2048) {
          const cleaned = redactToken(lineBuf, token);
          state.tail = (state.tail + cleaned).slice(-4000);
          writeLog(cleaned);
          lineBuf = '';
        }
        return;
      }
      const complete = lineBuf.slice(0, idx + 1);
      lineBuf = lineBuf.slice(idx + 1);
      const cleaned = redactToken(complete, token);
      state.tail = (state.tail + cleaned).slice(-4000);
      writeLog(cleaned);
    };

    const onData = (buf) => {
      lineBuf += String(buf);
      flushLines(false);
    };
    child.stdout?.on('data', onData);
    child.stderr?.on('data', onData);

    state.stableTimer = setTimeout(() => { state.fails = 0; }, STABLE_MS);
    state.stableTimer.unref?.();

    let handledExit = false;
    const handleExit = (code, signal, spawnErr) => {
      if (handledExit) return;
      handledExit = true;
      clearTimeout(state.stableTimer);
      flushLines(true);
      if (spawnErr) {
        const msg = `[supervisor] 启动子进程失败: ${redactToken(spawnErr.message, token)}\n`;
        state.tail = (state.tail + msg).slice(-4000);
        writeLog(msg);
      }
      state.child = null;

      if (state.intentional) {
        closeLog();
        return;
      }

      if (UNAUTHORIZED_RE.test(state.tail)) {
        writeLog('[supervisor] 检测到 401 Unauthorized，停止自动重启并通知主人\n');
        closeLog();
        this.onTenantError(
          id,
          'unauthorized',
          '你的分身 Token 已失效或被吊销，她已消散待修复。请在 @BotFather 重新生成 Token 后用「更换 Token」重新召唤。'
        );
        return;
      }

      state.fails += 1;
      if (state.fails > MAX_CONSECUTIVE_FAILS) {
        writeLog(`[supervisor] 连续失败 ${state.fails} 次，停止自动重启\n`);
        closeLog();
        this.onTenantError(
          id,
          'crash_loop',
          `你的分身连续苏醒失败 ${state.fails} 次，已停止自动重启。请检查 Token 后用菜单重新唤醒，或联系站长。`
        );
        return;
      }

      const delay = Math.min(60_000, 2000 * 2 ** (state.fails - 1));
      // 关键修复：先写入退避日志，再关闭 logStream，杜绝 ERR_STREAM_WRITE_AFTER_END
      writeLog(`[supervisor] 租户进程退出 code=${code} signal=${signal}，${delay / 1000}s 后重启（第 ${state.fails} 次）\n`);
      closeLog();

      state.restartTimer = setTimeout(() => {
        if (!state.intentional) this._startNow(id, state.token);
      }, delay);
      state.restartTimer.unref?.();
    };

    child.on('error', (err) => handleExit(-1, null, err));
    child.on('exit', (code, signal) => handleExit(code, signal, null));
    return true;
  }

  stop(ownerId) {
    return this._enqueue(ownerId, () => this._stopNow(assertValidOwnerId(ownerId)));
  }

  async _stopNow(id) {
    const state = this.procs.get(id);
    if (!state) return;
    state.intentional = true;
    clearTimeout(state.restartTimer);
    clearTimeout(state.stableTimer);
    const child = state.child;
    if (!child) {
      this.procs.delete(id);
      return;
    }
    await new Promise((resolve) => {
      let done = false;
      const finish = () => {
        if (done) return;
        done = true;
        clearTimeout(killTimer);
        resolve();
      };
      const killTimer = setTimeout(() => {
        try { child.kill('SIGKILL'); } catch { /* 已退出 */ }
        // 兜底防止极端情况下 exit 事件未触发导致永久挂起
        setTimeout(finish, 500).unref?.();
      }, 5000);
      killTimer.unref?.();
      child.once('exit', finish);
      try { child.kill('SIGTERM'); } catch { finish(); }
    });
    if (this.procs.get(id) === state) this.procs.delete(id);
  }

  restart(ownerId, token) {
    const id = assertValidOwnerId(ownerId);
    return this._enqueue(id, async () => {
      await this._stopNow(id);
      return this._startNow(id, token);
    });
  }

  async stopAll() {
    await Promise.all([...this.procs.keys()].map((id) => this.stop(id)));
  }
}

module.exports = { Supervisor, MAX_CONSECUTIVE_FAILS, UNAUTHORIZED_RE, buildTenantEnv };
