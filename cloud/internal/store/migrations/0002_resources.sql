CREATE TABLE resources (
  uid TEXT PRIMARY KEY,
  id TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  provider TEXT NOT NULL,
  type TEXT NOT NULL,
  api_version TEXT NOT NULL,
  tenant_uid TEXT NOT NULL REFERENCES tenants(uid) ON DELETE CASCADE,
  project_uid TEXT NOT NULL REFERENCES projects(uid) ON DELETE CASCADE,
  group_uid TEXT NOT NULL REFERENCES resource_groups(uid) ON DELETE CASCADE,
  tenant_name TEXT NOT NULL,
  project_name TEXT NOT NULL,
  group_name TEXT NOT NULL,
  location TEXT NOT NULL,
  plan TEXT NOT NULL,
  tags TEXT NOT NULL DEFAULT '{}',
  spec TEXT NOT NULL DEFAULT '{}',
  generation INTEGER NOT NULL DEFAULT 1,
  status TEXT NOT NULL DEFAULT '{}',
  outputs TEXT NOT NULL DEFAULT '{}',
  secret_refs TEXT NOT NULL DEFAULT '{}',
  etag TEXT NOT NULL DEFAULT '1',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(tenant_uid, project_uid, group_uid, provider, type, name)
);
CREATE TABLE operations (
  uid TEXT PRIMARY KEY,
  target_uid TEXT NOT NULL DEFAULT '',
  target_kind TEXT NOT NULL DEFAULT '',
  target_id TEXT NOT NULL DEFAULT '',
  project_uid TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL,
  status TEXT NOT NULL,
  target_generation INTEGER NOT NULL DEFAULT 0,
  progress INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  actor TEXT NOT NULL DEFAULT '',
  request_id TEXT NOT NULL DEFAULT '',
  idempotency_key TEXT NOT NULL DEFAULT '',
  started_at TEXT NOT NULL DEFAULT '',
  finished_at TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);
CREATE UNIQUE INDEX operations_idempotency ON operations(actor, target_uid, kind, idempotency_key) WHERE idempotency_key <> '';
CREATE TABLE resource_locks (
  uid TEXT PRIMARY KEY,
  scope_type TEXT NOT NULL,
  scope_uid TEXT NOT NULL,
  name TEXT NOT NULL,
  kind TEXT NOT NULL,
  created_by TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  UNIQUE(scope_type, scope_uid, name)
);
CREATE TABLE audit_events (
  uid TEXT PRIMARY KEY,
  tenant_uid TEXT NOT NULL DEFAULT '',
  project_uid TEXT NOT NULL DEFAULT '',
  actor_uid TEXT NOT NULL DEFAULT '',
  action TEXT NOT NULL,
  target_uid TEXT NOT NULL DEFAULT '',
  target_kind TEXT NOT NULL DEFAULT '',
  result TEXT NOT NULL,
  request_id TEXT NOT NULL DEFAULT '',
  source_ip TEXT NOT NULL DEFAULT '',
  details TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL
);
CREATE INDEX audit_scope ON audit_events(tenant_uid, project_uid, created_at);
