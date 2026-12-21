CREATE TABLE tenants (
  uid TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE projects (
  uid TEXT PRIMARY KEY,
  tenant_uid TEXT NOT NULL REFERENCES tenants(uid) ON DELETE CASCADE,
  name TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(tenant_uid, name)
);
CREATE TABLE resource_groups (
  uid TEXT PRIMARY KEY,
  project_uid TEXT NOT NULL REFERENCES projects(uid) ON DELETE CASCADE,
  name TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(project_uid, name)
);
