ALTER TABLE principals ADD COLUMN security_stamp TEXT NOT NULL DEFAULT '';
UPDATE principals SET security_stamp = lower(hex(randomblob(16))) WHERE security_stamp = '';
CREATE TABLE principal_mfa (
  principal_uid TEXT PRIMARY KEY REFERENCES principals(uid) ON DELETE CASCADE,
  totp_ref TEXT NOT NULL,
  confirmed INTEGER NOT NULL DEFAULT 0,
  recovery_hashes TEXT NOT NULL DEFAULT '[]',
  last_used_step INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
