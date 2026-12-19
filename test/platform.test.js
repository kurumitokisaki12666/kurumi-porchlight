'use strict';

const { test } = require('node:test');
const assert = require('node:assert/strict');
const { createCipher } = require('../src/crypto');
const { extractToken, isValidTokenFormat, getMe } = require('../src/token');
const { makeChallenge, checkAnswer, buildChallenge, judgeChallenge } = require('../src/captcha');
const { homeView, myView, bindView, helpView } = require('../src/host');
const { PlatformDB } = require('../src/db');
const { attemptBind } = require('../src/bind');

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

test('crypto: 加密解密往返，密文不含明文，错密钥解不开', () => {
  const cipher = createCipher(SECRET);
  const enc = cipher.encrypt(TOKEN_A);
  assert.ok(!enc.includes(TOKEN_A));
  assert.equal(cipher.decrypt(enc), TOKEN_A);
  assert.throws(() => createCipher('another-secret-16-chars!!').decrypt(enc));
  assert.throws(() => createCipher('short'));
});

test('token: 格式校验与从消息提取', () => {
  assert.ok(isValidTokenFormat(TOKEN_A));
  assert.ok(!isValidTokenFormat('hello'));
  assert.ok(!isValidTokenFormat('123:short'));
  assert.equal(extractToken(`我的 token 是 ${TOKEN_A} 谢谢`), TOKEN_A);
  assert.equal(extractToken('没有 token'), null);
});

test('getMe: mock 成功 / 401 / 网络错误', async () => {
  const ok = await getMe(TOKEN_A, async () => ({
    ok: true, status: 200,
    json: async () => ({ ok: true, result: { id: 111, is_bot: true, username: 'a_bot', first_name: 'A' } }),
  }));
  assert.deepEqual(ok, { ok: true, bot: { id: 111, username: 'a_bot', firstName: 'A' } });

  const unauth = await getMe(TOKEN_A, async () => ({
    ok: false, status: 401, json: async () => ({ ok: false, error_code: 401 }),
  }));
  assert.equal(unauth.reason, 'unauthorized');

  const net = await getMe(TOKEN_A, async () => { throw new Error('boom'); });
  assert.equal(net.reason, 'network');
});

test('captcha: 题目答案在选项中且唯一，判答正确', () => {
  for (let i = 0; i < 200; i++) {
    const ch = makeChallenge();
    assert.equal(ch.options.length, 4);
    assert.equal(new Set(ch.options).size, 4);
    assert.ok(ch.options.includes(ch.answer));
    assert.ok(checkAnswer(ch, ch.answer));
    assert.ok(!checkAnswer(ch, ch.answer + 999));
  }
});

test('db: 验证判答、失败锁定、过期', () => {
  const db = freshDb();
  db.upsertUser(1, 'a');
  db.setChallenge(1, 42);
  assert.equal(db.answerChallenge(1, 41), 'wrong');
  db.setChallenge(1, 42);
  assert.equal(db.answerChallenge(1, 42), 'ok');
  assert.ok(db.isVerified(1));

  db.upsertUser(2, 'b');
  for (let i = 0; i < 4; i++) { db.setChallenge(2, 1); assert.equal(db.answerChallenge(2, 2), 'wrong'); }
  db.setChallenge(2, 1);
  assert.equal(db.answerChallenge(2, 2), 'locked');
  db.setChallenge(2, 1);
  assert.equal(db.answerChallenge(2, 1), 'locked');

  db.upsertUser(3, 'c');
  const past = Date.now() - 10 * 60_000;
  db.setChallenge(3, 1, past);
  assert.equal(db.answerChallenge(3, 1), 'expired');
  db.close();
});

test('bind: 成功绑定，Token 加密落库', async () => {
  const db = freshDb(); const cipher = createCipher(SECRET);
  verifiedUser(db, 100);
  const r = await attemptBind({ db, cipher, ownerId: 100, token: TOKEN_A, getMe: okGetMe(111, 'a_bot'), maxTenants: 25 });
  assert.ok(r.ok);
  assert.equal(r.tenant.bot_username, 'a_bot');
  assert.ok(!r.tenant.token_enc.includes(TOKEN_A));
  assert.equal(cipher.decrypt(r.tenant.token_enc), TOKEN_A);
  db.close();
});

test('bind: 未验证 / 格式错 / Token 无效被拒', async () => {
  const db = freshDb(); const cipher = createCipher(SECRET);
  db.upsertUser(100, 'a');
  let r = await attemptBind({ db, cipher, ownerId: 100, token: TOKEN_A, getMe: okGetMe(111, 'a_bot'), maxTenants: 25 });
  assert.equal(r.code, 'not_verified');

  verifiedUser(db, 100);
  r = await attemptBind({ db, cipher, ownerId: 100, token: 'garbage', getMe: okGetMe(111, 'a_bot'), maxTenants: 25 });
  assert.equal(r.code, 'bad_format');

  r = await attemptBind({
    db, cipher, ownerId: 100, token: TOKEN_A, maxTenants: 25,
    getMe: async () => ({ ok: false, reason: 'unauthorized', message: 'x' }),
  });
  assert.equal(r.code, 'invalid_token');
  db.close();
});

test('bind: 每人限绑 1 个、同一 bot 不能被他人绑定、更换 Token 可行', async () => {
  const db = freshDb(); const cipher = createCipher(SECRET);
  verifiedUser(db, 100); verifiedUser(db, 200);
  await attemptBind({ db, cipher, ownerId: 100, token: TOKEN_A, getMe: okGetMe(111, 'a_bot'), maxTenants: 25 });

  let r = await attemptBind({ db, cipher, ownerId: 100, token: TOKEN_B, getMe: okGetMe(222, 'b_bot'), maxTenants: 25 });
  assert.equal(r.code, 'already_has');

  r = await attemptBind({ db, cipher, ownerId: 200, token: TOKEN_A, getMe: okGetMe(111, 'a_bot'), maxTenants: 25 });
  assert.equal(r.code, 'bot_taken');

  r = await attemptBind({ db, cipher, ownerId: 100, token: TOKEN_B, getMe: okGetMe(222, 'b_bot'), maxTenants: 25, replace: true });
  assert.ok(r.ok && r.replaced);
  assert.equal(db.getTenantByOwner(100).bot_username, 'b_bot');
  assert.equal(db.countTenants(), 1);
  db.close();
});

test('bind: 租户上限与封禁', async () => {
  const db = freshDb(); const cipher = createCipher(SECRET);
  verifiedUser(db, 100); verifiedUser(db, 200); verifiedUser(db, 300);
  await attemptBind({ db, cipher, ownerId: 100, token: TOKEN_A, getMe: okGetMe(111, 'a_bot'), maxTenants: 1 });
  let r = await attemptBind({ db, cipher, ownerId: 200, token: TOKEN_B, getMe: okGetMe(222, 'b_bot'), maxTenants: 1 });
  assert.equal(r.code, 'full');

  db.setBanned(300, true);
  r = await attemptBind({ db, cipher, ownerId: 300, token: TOKEN_C, getMe: okGetMe(333, 'c_bot'), maxTenants: 25 });
  assert.equal(r.code, 'banned');
  db.close();
});

test('分身编号：按绑定顺序递增，更换 Token 不换编号', async () => {
  const db = freshDb(); const cipher = createCipher(SECRET);
  verifiedUser(db, 100); verifiedUser(db, 200);
  const r1 = await attemptBind({ db, cipher, ownerId: 100, token: TOKEN_A, getMe: okGetMe(111, 'a_bot'), maxTenants: 25 });
  const r2 = await attemptBind({ db, cipher, ownerId: 200, token: TOKEN_B, getMe: okGetMe(222, 'b_bot'), maxTenants: 25 });
  assert.equal(r1.tenant.clone_no, 1);
  assert.equal(r2.tenant.clone_no, 2);
  const r3 = await attemptBind({ db, cipher, ownerId: 100, token: TOKEN_C, getMe: okGetMe(333, 'c_bot'), maxTenants: 25, replace: true });
  assert.equal(r3.tenant.clone_no, 1);
  db.close();
});

test('captcha 新版：两题型出题、无蜜罐、换题按钮、HTML 排版', () => {
  for (const kind of ['math', 'emoji']) {
    for (let i = 0; i < 100; i++) {
      const c = buildChallenge({ kind });
      assert.equal(c.kind, kind);
      assert.ok(c.text.includes('<b>'), 'HTML 标题');
      const flat = c.keyboard.flat();
      assert.equal(flat.filter((b) => b.callback_data === 'vf:trap').length, 0, '无蜜罐按钮');
      assert.equal(flat.filter((b) => b.callback_data === 'vf:ok').length, 0, '无按钮题型');
      assert.equal(flat.filter((b) => b.callback_data === 'vf:skip').length, 1, '恰一个换题');
      if (kind === 'math') {
        const opts = flat.filter((b) => b.callback_data.startsWith('vf:m:'));
        assert.equal(opts.length, 4);
        assert.equal(new Set(opts.map((b) => b.text)).size, 4);
        assert.ok(opts.some((b) => b.callback_data === `vf:m:${c.answer}`));
      }
      if (kind === 'emoji') {
        const opts = flat.filter((b) => b.callback_data.startsWith('vf:e:'));
        assert.equal(opts.length, 6);
        assert.ok(Number(c.answer) >= 0 && Number(c.answer) < 6);
      }
    }
  }
  // mix 随机能出到不止一种题型
  const kinds = new Set(Array.from({ length: 60 }, () => buildChallenge().kind));
  assert.ok(kinds.size >= 2);
});

test('captcha 新版：判答、换题、防伪造回调（旧 vf:ok/vf:trap 一律 mismatch）', () => {
  assert.equal(judgeChallenge({ kind: 'math', answer: '7' }, 'vf:m:7'), 'ok');
  assert.equal(judgeChallenge({ kind: 'math', answer: '7' }, 'vf:m:8'), 'wrong');
  assert.equal(judgeChallenge({ kind: 'emoji', answer: '3' }, 'vf:e:3'), 'ok');
  assert.equal(judgeChallenge({ kind: 'emoji', answer: '3' }, 'vf:e:0'), 'wrong');
  // 伪造：math/emoji 题发 vf:ok、跨题型回调
  assert.equal(judgeChallenge({ kind: 'math', answer: '7' }, 'vf:ok'), 'mismatch');
  assert.equal(judgeChallenge({ kind: 'emoji', answer: '3' }, 'vf:ok'), 'mismatch');
    assert.equal(judgeChallenge({ kind: 'math', answer: '7' }, 'vf:e:1'), 'mismatch');
  assert.equal(judgeChallenge(null, 'vf:ok'), 'mismatch');
  assert.equal(judgeChallenge({ kind: 'math', answer: '7' }, 'vf:trap'), 'mismatch');
  assert.equal(judgeChallenge({ kind: 'math', answer: '7' }, 'vf:skip'), 'skip');
});

test('db 新版验证：题目存取、答错锁定、蜜罐 strike、重置与解封清 strike', () => {
  const db = freshDb();
  db.upsertUser(1, 'a');
  db.setChallengeKind(1, 'emoji', '3');
  assert.deepEqual(db.getChallenge(1), { kind: 'emoji', answer: '3' });
  db.markVerified(1);
  assert.ok(db.isVerified(1));
  assert.equal(db.getChallenge(1), null);

  // 普通答错累计 5 次锁定
  db.upsertUser(2, 'b');
  for (let i = 0; i < 4; i++) assert.equal(db.recordVerifyFail(2).lockedUntil, 0);
  assert.ok(db.recordVerifyFail(2).lockedUntil > Date.now());

  // 蜜罐单独计数，与答错互不影响
  assert.equal(db.addTrapStrike(2), 1);
  assert.equal(db.addTrapStrike(2), 2);
  db.setBanned(2, true);
  assert.ok(db.getUser(2).banned);
  db.setBanned(2, false);
  assert.equal(db.getUser(2).trap_strikes, 0);
  assert.equal(db.getUser(2).verify_locked_until, 0);

  // /reverify 重置
  verifiedUser(db, 3);
  db.addTrapStrike(3);
  db.resetVerification(3);
  assert.ok(!db.isVerified(3));
  assert.equal(db.getUser(3).trap_strikes, 0);
  db.close();
});

test('db 迁移：旧 schema 打开后补列且数据不丢', () => {
  const fs = require('node:fs');
  const os = require('node:os');
  const path = require('node:path');
  const Database = require('better-sqlite3');
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'platform-mig-'));
  const file = path.join(dir, 'platform.db');
  const old = new Database(file);
  old.exec(`
    CREATE TABLE users (user_id INTEGER PRIMARY KEY, username TEXT NOT NULL DEFAULT '',
      verified_until INTEGER NOT NULL DEFAULT 0, verify_fails INTEGER NOT NULL DEFAULT 0,
      verify_locked_until INTEGER NOT NULL DEFAULT 0, banned INTEGER NOT NULL DEFAULT 0,
      created_at INTEGER NOT NULL);
    CREATE TABLE challenges (user_id INTEGER PRIMARY KEY, answer INTEGER NOT NULL, expires_at INTEGER NOT NULL);
    CREATE TABLE tenants (owner_id INTEGER PRIMARY KEY, bot_id INTEGER NOT NULL UNIQUE,
      bot_username TEXT NOT NULL DEFAULT '', token_enc TEXT NOT NULL,
      status TEXT NOT NULL DEFAULT 'running', clone_no INTEGER,
      created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
  `);
  const until = Date.now() + 3600_000;
  old.prepare('INSERT INTO users VALUES (9, ?, ?, 0, 0, 0, ?)').run('old_user', until, Date.now());
  old.close();

  const db = new PlatformDB(file);
  assert.ok(db.isVerified(9), '已验证用户升级后不用重新验证');
  assert.equal(db.getUser(9).trap_strikes, 0);
  db.setChallengeKind(9, 'math', '7');
  assert.deepEqual(db.getChallenge(9), { kind: 'math', answer: '7' });
  db.close();
  fs.rmSync(dir, { recursive: true, force: true });
});

test('面板视图：欢迎卡状态、我的分身、绑定引导带 BotFather 按钮、帮助页', async () => {
  const db = freshDb(); const cipher = createCipher(SECRET);
  const supervisor = { isRunning: () => true };
  const config = { maxTenants: 25 };
  verifiedUser(db, 100);

  let v = homeView({ db, supervisor, config, userId: 100 });
  assert.ok(v.text.includes('刻刻帝'));
  assert.ok(v.text.includes('尚未召唤'));
  assert.ok(v.text.includes('0/25'));
  assert.ok(JSON.stringify(v.kb).includes('menu:bind'));

  await attemptBind({ db, cipher, ownerId: 100, token: TOKEN_A, getMe: okGetMe(111, 'a_bot'), maxTenants: 25 });
  v = homeView({ db, supervisor, config, userId: 100 });
  assert.ok(v.text.includes('No.1'));
  assert.ok(v.text.includes('@a_bot'));
  assert.ok(v.text.includes('1/25'));

  v = myView({ db, supervisor, userId: 100 });
  assert.ok(v.text.includes('召唤时间'));
  assert.ok(JSON.stringify(v.kb).includes('https://t.me/a_bot'));

  v = bindView({ mode: 'bind', tenant: null });
  assert.ok(JSON.stringify(v.kb).includes('https://t.me/BotFather'));
  assert.ok(v.text.includes('/newbot'));

  v = helpView();
  assert.ok(v.text.includes('使用说明'));
  db.close();
});
