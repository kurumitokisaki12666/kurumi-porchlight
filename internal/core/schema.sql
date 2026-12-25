CREATE TABLE IF NOT EXISTS users (
  id               INTEGER PRIMARY KEY,
  username         TEXT    NOT NULL DEFAULT '',
  first_name       TEXT    NOT NULL DEFAULT '',
  verified         INTEGER NOT NULL DEFAULT 0,
  verified_at      INTEGER,
  verify_fails INTEGER NOT NULL DEFAULT 0,
  verify_locked_until INTEGER NOT NULL DEFAULT 0,
  trusted          INTEGER NOT NULL DEFAULT 0,
  note             TEXT    NOT NULL DEFAULT '',
  passed_count     INTEGER NOT NULL DEFAULT 0,
  banned           INTEGER NOT NULL DEFAULT 0,
  ban_reason       TEXT    NOT NULL DEFAULT '',
  banned_at        INTEGER,
  strikes          INTEGER NOT NULL DEFAULT 0,
  announced        INTEGER NOT NULL DEFAULT 0,
  cas_checked      INTEGER NOT NULL DEFAULT 0,
  cas_bad          INTEGER NOT NULL DEFAULT 0,
  first_seen       INTEGER NOT NULL,
  last_seen        INTEGER NOT NULL,
  last_cas_notice  INTEGER NOT NULL DEFAULT 0,
  last_away_notice INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS messages (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id      INTEGER NOT NULL,
  direction    TEXT    NOT NULL,              -- 'in' / 'out' / 'card'
  type         TEXT    NOT NULL,
  text         TEXT,
  media_id     TEXT,
  user_msg_id  INTEGER,
  admin_msg_id INTEGER,
  created_at   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_messages_admin    ON messages(admin_msg_id);
CREATE INDEX IF NOT EXISTS idx_messages_user     ON messages(user_msg_id);
CREATE INDEX IF NOT EXISTS idx_messages_user_msg ON messages(user_id, user_msg_id);
CREATE INDEX IF NOT EXISTS idx_messages_time     ON messages(created_at);

CREATE TABLE IF NOT EXISTS blockwords (
  id   INTEGER PRIMARY KEY AUTOINCREMENT,
  word TEXT NOT NULL UNIQUE
);

CREATE TABLE IF NOT EXISTS autoreplies (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  keyword    TEXT    NOT NULL UNIQUE,
  reply      TEXT    NOT NULL,
  match_mode TEXT    NOT NULL DEFAULT 'contains', -- 'contains' | 'exact'
  created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS settings (
  key   TEXT PRIMARY KEY,
  value TEXT
);

CREATE TABLE IF NOT EXISTS hits (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  user_id    INTEGER NOT NULL,
  word       TEXT,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_hits_user ON hits(user_id, created_at);

CREATE TABLE IF NOT EXISTS appeals (
  user_id INTEGER PRIMARY KEY,
  status TEXT NOT NULL CHECK(status IN ('pending','approved','rejected')),
  platforms TEXT,
  reason TEXT,
  created_at INTEGER NOT NULL,
  decided_at INTEGER
);
INSERT OR IGNORE INTO settings(key,value) VALUES('silent_ban','0'),('appeal_on','1');
