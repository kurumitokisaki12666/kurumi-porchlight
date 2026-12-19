'use strict';

const { test } = require('node:test');
const assert = require('node:assert/strict');
const { EventEmitter } = require('node:events');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { createCipher } = require('../src/crypto');
const { extractToken, isValidTokenFormat, redactToken, getMe } = require('../src/token');
const { buildChallenge, judgeChallenge } = require('../src/captcha');
const { homeView, myView, bindView, helpView } = require('../src/host');
const { PlatformDB } = require('../src/db');
const { attemptBind } = require('../src/bind');
const { Supervisor, UNAUTHORIZED_RE, buildTenantEnv } = require('../src/supervisor');

const SECRET = 'test-secret-at-least-16-chars';
const TOKEN_A = '111111111:AAEaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
const TOKEN_B = '222222222:BBFbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb';
const TOKEN_C = '333333333:CCGcccccccccccccccccccccccccccccccc';

function freshDb() { return new PlatformDB(':memory:'); }
function verifiedUser(db, id) {
  db.upsertUser(id, 'u' + id);
  db.db.prepare('UPDATE users SET verified_until = ? WHERE user_id = ?').run(Date.now() + 3600_000, id);
}
const okGetMe = (id, username) => async () => ({ ok: true, bot: { id, username, firstName: username } });

function makeFakeChild() {
  const child = new EventEmitter();
  child.stdout = new EventEmitter();
  child.stderr = new EventEmitter();
  child.killedWith = [];
  child.kill = (sig) => {
    child.killedWith.push(sig);
    setImmediate(() => child.emit('exit', 0, sig));
  };
  return child;
}

test('crypto: 加密解密往返，密文不含明文，错密钥解不开', () => {
  const cipher = createCipher(SECRET);
  const enc = cipher.encrypt(TOKEN_A);
  assert.ok(!enc.includes(TOKEN_A));
  assert.equal(cipher.decrypt(enc), TOKEN_A);
  assert.throws(() => createCipher('another-secret-16-chars!!').decrypt(enc));
  assert.throws(() => createCipher('short'));
});

test('token: 格式校验、提取与错误文案脱敏', async () => {
  assert.ok(isValidTokenFormat(TOKEN_A));
  assert.ok(!isValidTokenFormat('hello'));
  assert.ok(!isValidTokenFormat('123:short'));
  assert.equal(extractToken(`我的 token 是 ${TOKEN_A} 谢谢`), TOKEN_A);
  assert.equal(extractToken('没有 token'), null);

  const rawErr = `request to https://api.telegram.org/bot${TOKEN_A}/getMe failed`;
  assert.ok(!redactToken(rawErr, TOKEN_A).includes(TOKEN_A));

  const net = await getMe(TOKEN_A, async () => { throw new Error(rawErr); });
  assert.equal(net.reason, 'network');
  assert.ok(!net.message.includes(TOKEN_A), 'getMe error message must redact token');
});

test('getMe: mock 成功 / 401', async () => {
  const ok = await getMe(TOKEN_A, async () => ({
    ok: true, status: 200,
    json: async () => ({ ok: true, result: { id: 111, is_bot: true, username: 'a_bot', first_name: 'A' } }),
  }));
  assert.deepEqual(ok, { ok: true, bot: { id: 111, username: 'a_bot', firstName: 'A' } });

  const unauth = await getMe(TOKEN_A, async () => ({
    ok: false, status: 401, json: async () => ({ ok: false, error_code: 401 }),
  }));
  assert.equal(unauth.reason, 'unauthorized');
});

test('bind: 成功绑定、未验证/格式错/无效Token/限绑/换Token/上限/封禁', async () => {
  const db = freshDb();
  const cipher = createCipher(SECRET);
  db.upsertUser(100, 'a');
  let r = await attemptBind({ db, cipher, ownerId: 100, token: TOKEN_A, getMe: okGetMe(111, 'a_bot'), maxTenants: 25 });
  assert.equal(r.code, 'not_verified');

  verifiedUser(db, 100); verifiedUser(db, 200); verifiedUser(db, 300);
  r = await attemptBind({ db, cipher, ownerId: 100, token: 'garbage', getMe: okGetMe(111, 'a_bot'), maxTenants: 25 });
  assert.equal(r.code, 'bad_format');

  r = await attemptBind({
    db, cipher, ownerId: 100, token: TOKEN_A, maxTenants: 25,
    getMe: async () => ({ ok: false, reason: 'unauthorized', message: 'x' }),
  });
  assert.equal(r.code, 'invalid_token');

  r = await attemptBind({ db, cipher, ownerId: 100, token: TOKEN_A, getMe: okGetMe(111, 'a_bot'), maxTenants: 25 });
  assert.ok(r.ok);
  assert.equal(r.tenant.clone_no, 1);
  assert.equal(cipher.decrypt(r.tenant.token_enc), TOKEN_A);

  r = await attemptBind({ db, cipher, ownerId: 100, token: TOKEN_B, getMe: okGetMe(222, 'b_bot'), maxTenants: 25 });
  assert.equal(r.code, 'already_has');

  r = await attemptBind({ db, cipher, ownerId: 200, token: TOKEN_A, getMe: okGetMe(111, 'a_bot'), maxTenants: 25 });
  assert.equal(r.code, 'bot_taken');

  r = await attemptBind({ db, cipher, ownerId: 100, token: TOKEN_B, getMe: okGetMe(222, 'b_bot'), maxTenants: 25, replace: true });
  assert.ok(r.ok && r.replaced);
  assert.equal(r.tenant.clone_no, 1);

  db.setBanned(300, true);
  r = await attemptBind({ db, cipher, ownerId: 300, token: TOKEN_C, getMe: okGetMe(333, 'c_bot'), maxTenants: 25 });
  assert.equal(r.code, 'banned');
  db.close();
});

test('bind: 并发绑定严格遵守 maxTenants（无 TOCTOU 突破上限）', async () => {
  const db = freshDb();
  const cipher = createCipher(SECRET);
  verifiedUser(db, 100);
  verifiedUser(db, 200);
  const delayedGetMe = (id, username) => async () => {
    await new Promise((r) => setTimeout(r, 20));
    return { ok: true, bot: { id, username, firstName: username } };
  };
  const [r1, r2] = await Promise.all([
    attemptBind({ db, cipher, ownerId: 100, token: TOKEN_A, getMe: delayedGetMe(111, 'a_bot'), maxTenants: 1 }),
    attemptBind({ db, cipher, ownerId: 200, token: TOKEN_B, getMe: delayedGetMe(222, 'b_bot'), maxTenants: 1 }),
  ]);
  const oks = [r1, r2].filter((r) => r.ok);
  const fulls = [r1, r2].filter((r) => r.code === 'full');
  assert.equal(oks.length, 1, 'only 1 concurrent bind should succeed when maxTenants=1');
  assert.equal(fulls.length, 1, 'second concurrent bind must get full');
  assert.equal(db.countTenants(), 1);
  db.close();
});

test('captcha: 两题型出题、判答与防伪造回调', () => {
  for (const kind of ['math', 'emoji']) {
    for (let i = 0; i < 60; i++) {
      const c = buildChallenge({ kind });
      assert.equal(c.kind, kind);
      const flat = c.keyboard.flat();
      assert.equal(flat.filter((b) => b.callback_data === 'vf:skip').length, 1);
      if (kind === 'math') {
        const opts = flat.filter((b) => b.callback_data.startsWith('vf:m:'));
        assert.equal(opts.length, 4);
        assert.ok(opts.some((b) => b.callback_data === `vf:m:${c.answer}`));
      }
    }
  }
  assert.equal(judgeChallenge({ kind: 'math', answer: '7' }, 'vf:m:7'), 'ok');
  assert.equal(judgeChallenge({ kind: 'math', answer: '7' }, 'vf:m:8'), 'wrong');
  assert.equal(judgeChallenge({ kind: 'emoji', answer: '3' }, 'vf:e:3'), 'ok');
  assert.equal(judgeChallenge({ kind: 'math', answer: '7' }, 'vf:ok'), 'mismatch');
  assert.equal(judgeChallenge({ kind: 'math', answer: '7' }, 'vf:e:1'), 'mismatch');
  assert.equal(judgeChallenge(null, 'vf:ok'), 'mismatch');
  assert.equal(judgeChallenge({ kind: 'math', answer: '7' }, 'vf:skip'), 'skip');
});

test('db: 验证锁定、重置与旧库迁移', () => {
  const db = freshDb();
  db.upsertUser(1, 'a');
  db.setChallengeKind(1, 'emoji', '3');
  assert.deepEqual(db.getChallenge(1), { kind: 'emoji', answer: '3' });
  db.markVerified(1);
  assert.ok(db.isVerified(1));

  db.upsertUser(2, 'b');
  for (let i = 0; i < 4; i++) assert.equal(db.recordVerifyFail(2).lockedUntil, 0);
  assert.ok(db.recordVerifyFail(2).lockedUntil > Date.now());
  db.setBanned(2, true);
  db.setBanned(2, false);
  assert.equal(db.getUser(2).verify_locked_until, 0);

  db.resetVerification(1);
  assert.ok(!db.isVerified(1));
  db.close();
});

test('supervisor: 环境变量白名单不透传主密钥、崩溃不抛 WRITE_AFTER_END、精准 401、跨 chunk 脱敏', async () => {
  const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), 'porchlight-sup-'));
  const oldSecret = process.env.PLATFORM_SECRET;
  const oldHost = process.env.HOST_BOT_TOKEN;
  process.env.PLATFORM_SECRET = 'super-secret-master-key-12345';
  process.env.HOST_BOT_TOKEN = TOKEN_C;

  try {
    // 1. Env allowlist check
    const env = buildTenantEnv({ token: TOKEN_A, ownerId: 1001, dir: tmpDir });
    assert.equal(env.BOT_TOKEN, TOKEN_A);
    assert.equal(env.ADMIN_ID, '1001');
    assert.equal(env.PLATFORM_SECRET, undefined, 'must NOT leak PLATFORM_SECRET');
    assert.equal(env.HOST_BOT_TOKEN, undefined, 'must NOT leak HOST_BOT_TOKEN');

    // 2. UNAUTHORIZED_RE must NOT match user ID containing 401, MUST match 401: Unauthorized
    assert.equal(UNAUTHORIZED_RE.test('[msg] chat=140123456 from=140123456 [访客]\n'), false);
    assert.equal(UNAUTHORIZED_RE.test("Call to 'getMe' failed! (401: Unauthorized)"), true);

    // 3. Crash backoff writes log cleanly BEFORE closing stream + scrubs split token across chunks
    const children = [];
    const errors = [];
    const sup = new Supervisor({
      runtimeEntry: path.join(tmpDir, 'tenant-runtime', 'src', 'index.js'),
      dataDir: tmpDir,
      onTenantError: (ownerId, kind) => errors.push({ ownerId, kind }),
      spawnImpl: (_bin, args, opts) => {
        assert.ok(args.some((a) => a.startsWith('--max-old-space-size=')));
        assert.equal(opts.env.PLATFORM_SECRET, undefined);
        const ch = makeFakeChild();
        children.push(ch);
        return ch;
      },
    });

    sup.start(1001, TOKEN_A);
    // Split TOKEN_A across two chunks + include chat=140123456
    children[0].stdout.emit('data', Buffer.from(`[msg] chat=140123456 err=${TOKEN_A.slice(0, 15)}`));
    children[0].stdout.emit('data', Buffer.from(`${TOKEN_A.slice(15)}\n`));
    // Simulate unexpected crash -> must NOT throw ERR_STREAM_WRITE_AFTER_END and must NOT misclassify as 401
    children[0].emit('exit', 1, null);
    await new Promise((r) => setTimeout(r, 30));
    assert.equal(errors.length, 0, 'chat=140123456 must not trigger 401 unauthorized');

    await sup.stop(1001);
    const logContent = fs.readFileSync(path.join(sup.tenantDir(1001), 'tenant.log'), 'utf8');
    assert.ok(!logContent.includes(TOKEN_A), 'split token must be scrubbed in tenant.log');
    assert.ok(logContent.includes('<token>'));
    assert.ok(logContent.includes('租户进程退出 code=1'));

    // 4. Real 401 Unauthorized triggers onTenantError('unauthorized')
    sup.start(1002, TOKEN_B);
    children[1].stderr.emit('data', Buffer.from("GrammyError: Call to 'getUpdates' failed! (401: Unauthorized)\n"));
    children[1].emit('exit', 1, null);
    await new Promise((r) => setTimeout(r, 20));
    assert.deepEqual(errors, [{ ownerId: 1002, kind: 'unauthorized' }]);
  } finally {
    if (oldSecret === undefined) delete process.env.PLATFORM_SECRET; else process.env.PLATFORM_SECRET = oldSecret;
    if (oldHost === undefined) delete process.env.HOST_BOT_TOKEN; else process.env.HOST_BOT_TOKEN = oldHost;
    fs.rmSync(tmpDir, { recursive: true, force: true });
  }
});

test('面板视图：欢迎卡、我的分身、绑定引导、帮助页', async () => {
  const db = freshDb(); const cipher = createCipher(SECRET);
  const supervisor = { isRunning: () => true };
  const config = { maxTenants: 25 };
  verifiedUser(db, 100);

  let v = homeView({ db, supervisor, config, userId: 100 });
  assert.ok(v.text.includes('刻刻帝'));
  assert.ok(v.text.includes('0/25'));

  await attemptBind({ db, cipher, ownerId: 100, token: TOKEN_A, getMe: okGetMe(111, 'a_bot'), maxTenants: 25 });
  v = homeView({ db, supervisor, config, userId: 100 });
  assert.ok(v.text.includes('No.1'));
  assert.ok(v.text.includes('@a_bot'));

  v = myView({ db, supervisor, userId: 100 });
  assert.ok(JSON.stringify(v.kb).includes('https://t.me/a_bot'));

  v = bindView({ mode: 'bind', tenant: null });
  assert.ok(v.text.includes('90 天'));
  assert.ok(helpView().text.includes('使用说明'));
  db.close();
});
