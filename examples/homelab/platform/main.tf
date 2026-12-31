provider "minicloud" {
  endpoint      = var.api_endpoint
  token         = (var.api_token)
  client_id     = var.api_client_id
  client_secret = (var.api_client_secret)
  tenant        = var.tenant
  host {
    transport        = var.host_transport
    address          = var.host_address
    port             = var.host_port
    user             = var.host_user
    private_key_file = var.host_private_key_file
    private_key      = var.host_private_key
    known_hosts_file = var.host_known_hosts_file
    prefix           = var.prefix
    state_dir        = var.state_dir
    systemd_dir      = var.systemd_dir
  }
}

data "minicloud_tenant" "current" {
  name = var.tenant
}

# ---------------------------------------------------------------------------
# Organisation et groupes de ressources
# ---------------------------------------------------------------------------
resource "minicloud_subscription" "homelab" {
  name = var.tenant
  plan = var.subscription_plan
}

resource "minicloud_project" "homelab" {
  name         = "homelab"
  subscription = minicloud_subscription.homelab.name
}

resource "minicloud_resource_group" "data" {
  project = minicloud_project.homelab.name
  name    = "data"
}

resource "minicloud_resource_group" "apps" {
  project = minicloud_project.homelab.name
  name    = "apps"
}

# ---------------------------------------------------------------------------
# Identité : utilisateur, groupes, rôles, application OIDC
# ---------------------------------------------------------------------------
resource "minicloud_user" "admin" {
  name     = "homelab-user"
  email    = var.local_user_email
  password = (var.admin_password)
  disabled = false
}

resource "minicloud_group" "admins" {
  name = "admins"
}

resource "minicloud_group" "users" {
  name = "users"
}

resource "minicloud_group" "chat_users" {
  name = "chat-users"
}

resource "minicloud_group" "meet_users" {
  name = "meet-users"
}

resource "minicloud_group" "drive_users" {
  name = "drive-users"
}

resource "minicloud_group" "git_users" {
  name = "git-users"
}

resource "minicloud_group" "notify_users" {
  name = "notify-users"
}

resource "minicloud_group" "vpn_users" {
  name = "vpn-users"
}

resource "minicloud_group" "dbstudio_users" {
  name = "dbstudio-users"
}

resource "minicloud_group" "broker_users" {
  name = "broker-users"
}

resource "minicloud_group_member" "admin_in_admins" {
  group_uid     = minicloud_group.admins.name
  principal_uid = minicloud_user.admin.uid
}

resource "minicloud_role" "homelab_reader" {
  name        = "homelab-reader"
  permissions = ["resources/read", "quotas/read", "audit/read", "vault/read"]
}

resource "minicloud_role" "chat_user" {
  name        = "shared-chat-user"
  permissions = ["shared/chat/use"]
}

resource "minicloud_role" "meet_user" {
  name        = "shared-meet-user"
  permissions = ["shared/meet/create"]
}

resource "minicloud_role" "drive_user" {
  name        = "shared-drive-user"
  permissions = ["shared/drive/use"]
}

resource "minicloud_role" "git_user" {
  name        = "shared-git-user"
  permissions = ["shared/git/use"]
}

resource "minicloud_role" "notify_user" {
  name        = "shared-notify-user"
  permissions = ["shared/notify/use"]
}

resource "minicloud_role" "vpn_user" {
  name        = "shared-vpn-user"
  permissions = ["shared/vpn/connect"]
}

resource "minicloud_role" "dbstudio_user" {
  name        = "shared-dbstudio-user"
  permissions = ["shared/dbstudio/use", "databases/read"]
}

resource "minicloud_role" "broker_user" {
  name        = "shared-broker-user"
  permissions = ["shared/broker/use"]
}

resource "minicloud_role_assignment" "admins_owner" {
  principal_uid = minicloud_group.admins.uid
  role          = "owner"
  scope_type    = "tenant"
  scope_uid     = data.minicloud_tenant.current.uid
}

resource "minicloud_role_assignment" "users_reader" {
  principal_uid = minicloud_group.users.uid
  role          = minicloud_role.homelab_reader.name
  scope_type    = "tenant"
  scope_uid     = data.minicloud_tenant.current.uid
}

resource "minicloud_role_assignment" "chat_users" {
  principal_uid = minicloud_group.chat_users.uid
  role          = minicloud_role.chat_user.name
  scope_type    = "tenant"
  scope_uid     = data.minicloud_tenant.current.uid
}

resource "minicloud_role_assignment" "meet_users" {
  principal_uid = minicloud_group.meet_users.uid
  role          = minicloud_role.meet_user.name
  scope_type    = "tenant"
  scope_uid     = data.minicloud_tenant.current.uid
}

resource "minicloud_role_assignment" "drive_users" {
  principal_uid = minicloud_group.drive_users.uid
  role          = minicloud_role.drive_user.name
  scope_type    = "tenant"
  scope_uid     = data.minicloud_tenant.current.uid
}

resource "minicloud_role_assignment" "git_users" {
  principal_uid = minicloud_group.git_users.uid
  role          = minicloud_role.git_user.name
  scope_type    = "tenant"
  scope_uid     = data.minicloud_tenant.current.uid
}

resource "minicloud_role_assignment" "notify_users" {
  principal_uid = minicloud_group.notify_users.uid
  role          = minicloud_role.notify_user.name
  scope_type    = "tenant"
  scope_uid     = data.minicloud_tenant.current.uid
}

resource "minicloud_role_assignment" "vpn_users" {
  principal_uid = minicloud_group.vpn_users.uid
  role          = minicloud_role.vpn_user.name
  scope_type    = "tenant"
  scope_uid     = data.minicloud_tenant.current.uid
}

resource "minicloud_role_assignment" "dbstudio_users" {
  principal_uid = minicloud_group.dbstudio_users.uid
  role          = minicloud_role.dbstudio_user.name
  scope_type    = "tenant"
  scope_uid     = data.minicloud_tenant.current.uid
}

resource "minicloud_role_assignment" "broker_users" {
  principal_uid = minicloud_group.broker_users.uid
  role          = minicloud_role.broker_user.name
  scope_type    = "tenant"
  scope_uid     = data.minicloud_tenant.current.uid
}

resource "minicloud_application" "forgejo" {
  name                = "forgejo"
  public              = false
  trusted             = true
  redirect_uris       = ["https://git.${var.domain}/user/oauth2/minicloud/callback"]
  scopes              = ["openid", "profile", "email", "groups"]
  required_permission = "shared/git/use"
}

resource "minicloud_application" "drive" {
  name                = "drive"
  public              = false
  trusted             = true
  redirect_uris       = ["https://drive.${var.domain}/api/auth/oidc/callback"]
  scopes              = ["openid", "profile", "email", "groups"]
  required_permission = "shared/drive/use"
}

resource "minicloud_application_role" "forgejo_read" {
  client_id   = minicloud_application.forgejo.client_id
  role        = "read"
  description = "Lecture des dépôts Forgejo"
}

resource "minicloud_application_role" "forgejo_write" {
  client_id   = minicloud_application.forgejo.client_id
  role        = "write"
  description = "Écriture des dépôts Forgejo"
}

resource "minicloud_application_role" "forgejo_admin" {
  client_id   = minicloud_application.forgejo.client_id
  role        = "admin"
  description = "Administrateur Forgejo"
}

resource "minicloud_application_role_mapping" "admins_forgejo_admin" {
  client_id = minicloud_application.forgejo.client_id
  group     = minicloud_group.admins.name
  role      = minicloud_application_role.forgejo_admin.role
}

resource "minicloud_application_role_mapping" "git_users_forgejo_write" {
  client_id = minicloud_application.forgejo.client_id
  group     = minicloud_group.git_users.name
  role      = minicloud_application_role.forgejo_write.role
}

resource "minicloud_application_role" "drive_user" {
  client_id   = minicloud_application.drive.client_id
  role        = "user"
  description = "Utilisateur Drive"
}

resource "minicloud_application_role" "drive_admin" {
  client_id   = minicloud_application.drive.client_id
  role        = "admin"
  description = "Administrateur Drive"
}

resource "minicloud_application_role_mapping" "admins_drive_admin" {
  client_id = minicloud_application.drive.client_id
  group     = minicloud_group.admins.name
  role      = minicloud_application_role.drive_admin.role
}

resource "minicloud_application_role_mapping" "drive_users_drive_user" {
  client_id = minicloud_application.drive.client_id
  group     = minicloud_group.drive_users.name
  role      = minicloud_application_role.drive_user.role
}

# ---------------------------------------------------------------------------
# KeyVault et secrets d'infrastructure (références uniquement dans les specs)
# ---------------------------------------------------------------------------
resource "minicloud_resource" "keyvault" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  provider_type  = "security"
  type           = "keyvault"
  name           = "secrets"
  plan           = "standard"
  spec           = jsonencode({ tier = "standard" })
  tags           = { role = "secrets" }
}

resource "minicloud_vault_secret" "forgejo_admin_password" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  vault          = minicloud_resource.keyvault.name
  name           = "forgejo-admin-password"
  value          = var.forgejo_admin_password
}

resource "minicloud_vault_secret" "forgejo_oidc_secret" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  vault          = minicloud_resource.keyvault.name
  name           = "forgejo-oidc-secret"
  value          = minicloud_application.forgejo.client_secret
}

resource "minicloud_vault_secret" "drive_admin_password" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  vault          = minicloud_resource.keyvault.name
  name           = "drive-admin-password"
  value          = var.drive_admin_password
}

resource "minicloud_vault_secret" "drive_oidc_secret" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  vault          = minicloud_resource.keyvault.name
  name           = "drive-oidc-secret"
  value          = minicloud_application.drive.client_secret
}

resource "minicloud_vault_secret" "sql_app_password" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  vault          = minicloud_resource.keyvault.name
  name           = "sql-app-password"
  value          = var.sql_app_password
}

resource "minicloud_vault_secret" "messaging_app_password" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  vault          = minicloud_resource.keyvault.name
  name           = "messaging-app-password"
  value          = var.messaging_app_password
}

resource "minicloud_vault_secret" "messaging_client_secret" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  vault          = minicloud_resource.keyvault.name
  name           = "messaging-client-secret"
  value          = var.messaging_client_secret
}

# ---------------------------------------------------------------------------
# Données : SQL, S3, DNS et enregistrements
# ---------------------------------------------------------------------------
resource "minicloud_resource" "sql" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  provider_type  = "sql"
  type           = "postgresql"
  name           = "homelab"
  plan           = "small"
  spec = jsonencode({
    image     = var.sql_image
    version   = var.sql_version
    storageGb = 20
    exposure  = "private"
    vault     = minicloud_resource.keyvault.name
    databases = [{ name = "app" }]
    users = [{
      name           = "app"
      databases      = ["app"]
      privileges     = ["ALL"]
      passwordSecret = "sql-app-password"
    }]
  })
  tags       = { role = "database" }
  depends_on = [minicloud_vault_secret.sql_app_password]
}

resource "minicloud_resource" "dbstudio_governance" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  provider_type  = "sql"
  type           = "postgresql"
  name           = "dbstudio-db"
  plan           = "small"
  spec = jsonencode({
    image     = var.sql_image
    version   = var.sql_version
    storageGb = 10
    exposure  = "private"
  })
  tags = { role = "dbstudio-governance" }
}

resource "minicloud_resource" "dbstudio" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "dbstudio"
  type           = "studio"
  name           = "dbstudio"
  plan           = "small"
  spec = jsonencode({
    image              = var.dbstudio_image
    version            = var.dbstudio_version
    storageGb          = 5
    exposure           = "public"
    host               = "db.${data.minicloud_tenant.current.uid}.${var.domain}"
    governanceDatabase = minicloud_resource.dbstudio_governance.name
    schema             = "bridge"
    instanceId         = "studio-${data.minicloud_tenant.current.uid}"
  })
  tags       = { role = "dbstudio", service = "dbstudio" }
  depends_on = [minicloud_resource.dbstudio_governance]
}

resource "minicloud_resource" "s3" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  provider_type  = "storage"
  type           = "s3"
  name           = "objects"
  plan           = "small"
  spec = jsonencode({
    image     = var.s3_image
    storageGb = 50
    exposure  = "private"
    buckets = [
      { name = "assets", versioning = true },
      { name = "backups", versioning = false },
    ]
  })
  tags = { role = "object-storage" }
}

resource "minicloud_resource" "dns" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  provider_type  = "network"
  type           = "dns-zone"
  name           = "internal"
  plan           = "standard"
  spec           = jsonencode({ domain = var.domain })
  tags           = { role = "dns" }
}

resource "minicloud_dns_record" "git" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  zone           = minicloud_resource.dns.name
  name           = "git"
  type           = "A"
  value          = var.public_ip
  ttl            = 300
}

resource "minicloud_dns_record" "drive" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  zone           = minicloud_resource.dns.name
  name           = "drive"
  type           = "A"
  value          = var.public_ip
  ttl            = 300
}

resource "minicloud_dns_record" "mqtt" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  zone           = minicloud_resource.dns.name
  name           = "mqtt"
  type           = "A"
  value          = var.public_ip
  ttl            = 300
}

resource "minicloud_dns_record" "broker" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  zone           = minicloud_resource.dns.name
  name           = "broker"
  type           = "A"
  value          = var.public_ip
  ttl            = 300
}

resource "minicloud_dns_record" "vpn" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  zone           = minicloud_resource.dns.name
  name           = "vpn"
  type           = "A"
  value          = var.public_ip
  ttl            = 300
}

resource "minicloud_dns_record" "dbstudio" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  zone           = minicloud_resource.dns.name
  name           = "db.${data.minicloud_tenant.current.uid}"
  type           = "A"
  value          = var.public_ip
  ttl            = 300
}

resource "minicloud_dns_record" "cloud" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  zone           = minicloud_resource.dns.name
  name           = "cloud"
  type           = "A"
  value          = var.public_ip
  ttl            = 300
}

resource "minicloud_dns_record" "portal" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  zone           = minicloud_resource.dns.name
  name           = "portal"
  type           = "A"
  value          = var.public_ip
  ttl            = 300
}

resource "minicloud_dns_record" "root" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  zone           = minicloud_resource.dns.name
  name           = "@"
  type           = "A"
  value          = var.public_ip
  ttl            = 300
}

# ---------------------------------------------------------------------------
# Applications et services : Git, Drive, Notify, Messaging, VPN, Web, App
# ---------------------------------------------------------------------------
resource "minicloud_resource" "forgejo" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "dev"
  type           = "git"
  name           = "forgejo"
  plan           = "small"
  spec = jsonencode({
    image     = var.git_image
    version   = var.git_version
    storageGb = 20
    exposure  = "public"
    host      = "git.${var.domain}"
    vault     = minicloud_resource.keyvault.name
    admin = {
      username       = var.forgejo_admin_username
      email          = var.admin_email
      passwordSecret = "forgejo-admin-password"
    }
    oidc = {
      name               = "minicloud"
      issuer             = "https://cloud.${var.domain}/identity/${data.minicloud_tenant.current.uid}/v1"
      clientId           = minicloud_application.forgejo.client_id
      clientSecretSecret = "forgejo-oidc-secret"
      scopes             = ["openid", "profile", "email", "groups"]
    }
  })
  tags = { role = "git" }
  depends_on = [
    minicloud_vault_secret.forgejo_admin_password,
    minicloud_vault_secret.forgejo_oidc_secret,
  ]
}

resource "minicloud_resource" "drive" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "storage"
  type           = "drive"
  name           = "drive"
  plan           = "small"
  spec = jsonencode({
    image     = var.drive_image
    version   = var.drive_version
    storageGb = 20
    exposure  = "public"
    host      = "drive.${var.domain}"
    vault     = minicloud_resource.keyvault.name
    drive     = { name = "drive", quotaGb = 20 }
    admin = {
      username       = "root"
      email          = var.admin_email
      passwordSecret = "drive-admin-password"
    }
    oidc = {
      name               = "minicloud"
      issuer             = "https://cloud.${var.domain}/identity/${data.minicloud_tenant.current.uid}/v1"
      clientId           = minicloud_application.drive.client_id
      clientSecretSecret = "drive-oidc-secret"
      scopes             = ["openid", "profile", "email", "groups"]
    }
  })
  tags = { role = "drive" }
  depends_on = [
    minicloud_vault_secret.drive_admin_password,
    minicloud_vault_secret.drive_oidc_secret,
  ]
}

resource "minicloud_resource" "notify" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "notify"
  type           = "notify"
  name           = "notify"
  plan           = "small"
  spec = jsonencode({
    storageGb = 2
    exposure  = "private"
  })
  tags = { role = "notifications", service = "notify" }
}

resource "minicloud_notify_channel" "ops" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  resource       = minicloud_resource.notify.name
  name           = "ops"
  type           = "webhook"
  target         = "https://hooks.${var.domain}/minicloud"
}

resource "minicloud_resource" "broker" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "messaging"
  type           = "broker"
  name           = "broker"
  plan           = "small"
  spec = jsonencode({
    image       = var.messaging_image
    version     = var.messaging_version
    storageGb   = 10
    exposure    = "public"
    host        = "mqtt.${var.domain}"
    consoleHost = "broker.${var.domain}"
    edge        = { profile = "streaming" }
    tls         = true
    vault       = minicloud_resource.keyvault.name
    users = [{
      name           = "app"
      passwordSecret = "messaging-app-password"
      permissions    = "readwrite"
    }]
    clients = [{
      name           = "device"
      passwordSecret = "messaging-client-secret"
      permissions    = "readwrite"
    }]
    addresses = [{ name = "events", permissions = "pubsub" }]
    queues    = [{ name = "jobs", permissions = "read" }]
    topics    = ["events"]
  })
  tags = { role = "messaging", service = "messaging" }
  depends_on = [
    minicloud_vault_secret.messaging_app_password,
    minicloud_vault_secret.messaging_client_secret,
  ]
}

resource "minicloud_resource" "vpn" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "network"
  type           = "vpn"
  name           = "vpn"
  plan           = "small"
  spec = jsonencode({
    image     = var.vpn_image
    version   = var.vpn_version
    storageGb = 1
    exposure  = "public"
    host      = "vpn.${var.domain}"
    server = {
      port    = 51820
      network = "10.8.0.0/24"
      dns     = ["1.1.1.1"]
    }
    peers = [{
      name      = "laptop"
      addresses = ["10.8.0.2"]
      enabled   = true
    }]
  })
  tags = { role = "vpn" }
}

resource "minicloud_resource" "web" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "web"
  type           = "static"
  name           = "site"
  plan           = "small"
  spec = jsonencode({
    image     = var.web_image
    version   = var.web_version
    storageGb = 1
    exposure  = "public"
    host      = var.domain
    files = {
      "index.html"    = "<!doctype html><html><body><h1>MiniCloud homelab</h1></body></html>"
      "assets/app.js" = "console.log('minicloud homelab');"
    }
  })
  tags = { role = "website" }
}

resource "minicloud_resource" "portal" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "compute"
  type           = "container-app"
  name           = "portal"
  plan           = "small"
  spec = jsonencode({
    image    = var.portal_image
    port     = 80
    exposure = "public"
    host     = "portal.${var.domain}"
    files = {
      "usr/share/caddy/index.html" = "<!doctype html><html><body><h1>MiniCloud portal</h1></body></html>"
    }
  })
  tags = { role = "portal" }
}

# ---------------------------------------------------------------------------
# Sauvegardes déclarées et réglages plateforme
# ---------------------------------------------------------------------------
resource "minicloud_resource_backup" "sql" {
  project           = minicloud_project.homelab.name
  resource_group    = minicloud_resource_group.data.name
  provider_type     = "sql"
  type              = minicloud_resource.sql.type
  name              = minicloud_resource.sql.name
  triggers          = { reason = var.backup_trigger }
  retain_on_destroy = var.retain_backups
  depends_on        = [minicloud_resource.sql]
}

resource "minicloud_setting" "autonomy" {
  section = "autonomy"
  value = jsonencode({
    reconcileIntervalSeconds = 30
    autoHeal                 = true
    autoBackup               = true
    backupIntervalHours      = 24
    operationRetentionDays   = 30
  })
}

resource "minicloud_setting" "backup" {
  section = "backup"
  value = jsonencode({
    destination = "local"
    schedule    = "daily"
  })
}

resource "minicloud_setting" "quotas" {
  section = "quotas"
  value = jsonencode({
    maxResources     = 100
    maxCPUMillicores = 4000
    maxMemoryMB      = 8192
    maxStorageGB     = 500
  })
}
