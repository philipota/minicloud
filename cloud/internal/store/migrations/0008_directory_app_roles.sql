CREATE INDEX group_members_principal ON group_members(principal_uid);

CREATE TABLE oauth_app_roles (
  tenant_uid TEXT NOT NULL,
  client_id TEXT NOT NULL,
  role TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  PRIMARY KEY (tenant_uid, client_id, role),
  FOREIGN KEY (tenant_uid, client_id)
    REFERENCES oauth_clients(tenant_uid, client_id) ON DELETE CASCADE
);

CREATE TABLE oauth_app_role_mappings (
  tenant_uid TEXT NOT NULL,
  client_id TEXT NOT NULL,
  group_name TEXT NOT NULL,
  role TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY (tenant_uid, client_id, group_name, role),
  FOREIGN KEY (tenant_uid, client_id, role)
    REFERENCES oauth_app_roles(tenant_uid, client_id, role) ON DELETE CASCADE
);

CREATE TABLE directory_blocks (
  tenant_uid TEXT NOT NULL REFERENCES tenants(uid) ON DELETE CASCADE,
  subject TEXT NOT NULL,
  email TEXT NOT NULL DEFAULT '',
  blocked_at TEXT NOT NULL,
  PRIMARY KEY (tenant_uid, subject)
);

CREATE INDEX directory_blocks_email ON directory_blocks(tenant_uid, lower(email));
