CREATE TABLE vault_sets (
  uid TEXT PRIMARY KEY,
  tenant_uid TEXT NOT NULL REFERENCES tenants(uid) ON DELETE CASCADE,
  name TEXT NOT NULL,
  key_version INTEGER NOT NULL DEFAULT 1,
  key_fingerprint TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1,
  entry_count INTEGER NOT NULL DEFAULT 0,
  ciphertext BLOB NOT NULL,
  nonce BLOB NOT NULL,
  created_by TEXT NOT NULL DEFAULT '',
  updated_by TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX vault_sets_tenant_updated ON vault_sets(tenant_uid, updated_at);
CREATE TABLE vault_set_versions (
  uid TEXT PRIMARY KEY,
  tenant_uid TEXT NOT NULL REFERENCES tenants(uid) ON DELETE CASCADE,
  set_uid TEXT NOT NULL REFERENCES vault_sets(uid) ON DELETE CASCADE,
  version INTEGER NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL,
  key_version INTEGER NOT NULL,
  key_fingerprint TEXT NOT NULL,
  entry_count INTEGER NOT NULL DEFAULT 0,
  ciphertext BLOB NOT NULL,
  nonce BLOB NOT NULL,
  created_by TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  UNIQUE(set_uid, version)
);
CREATE INDEX vault_set_versions_set ON vault_set_versions(set_uid, version DESC);
