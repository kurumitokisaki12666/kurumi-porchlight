'use strict';

/** 平台库（SQLite）：用户、验证状态、租户。租户 Token 只存密文。 */

const fs = require('node:fs');
const path = require('node:path');
const Database = require('better-sqlite3');

const VERIFY_VALID_MS = 30 * 24 * 3600_000; // 人机验证通过后 30 天内有效
const CHALLENGE_TTL_MS = 5 * 60_000;
const MAX_VERIFY_FAILS = 5;
const VERIFY_LOCK_MS = 10 * 60_000;

class PlatformDB {
  constructor(dbPath) {
    if (dbPath !== ':memory:') fs.mkdirSync(path.dirname(dbPath), { recursive: true });
    this.db = new Database(dbPath);
    this.db.pragma('journal_mode = WAL');
    this.db.exec(`
      CREATE TABLE IF NOT EXISTS users (
        user_id INTEGER PRIMARY KEY,
        username TEXT NOT NULL DEFAULT '',
        verified_until INTEGER NOT NULL DEFAULT 0,
        verify_fails INTEGER NOT NULL DEFAULT 0,
        verify_locked_until INTEGER NOT NULL DEFAULT 0,
        banned INTEGER NOT NULL DEFAULT 0,
        created_at INTEGER NOT NULL
      );
      CREATE TABLE IF NOT EXISTS challenges (
        user_id INTEGER PRIMARY KEY,
        answer INTEGER NOT NULL,
        expires_at INTEGER NOT NULL
      );
      CREATE TABLE IF NOT EXISTS tenants (
        owner_id INTEGER PRIMARY KEY,
        bot_id INTEGER NOT NULL UNIQUE,
        bot_username TEXT NOT NULL DEFAULT '',
        token_enc TEXT NOT NULL,
        status TEXT NOT NULL DEFAULT 'running',
        clone_no INTEGER,
        created_at INTEGER NOT NULL,
        updated_at INTEGER NOT NULL
      );
    `);
    // 旧库迁移：users 补蜜罐 strike 列，challenges 补题型列（已有数据保留）
    const userCols = this.db.prepare('PRAGMA table_info(users)').all().map((c) => c.name);
    if (!userCols.includes('trap_strikes')) {
      this.db.exec('ALTER TABLE users ADD COLUMN trap_strikes INTEGER NOT NULL DEFAULT 0');
    }
    const chCols = this.db.prepare('PRAGMA table_info(challenges)').all().map((c) => c.name);
    if (!chCols.includes('kind')) {
      this.db.exec("ALTER TABLE challenges ADD COLUMN kind TEXT NOT NULL DEFAULT 'math'");
    }
    // 旧库迁移：补分身编号列并按绑定顺序回填
    const cols = this.db.prepare('PRAGMA table_info(tenants)').all().map((c) => c.name);
    if (!cols.includes('clone_no')) {
      this.db.exec('ALTER TABLE tenants ADD COLUMN clone_no INTEGER');
    }
    const unnumbered = this.db.prepare(
      'SELECT owner_id FROM tenants WHERE clone_no IS NULL ORDER BY created_at, owner_id').all();
    let next = (this.db.prepare('SELECT COALESCE(MAX(clone_no), 0) AS n FROM tenants').get().n) + 1;
    for (const row of unnumbered) {
      this.db.prepare('UPDATE tenants SET clone_no = ? WHERE owner_id = ?').run(next++, row.owner_id);
    }
  }

  close() { this.db.close(); }

  upsertUser(userId, username = '') {
    this.db.prepare(`
      INSERT INTO users (user_id, username, created_at) VALUES (?, ?, ?)
      ON CONFLICT(user_id) DO UPDATE SET username = excluded.username
    `).run(userId, username, Date.now());
    return this.getUser(userId);
  }

  getUser(userId) {
    return this.db.prepare('SELECT * FROM users WHERE user_id = ?').get(userId) || null;
  }

  isVerified(userId, now = Date.now()) {
    const u = this.getUser(userId);
    return !!u && !u.banned && u.verified_until > now;
  }

  setChallenge(userId, answer, now = Date.now()) {
    this.db.prepare(`
      INSERT INTO challenges (user_id, answer, kind, expires_at) VALUES (?, ?, 'math', ?)
      ON CONFLICT(user_id) DO UPDATE SET answer = excluded.answer, kind = 'math', expires_at = excluded.expires_at
    `).run(userId, answer, now + CHALLENGE_TTL_MS);
  }

  /** 判答。返回 'ok' | 'wrong' | 'expired' | 'locked' */
  answerChallenge(userId, picked, now = Date.now()) {
    const u = this.getUser(userId);
    if (!u) return 'expired';
    if (u.verify_locked_until > now) return 'locked';
    const ch = this.db.prepare('SELECT * FROM challenges WHERE user_id = ?').get(userId);
    if (!ch || ch.expires_at <= now) return 'expired';
    if (Number(picked) !== ch.answer) {
      const fails = u.verify_fails + 1;
      const lock = fails >= MAX_VERIFY_FAILS ? now + VERIFY_LOCK_MS : 0;
      this.db.prepare('UPDATE users SET verify_fails = ?, verify_locked_until = ? WHERE user_id = ?')
        .run(lock ? 0 : fails, lock, userId);
      this.db.prepare('DELETE FROM challenges WHERE user_id = ?').run(userId);
      return lock ? 'locked' : 'wrong';
    }
    this.db.prepare('DELETE FROM challenges WHERE user_id = ?').run(userId);
    this.db.prepare('UPDATE users SET verified_until = ?, verify_fails = 0, verify_locked_until = 0 WHERE user_id = ?')
      .run(now + VERIFY_VALID_MS, userId);
    return 'ok';
  }

  /* ---- 新版验证（三题型 + 蜜罐） ---- */

  setChallengeKind(userId, kind, answer, now = Date.now()) {
    this.db.prepare(`
      INSERT INTO challenges (user_id, answer, kind, expires_at) VALUES (?, ?, ?, ?)
      ON CONFLICT(user_id) DO UPDATE SET answer = excluded.answer, kind = excluded.kind, expires_at = excluded.expires_at
    `).run(userId, String(answer), kind, now + CHALLENGE_TTL_MS);
  }

  /** 当前未过期题目 { kind, answer }，无/过期返回 null */
  getChallenge(userId, now = Date.now()) {
    const ch = this.db.prepare('SELECT * FROM challenges WHERE user_id = ?').get(userId);
    if (!ch || ch.expires_at <= now) return null;
    return { kind: ch.kind || 'math', answer: String(ch.answer) };
  }

  clearChallenge(userId) {
    this.db.prepare('DELETE FROM challenges WHERE user_id = ?').run(userId);
  }

  markVerified(userId, now = Date.now()) {
    this.clearChallenge(userId);
    this.db.prepare('UPDATE users SET verified_until = ?, verify_fails = 0, verify_locked_until = 0 WHERE user_id = ?')
      .run(now + VERIFY_VALID_MS, userId);
  }

  /**
   * 普通答错（含伪造回调 mismatch）计数：累计满 MAX_VERIFY_FAILS 次锁
   * VERIFY_LOCK_MS。返回 { fails, lockedUntil }，lockedUntil>now 表示已锁。
   */
  recordVerifyFail(userId, now = Date.now()) {
    const u = this.getUser(userId);
    if (!u) return { fails: 0, lockedUntil: 0 };
    const fails = u.verify_fails + 1;
    const lock = fails >= MAX_VERIFY_FAILS ? now + VERIFY_LOCK_MS : 0;
    this.db.prepare('UPDATE users SET verify_fails = ?, verify_locked_until = ? WHERE user_id = ?')
      .run(lock ? 0 : fails, lock, userId);
    return { fails: lock ? MAX_VERIFY_FAILS : fails, lockedUntil: lock };
  }

  /** 蜜罐 strike 单独计数（与普通答错互不影响），返回累计次数 */
  addTrapStrike(userId) {
    this.upsertUser(userId);
    this.db.prepare('UPDATE users SET trap_strikes = trap_strikes + 1 WHERE user_id = ?').run(userId);
    return this.getUser(userId).trap_strikes;
  }

  /** 重置验证状态（站长 /reverify 实测用）：清验证/失败/锁定/strike/题目 */
  resetVerification(userId) {
    this.upsertUser(userId);
    this.clearChallenge(userId);
    this.db.prepare(
      'UPDATE users SET verified_until = 0, verify_fails = 0, verify_locked_until = 0, trap_strikes = 0 WHERE user_id = ?'
    ).run(userId);
  }

  setBanned(userId, banned) {
    this.upsertUser(userId);
    if (banned) {
      this.db.prepare('UPDATE users SET banned = 1 WHERE user_id = ?').run(userId);
    } else {
      // 解封同时清 strike/失败/锁定，给一次干净的重新验证机会
      this.db.prepare(
        'UPDATE users SET banned = 0, trap_strikes = 0, verify_fails = 0, verify_locked_until = 0 WHERE user_id = ?'
      ).run(userId);
    }
  }

  getTenantByOwner(ownerId) {
    return this.db.prepare('SELECT * FROM tenants WHERE owner_id = ?').get(ownerId) || null;
  }

  getTenantByBot(botId) {
    return this.db.prepare('SELECT * FROM tenants WHERE bot_id = ?').get(botId) || null;
  }

  countTenants() {
    return this.db.prepare('SELECT COUNT(*) AS n FROM tenants').get().n;
  }

  listTenants() {
    return this.db.prepare('SELECT * FROM tenants ORDER BY created_at').all();
  }

  listUsers() {
    return this.db.prepare('SELECT * FROM users ORDER BY created_at').all();
  }

  createTenant({ ownerId, botId, botUsername, tokenEnc }) {
    const now = Date.now();
    const cloneNo = this.db.prepare('SELECT COALESCE(MAX(clone_no), 0) + 1 AS n FROM tenants').get().n;
    this.db.prepare(`
      INSERT INTO tenants (owner_id, bot_id, bot_username, token_enc, status, clone_no, created_at, updated_at)
      VALUES (?, ?, ?, ?, 'running', ?, ?, ?)
    `).run(ownerId, botId, botUsername, tokenEnc, cloneNo, now, now);
    return this.getTenantByOwner(ownerId);
  }

  updateTenantBot(ownerId, { botId, botUsername, tokenEnc }) {
    this.db.prepare(`
      UPDATE tenants SET bot_id = ?, bot_username = ?, token_enc = ?, status = 'running', updated_at = ?
      WHERE owner_id = ?
    `).run(botId, botUsername, tokenEnc, Date.now(), ownerId);
    return this.getTenantByOwner(ownerId);
  }

  setTenantStatus(ownerId, status) {
    this.db.prepare('UPDATE tenants SET status = ?, updated_at = ? WHERE owner_id = ?')
      .run(status, Date.now(), ownerId);
  }

  deleteTenant(ownerId) {
    this.db.prepare('DELETE FROM tenants WHERE owner_id = ?').run(ownerId);
  }
}

module.exports = { PlatformDB, VERIFY_VALID_MS, CHALLENGE_TTL_MS, MAX_VERIFY_FAILS, VERIFY_LOCK_MS };
