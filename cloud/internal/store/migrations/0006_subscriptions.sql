CREATE TABLE subscriptions (
  uid TEXT PRIMARY KEY,
  tenant_uid TEXT NOT NULL REFERENCES tenants(uid) ON DELETE CASCADE,
  name TEXT NOT NULL,
  plan TEXT NOT NULL DEFAULT 'standard',
  state TEXT NOT NULL DEFAULT 'Active',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(tenant_uid, name)
);
ALTER TABLE projects ADD COLUMN subscription_uid TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN subscription_name TEXT NOT NULL DEFAULT '';
ALTER TABLE resources ADD COLUMN subscription_uid TEXT NOT NULL DEFAULT '';
ALTER TABLE resources ADD COLUMN subscription_name TEXT NOT NULL DEFAULT '';
