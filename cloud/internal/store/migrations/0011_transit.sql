CREATE TABLE transit_keys (
  uid TEXT PRIMARY KEY,
  tenant_uid TEXT NOT NULL REFERENCES tenants(uid) ON DELETE CASCADE,
  name TEXT NOT NULL,
  type TEXT NOT NULL,
  derived INTEGER NOT NULL DEFAULT 0,
  convergent INTEGER NOT NULL DEFAULT 0,
  latest_version INTEGER NOT NULL DEFAULT 1,
  min_encryption_version INTEGER NOT NULL DEFAULT 1,
  created_by TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(tenant_uid, name)
);
CREATE INDEX transit_keys_tenant ON transit_keys(tenant_uid, name);
CREATE TABLE transit_key_versions (
  tenant_uid TEXT NOT NULL,
  key_uid TEXT NOT NULL REFERENCES transit_keys(uid) ON DELETE CASCADE,
  version INTEGER NOT NULL,
  key_fingerprint TEXT NOT NULL,
  ciphertext BLOB NOT NULL,
  nonce BLOB NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY(key_uid, version)
);
