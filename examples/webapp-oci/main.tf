terraform {
  required_providers {
    minicloud = {
      source = "minicloud/minicloud"
    }
  }
}

variable "api_endpoint" { type = string }
variable "tenant" { type = string }
variable "image" {
  description = "Optional pinned fallback image; leave empty when spec.release is used."
  type        = string
  default     = ""
}
variable "registry_endpoint" {
  type    = string
  default = "registry.home.lab"
}

provider "minicloud" {
  endpoint = var.api_endpoint
  tenant   = var.tenant
}

data "minicloud_tenant" "current" {
  name = var.tenant
}

resource "minicloud_project" "delivery" {
  name = "delivery"
}

resource "minicloud_resource_group" "apps" {
  project = minicloud_project.delivery.name
  name    = "apps"
}

resource "minicloud_resource_group" "platform" {
  project = minicloud_project.delivery.name
  name    = "platform"
}

# Native delivery platform configuration (registry + shared pipelines agents).
resource "minicloud_setting" "registry" {
  section = "registry"
  value = jsonencode({
    enabled        = true
    endpoint       = var.registry_endpoint
    publicExposure = false
    retentionKeep  = 10
    quotaMb        = 4096
  })
}

resource "minicloud_setting" "pipelines" {
  section = "pipelines"
  value = jsonencode({
    enabled       = true
    labels        = ["linux", "podman", "saas"]
    maxConcurrent = 4
    agents        = 1
    actionMirror  = "https://git.home.lab/minicloud/pipelines-tasks"
    defaultRef    = "v1"
    approvedRefs  = ["v1"]
  })
}

# Source Git repo for the application (Forgejo PaaS) and its dedicated agent.
resource "minicloud_resource" "git" {
  project        = minicloud_project.delivery.name
  resource_group = minicloud_resource_group.platform.name
  provider_type  = "dev"
  type           = "git"
  name           = "git"
  plan           = "small"
  spec = jsonencode({
    vault = "delivery-secrets"
    admin = {
      username       = "minicloud-admin"
      passwordSecret = "forgejo-admin"
    }
  })
}

resource "minicloud_resource" "agent" {
  project        = minicloud_project.delivery.name
  resource_group = minicloud_resource_group.platform.name
  provider_type  = "pipelines"
  type           = "agent"
  name           = "apps-agent"
  plan           = "medium"
  spec = jsonencode({
    git      = minicloud_resource.git.name
    labels   = ["linux", "podman", "paas"]
    capacity = 2
  })
}

resource "minicloud_resource_identity" "web" {
  project        = minicloud_project.delivery.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "web"
  type           = "static"
  name           = "site"
  principal_type = "SystemAssigned"
}

resource "minicloud_resource" "site" {
  project        = minicloud_project.delivery.name
  resource_group = minicloud_resource_group.apps.name
  provider_type  = "web"
  type           = "static"
  name           = "site"
  plan           = "small"
  spec = jsonencode(merge(
    {
      release = {
        forge      = minicloud_resource.git.name
        repository = "acme/site"
        asset      = "release.json"
        track      = "stable"
      }
      serviceConnectors = [
        { name = "db", resource = "orders" },
      ]
      probes = {
        path             = "/healthz"
        initialDelaySeconds = 5
        readiness = { path = "/healthz", periodSeconds = 5, failureThreshold = 3 }
        liveness  = { path = "/healthz", periodSeconds = 15, failureThreshold = 3 }
      }
    },
    var.image == "" ? {} : { image = var.image }
  ))
}

output "site_uid" {
  value = minicloud_resource.site.uid
}

output "agent_uid" {
  value = minicloud_resource.agent.uid
}
