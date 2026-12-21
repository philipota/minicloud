terraform {
  required_providers {
    minicloud = {
      source = "minicloud/minicloud"
    }
  }
}

provider "minicloud" {
  endpoint = var.minicloud_endpoint
  token = (
    var.minicloud_token
  )
  tenant = var.tenant
}

resource "minicloud_project" "homelab" {
  name = "homelab"
}

resource "minicloud_resource_group" "identity" {
  project = minicloud_project.homelab.name
  name    = "identity"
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
# Identité : Authelia + LLDAP (remplace l'IdP et l'annuaire du homelab)
# ---------------------------------------------------------------------------
resource "minicloud_resource" "authelia" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.identity.name
  provider_type  = "compute"
  type           = "container-app"
  name           = "authelia"
  plan           = "small"
  spec = jsonencode({
    image    = "docker.io/authelia/authelia:4.39"
    port     = 9091
    exposure = "internal"
  })
  tags = { role = "identity", tier = "core" }
}

resource "minicloud_resource" "lldap" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.identity.name
  provider_type  = "compute"
  type           = "container-app"
  name           = "lldap"
  plan           = "small"
  spec = jsonencode({
    image    = "docker.io/lldap/lldap:stable"
    port     = 17170
    exposure = "internal"
  })
  tags = { role = "directory", tier = "core" }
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
  tags = { role = "database", engine = "postgresql" }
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
  tags = { role = "object-storage", engine = "minio" }
}

resource "minicloud_resource" "keyvault" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.data.name
  provider_type  = "security"
  type           = "keyvault"
  name           = "secrets"
  plan           = "standard"
  spec           = jsonencode({ tier = "standard" })
  tags           = { role = "secrets", engine = "minicloud-keyvault" }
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
# Applications : Git, Drive, Notify, EventBroker/MQTT, Web, VPN, portail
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
    exposure  = "private"
  })
  tags = { role = "git", engine = "forgejo" }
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
    exposure  = "private"
  })
  tags = { role = "drive", engine = "sync-in" }
}

resource "minicloud_resource" "gotify" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "notify"
  type           = "gotify"
  name           = "notify"
  plan           = "small"
  spec = jsonencode({
    storageGb = 2
    exposure  = "private"
  })
  tags = { role = "notifications", engine = "gotify" }
}

resource "minicloud_resource" "artemis" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "messaging"
  type           = "artemis"
  name           = "broker"
  plan           = "small"
  spec = jsonencode({
    storageGb = 10
    exposure  = "private"
    tls       = true
  })
  tags = { role = "messaging", engine = "activemq-artemis" }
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
  })
  tags = { role = "vpn", engine = "wg-easy" }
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
  })
  tags = { role = "website", engine = "nginx" }
}

resource "minicloud_resource" "vaultwarden" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "compute"
  type           = "container-app"
  name           = "passwords"
  plan           = "small"
  spec = jsonencode({
    image    = "docker.io/vaultwarden/server:1.35"
    port     = 80
    exposure = "private"
  })
  tags = { role = "passwords", engine = "vaultwarden" }
}

resource "minicloud_resource" "portal" {
  project        = minicloud_project.homelab.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "compute"
  type           = "container-app"
  name           = "portal"
  plan           = "small"
  spec = jsonencode({
    image    = "localhost/arp-portal:0.1.0"
    port     = 8080
    exposure = "public"
  })
  tags = { role = "portal", tier = "core" }
}

# ---------------------------------------------------------------------------
# RBAC / groupes de référence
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

output "project_uid" {
  value = minicloud_project.homelab.uid
}

output "resource_uids" {
  value = {
    authelia    = minicloud_resource.authelia.uid
    lldap       = minicloud_resource.lldap.uid
    sql         = minicloud_resource.sql.uid
    s3          = minicloud_resource.s3.uid
    keyvault    = minicloud_resource.keyvault.uid
    dns         = minicloud_resource.dns.uid
    forgejo     = minicloud_resource.forgejo.uid
    drive       = minicloud_resource.drive.uid
    gotify      = minicloud_resource.gotify.uid
    artemis     = minicloud_resource.artemis.uid
    vpn         = minicloud_resource.vpn.uid
    web         = minicloud_resource.web.uid
    vaultwarden = minicloud_resource.vaultwarden.uid
    portal      = minicloud_resource.portal.uid
  }
}
