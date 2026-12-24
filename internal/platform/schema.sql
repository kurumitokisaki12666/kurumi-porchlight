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
  answer TEXT NOT NULL,
  kind TEXT NOT NULL DEFAULT 'math',
  expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS tenants (
  owner_id INTEGER PRIMARY KEY,
  bot_id INTEGER NOT NULL UNIQUE,
  bot_username TEXT NOT NULL DEFAULT '',
  token_enc TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'running',
  clone_no INTEGER UNIQUE,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);
