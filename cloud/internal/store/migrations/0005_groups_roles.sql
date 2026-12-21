CREATE UNIQUE INDEX principals_group_name ON principals(tenant_uid, name) WHERE kind = 'group' AND name <> '';
CREATE TABLE group_members (
  group_uid TEXT NOT NULL REFERENCES principals(uid) ON DELETE CASCADE,
  principal_uid TEXT NOT NULL REFERENCES principals(uid) ON DELETE CASCADE,
  created_at TEXT NOT NULL,
  PRIMARY KEY (group_uid, principal_uid)
);
CREATE TABLE role_definitions (
  name TEXT PRIMARY KEY,
  permissions TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
