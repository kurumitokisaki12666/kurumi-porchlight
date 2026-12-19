'use strict';

/**
 * 租户监督进程：每位用户一个子进程跑 tenant-runtime（原 tg-porchlight 代码，
 * 不改逻辑），env 注入 BOT_TOKEN / ADMIN_ID / DB_PATH，数据与日志按租户隔离。
 * 崩溃退避重启；Token 被吊销（401）则停下并通知主人，不无限重启。
 * 子进程输出写租户日志前会抹掉 Token。
 */

const fs = require('node:fs');
const path = require('node:path');
const { spawn } = require('node:child_process');

const MAX_CONSECUTIVE_FAILS = 5;
const STABLE_MS = 60_000;

class Supervisor {
  constructor({ runtimeEntry, dataDir, onTenantError = () => {}, spawnImpl = spawn, nodeBin = process.execPath }) {
    this.runtimeEntry = runtimeEntry;
    this.dataDir = dataDir;
    this.onTenantError = onTenantError;
    this.spawnImpl = spawnImpl;
    this.nodeBin = nodeBin;
    this.procs = new Map(); // ownerId -> { child, token, fails, intentional, stableTimer, restartTimer, tail }
  }

  tenantDir(ownerId) { return path.join(this.dataDir, 'tenants', String(ownerId)); }
  isRunning(ownerId) { return !!this.procs.get(ownerId)?.child; }

  start(ownerId, token) {
    if (this.isRunning(ownerId)) return false;
    const dir = this.tenantDir(ownerId);
    fs.mkdirSync(dir, { recursive: true });
    const logStream = fs.createWriteStream(path.join(dir, 'tenant.log'), { flags: 'a' });
    const state = this.procs.get(ownerId) || { fails: 0 };
    Object.assign(state, { token, intentional: false, tail: '' });
    this.procs.set(ownerId, state);

    const child = this.spawnImpl(this.nodeBin, [this.runtimeEntry], {
      cwd: path.dirname(path.dirname(this.runtimeEntry)),
      env: {
        ...process.env,
        BOT_TOKEN: token,
        ADMIN_ID: String(ownerId),
        DB_PATH: path.join(dir, 'bot.db'),
      },
      stdio: ['ignore', 'pipe', 'pipe'],
    });
    state.child = child;

    const scrub = (buf) => String(buf).split(token).join('<token>');
    const onData = (buf) => {
      const text = scrub(buf);
      state.tail = (state.tail + text).slice(-4000);
      logStream.write(text);
    };
    child.stdout?.on('data', onData);
    child.stderr?.on('data', onData);

    state.stableTimer = setTimeout(() => { state.fails = 0; }, STABLE_MS);
    state.stableTimer.unref?.();

    child.on('exit', (code, signal) => {
      clearTimeout(state.stableTimer);
      logStream.end();
      state.child = null;
      if (state.intentional) return;
      const unauthorized = /401|Unauthorized/i.test(state.tail);
      if (unauthorized) {
        this.onTenantError(ownerId, 'unauthorized', '你的分身 Token 已失效或被吊销，她已消散待修复。请在 @BotFather 重新生成 Token 后用「更换 Token」重新召唤。');
        return;
      }
      state.fails += 1;
      if (state.fails > MAX_CONSECUTIVE_FAILS) {
        this.onTenantError(ownerId, 'crash_loop', `你的分身连续苏醒失败 ${state.fails} 次，已停止自动重启。请检查 Token 后用菜单重新唤醒，或联系站长。`);
        return;
      }
      const delay = Math.min(60_000, 2000 * 2 ** (state.fails - 1));
      logStream.write(`[supervisor] 租户进程退出 code=${code} signal=${signal}，${delay / 1000}s 后重启（第 ${state.fails} 次）\n`);
      state.restartTimer = setTimeout(() => {
        if (!state.intentional) this.start(ownerId, state.token);
      }, delay);
      state.restartTimer.unref?.();
    });
    return true;
  }

  async stop(ownerId) {
    const state = this.procs.get(ownerId);
    if (!state) return;
    state.intentional = true;
    clearTimeout(state.restartTimer);
    clearTimeout(state.stableTimer);
    const child = state.child;
    this.procs.delete(ownerId);
    if (!child) return;
    await new Promise((resolve) => {
      const killTimer = setTimeout(() => { try { child.kill('SIGKILL'); } catch { /* 已退出 */ } }, 5000);
      killTimer.unref?.();
      child.once('exit', () => { clearTimeout(killTimer); resolve(); });
      try { child.kill('SIGTERM'); } catch { clearTimeout(killTimer); resolve(); }
    });
  }

  async restart(ownerId, token) {
    await this.stop(ownerId);
    return this.start(ownerId, token);
  }

  async stopAll() {
    await Promise.all([...this.procs.keys()].map((id) => this.stop(id)));
  }
}

module.exports = { Supervisor, MAX_CONSECUTIVE_FAILS };
