variable "minicloud_endpoint" {
  type        = string
  description = "MiniCloud API endpoint"
  default     = "http://127.0.0.1:8443"
}

variable "minicloud_token" {
  type        = string
  sensitive   = true
  default     = ""
  description = "Optional short-lived bearer token with Owner role on the tenant"
}

variable "minicloud_client_id" {
  type        = string
  default     = ""
  description = "Service principal client ID with Owner role on the tenant (preferred over bearer token)"
}

variable "minicloud_client_secret" {
  type        = string
  sensitive   = true
  default     = ""
  description = "Service principal client secret (prefer TF_VAR_minicloud_client_secret over a file)"
}

variable "tenant" {
  type        = string
  default     = "acme"
  description = "Target MiniCloud tenant"
}

variable "domain" {
  type        = string
  default     = "home.lab"
  description = "Internal/public DNS domain for MiniCloud ingress hostnames"
}

variable "vaultwarden_image" {
  type        = string
  default     = "docker.io/vaultwarden/server:1.35"
  description = "Vaultwarden container image"
}

variable "vaultwarden_admin_token" {
  type        = string
  sensitive   = true
  description = "Vaultwarden admin token stored in MiniCloud KeyVault"
}
