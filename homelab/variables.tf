variable "minicloud_endpoint" {
  type        = string
  description = "MiniCloud API endpoint"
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
  description = "Internal domain for DNS and application hostnames"
}
