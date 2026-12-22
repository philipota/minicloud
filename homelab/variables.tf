variable "minicloud_endpoint" {
  type        = string
  description = "MiniCloud API endpoint"
  default     = "http://127.0.0.1:8443"
}

variable "minicloud_token" {
  type        = string
  sensitive   = true
  description = "Bearer token or service principal token with Owner role on the tenant"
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
