-- +goose Up
CREATE TABLE devices (
  id            TEXT PRIMARY KEY,          -- ULID
  name          TEXT NOT NULL,
  platform      TEXT NOT NULL,             -- windows | macos | android | ios | other
  role          TEXT NOT NULL,             -- owner | guest
  token_hash    BLOB NOT NULL UNIQUE,      -- SHA-256 of the cookie token
  shortcut_hash BLOB UNIQUE,               -- SHA-256 of the Shortcut token, if issued
  push_sub      TEXT,                      -- Web Push subscription (JSON)
  created_at    INTEGER NOT NULL,          -- Unix ms
  last_seen_at  INTEGER,
  expires_at    INTEGER,                   -- guests only
  revoked_at    INTEGER
);

CREATE TABLE pair_requests (
  id          TEXT PRIMARY KEY,
  code        TEXT NOT NULL,               -- shown on both screens
  name        TEXT NOT NULL,
  platform    TEXT NOT NULL,
  secret_hash BLOB NOT NULL,               -- SHA-256 of the requester's polling secret
  status      TEXT NOT NULL,               -- pending | approved | denied | claimed
  device_id   TEXT REFERENCES devices(id),
  created_at  INTEGER NOT NULL,
  expires_at  INTEGER NOT NULL
);

CREATE TABLE pair_invites (
  token_hash  BLOB PRIMARY KEY,
  created_by  TEXT NOT NULL REFERENCES devices(id),
  expires_at  INTEGER NOT NULL,
  used_at     INTEGER
);

CREATE TABLE transfers (
  id               TEXT PRIMARY KEY,
  from_device      TEXT NOT NULL REFERENCES devices(id),
  to_device        TEXT NOT NULL REFERENCES devices(id),
  kind             TEXT NOT NULL,          -- files | text
  text             TEXT,                   -- for text and links
  status           TEXT NOT NULL,          -- created | uploading | ready | delivered | cancelled | expired
  needs_accept     INTEGER NOT NULL DEFAULT 0,
  total_bytes      INTEGER NOT NULL DEFAULT 0,
  created_at       INTEGER NOT NULL,
  updated_at       INTEGER NOT NULL,       -- last upload activity or state change
  ready_at         INTEGER,
  delivered_at     INTEGER,
  expires_at       INTEGER NOT NULL,       -- when the files are deleted
  files_deleted_at INTEGER,
  cancelled_by     TEXT,                   -- device id, or 'system'
  sender_hidden    INTEGER NOT NULL DEFAULT 0,
  receiver_hidden  INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX transfers_inbox ON transfers(to_device, status);
CREATE INDEX transfers_sent ON transfers(from_device, created_at);

CREATE TABLE items (
  id           TEXT PRIMARY KEY,           -- also the tus upload id and the file name on disk
  transfer_id  TEXT NOT NULL REFERENCES transfers(id) ON DELETE CASCADE,
  filename     TEXT NOT NULL,              -- display only, never a path
  mime         TEXT NOT NULL,
  size_bytes   INTEGER NOT NULL,
  upload_id    TEXT,                       -- tus upload id, set when the upload starts
  received     INTEGER NOT NULL DEFAULT 0,
  completed_at INTEGER
);
CREATE INDEX items_transfer ON items(transfer_id);

CREATE TABLE settings (
  key    TEXT PRIMARY KEY,
  value  TEXT NOT NULL
);

-- +goose Down
DROP TABLE settings;
DROP TABLE items;
DROP TABLE transfers;
DROP TABLE pair_invites;
DROP TABLE pair_requests;
DROP TABLE devices;
