CREATE TABLE managed_identities (
  principal_uid TEXT PRIMARY KEY REFERENCES principals(uid) ON DELETE CASCADE,
  tenant_uid TEXT NOT NULL REFERENCES tenants(uid) ON DELETE CASCADE,
  resource_uid TEXT NOT NULL UNIQUE,
  client_id TEXT NOT NULL UNIQUE,
  key_hash TEXT NOT NULL,
  created_at TEXT NOT NULL
);
