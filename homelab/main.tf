provider "minicloud" {
  endpoint  = var.minicloud_endpoint
  client_id = var.minicloud_client_id
  client_secret = (
    var.minicloud_client_secret
  )
  token = (
    var.minicloud_token
  )
  tenant = var.tenant
}

data "minicloud_tenant" "current" {
  name = var.tenant
}

resource "minicloud_project" "homelab" {
  name = "homelab"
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
# Données : SQL, S3, KeyVault, DNS
# ---------------------------------------------------------------------------
resource "minicloud_resource" "sql" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  provider_type  = "sql"
  type           = "postgresql"
  name           = "homelab"
  plan           = "small"
  spec = jsonencode({
    storageGb = 20
    exposure  = "private"
  })
  tags = { role = "database" }
}

resource "minicloud_resource" "s3" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  provider_type  = "storage"
  type           = "s3"
  name           = "objects"
  plan           = "small"
  spec = jsonencode({
    storageGb = 50
    exposure  = "private"
  })
  tags = { role = "object-storage" }
}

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

# ---------------------------------------------------------------------------
# Applications et services : Git, Drive, Notify, EventBroker/MQTT, VPN, Web, Vaultwarden
# ---------------------------------------------------------------------------
resource "minicloud_resource" "forgejo" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "dev"
  type           = "git"
  name           = "forgejo"
  plan           = "small"
  spec = jsonencode({
    storageGb = 20
    exposure  = "public"
    host      = "git.${var.domain}"
  })
  tags = { role = "git" }
}

resource "minicloud_resource" "drive" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "storage"
  type           = "drive"
  name           = "files"
  plan           = "small"
  spec = jsonencode({
    storageGb = 20
    exposure  = "public"
    host      = "files.${var.domain}"
  })
  tags = { role = "drive" }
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

resource "minicloud_resource" "broker" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "messaging"
  type           = "broker"
  name           = "broker"
  plan           = "small"
  spec = jsonencode({
    storageGb = 10
    exposure  = "private"
    tls       = true
  })
  tags = { role = "messaging", service = "messaging" }
}

resource "minicloud_resource" "vpn" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "network"
  type           = "vpn"
  name           = "vpn"
  plan           = "small"
  spec = jsonencode({
    storageGb = 1
    exposure  = "public"
    host      = "vpn.${var.domain}"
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
    storageGb = 1
    exposure  = "public"
    host      = var.domain
  })
  tags = { role = "website" }
}

resource "minicloud_resource" "vaultwarden" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "compute"
  type           = "container-app"
  name           = "passwords"
  plan           = "small"
  spec = jsonencode({
    image    = var.vaultwarden_image
    port     = 80
    exposure = "public"
    host     = "vault.${var.domain}"
    vault    = minicloud_resource.keyvault.name
    secrets  = [{ name = "vaultwarden-admin-token", env = "ADMIN_TOKEN" }]
  })
  tags       = { role = "passwords" }
  depends_on = [minicloud_vault_secret.vaultwarden_admin_token]
}

# ---------------------------------------------------------------------------
# MiniCloud Identity : groupes, rôle, attributions, application OIDC exemple
# ---------------------------------------------------------------------------
resource "minicloud_group" "admins" {
  name = "admins"
}

resource "minicloud_group" "users" {
  name = "users"
}

resource "minicloud_role" "homelab_reader" {
  name        = "homelab-reader"
  permissions = ["resources/read", "quotas/read", "audit/read"]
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

resource "minicloud_application" "forgejo" {
  name          = "forgejo"
  public        = false
  trusted       = true
  redirect_uris = ["https://git.${var.domain}/user/oauth2/minicloud/callback"]
  scopes        = ["openid", "profile", "email", "groups"]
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

# Secret KeyVault déclaré par Terraform : sensible dans le state, rotation via CLI/API.
resource "minicloud_vault_secret" "vaultwarden_admin_token" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  vault          = minicloud_resource.keyvault.name
  name           = "vaultwarden-admin-token"
  value          = var.vaultwarden_admin_token
}

resource "minicloud_vault_secret" "forgejo_client_secret" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  vault          = minicloud_resource.keyvault.name
  name           = "forgejo-client-secret"
  value          = minicloud_application.forgejo.client_secret
}
