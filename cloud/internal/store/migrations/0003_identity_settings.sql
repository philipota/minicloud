CREATE TABLE principals (
  uid TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  tenant_uid TEXT NOT NULL REFERENCES tenants(uid) ON DELETE CASCADE,
  subject TEXT NOT NULL DEFAULT '',
  email TEXT NOT NULL DEFAULT '',
  name TEXT NOT NULL DEFAULT '',
  groups TEXT NOT NULL DEFAULT '[]',
  secret_hash TEXT NOT NULL DEFAULT '',
  disabled INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE UNIQUE INDEX principals_subject ON principals(tenant_uid, kind, subject) WHERE subject <> '';
CREATE UNIQUE INDEX principals_sp_name ON principals(tenant_uid, name) WHERE kind = 'service_principal' AND name <> '';
CREATE TABLE role_assignments (
  uid TEXT PRIMARY KEY,
  principal_uid TEXT NOT NULL,
  role TEXT NOT NULL,
  scope_type TEXT NOT NULL,
  scope_uid TEXT NOT NULL,
  tenant_uid TEXT NOT NULL DEFAULT '',
  UNIQUE(principal_uid, role, scope_type, scope_uid)
);
CREATE TABLE tokens (
  uid TEXT PRIMARY KEY,
  principal_uid TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL DEFAULT '',
  expires_at TEXT NOT NULL,
  revoked_at TEXT NOT NULL DEFAULT '',
  last_used_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE TABLE settings (
  section TEXT PRIMARY KEY,
  version INTEGER NOT NULL,
  value TEXT NOT NULL,
  updated_by TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL
);
CREATE TABLE secrets (
  uid TEXT PRIMARY KEY,
  tenant_uid TEXT NOT NULL,
  scope_uid TEXT NOT NULL DEFAULT '',
  ref TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1,
  ciphertext BLOB NOT NULL,
  nonce BLOB NOT NULL,
  created_at TEXT NOT NULL,
  UNIQUE(tenant_uid, ref)
);
