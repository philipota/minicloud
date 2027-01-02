variable "host_transport" {
  type        = string
  default     = "local"
  description = "Host transport used to discover provider credentials: local or ssh"
  validation {
    condition     = contains(["local", "ssh"], var.host_transport)
    error_message = "host_transport must be local or ssh."
  }
}

variable "host_address" {
  type        = string
  default     = ""
  description = "SSH host address (required for ssh transport)"
}

variable "host_port" {
  type        = number
  default     = 22
  description = "SSH port"
}

variable "host_user" {
  type        = string
  default     = ""
  description = "SSH user (required for ssh transport)"
}

variable "host_private_key_file" {
  type        = string
  default     = ""
  description = "Path to the SSH private key file"
}

variable "host_private_key" {
  type        = string
  default     = ""
  sensitive   = true
  description = "SSH private key material (prefer host_private_key_file)"
}

variable "host_known_hosts_file" {
  type        = string
  default     = ""
  description = "known_hosts file used for strict SSH host key verification"
}

variable "prefix" {
  type        = string
  default     = "/opt/minicloud"
  description = "MiniCloud installation prefix on the host"
}

variable "state_dir" {
  type        = string
  default     = "/var/lib/minicloud"
  description = "MiniCloud state directory on the host (contains provider-credentials.json)"
}

variable "systemd_dir" {
  type        = string
  default     = "/etc/systemd/system"
  description = "systemd unit directory on the host"
}

variable "api_endpoint" {
  type        = string
  default     = ""
  description = "Optional explicit API endpoint (overrides host credentials discovery)"
}

variable "api_token" {
  type        = string
  default     = ""
  sensitive   = true
  description = "Optional explicit bearer token"
}

variable "api_client_id" {
  type        = string
  default     = ""
  description = "Optional explicit service principal client ID"
}

variable "api_client_secret" {
  type        = string
  default     = ""
  sensitive   = true
  description = "Optional explicit service principal client secret"
}

variable "tenant" {
  type        = string
  default     = "homelab"
  description = "Target MiniCloud tenant"
}

variable "domain" {
  type        = string
  default     = "home.lab"
  description = "Homelab DNS domain"
}

variable "public_ip" {
  type        = string
  default     = "203.0.113.10"
  description = "Public IP address for DNS A records"
}

variable "admin_email" {
  type        = string
  default     = "admin@example.test"
  description = "Bootstrap/application administrator email used for Forgejo and Drive"
}

variable "local_user_email" {
  type        = string
  default     = "homelab-user@example.test"
  description = "Email of the local MiniCloud directory user (must differ from the bootstrap administrator)"
}

variable "admin_password" {
  type        = string
  default     = ""
  sensitive   = true
  description = "Local administrator password"
}

variable "forgejo_admin_username" {
  type        = string
  default     = "root"
  description = "Forgejo administrator username"
}

variable "forgejo_admin_password" {
  type        = string
  default     = ""
  sensitive   = true
  description = "Forgejo administrator password stored in KeyVault"
}

variable "drive_admin_password" {
  type        = string
  default     = ""
  sensitive   = true
  description = "Drive administrator password stored in KeyVault"
}

variable "sql_app_password" {
  type        = string
  default     = ""
  sensitive   = true
  description = "SQL application user password stored in KeyVault"
}

variable "messaging_app_password" {
  type        = string
  default     = ""
  sensitive   = true
  description = "Messaging application user password stored in KeyVault"
}

variable "messaging_client_secret" {
  type        = string
  default     = ""
  sensitive   = true
  description = "Messaging client secret stored in KeyVault"
}

variable "subscription_plan" {
  type        = string
  default     = "standard"
  description = "Subscription plan"
}

variable "sql_version" {
  type        = string
  default     = "17"
  description = "PostgreSQL contract version"
}

variable "sql_image" {
  type        = string
  default     = "docker.io/library/postgres:17@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57"
  description = "PostgreSQL image override"
}

variable "s3_image" {
  type        = string
  default     = "docker.io/dappros/minio:RELEASE.2025-09-07T16-13-09Z@sha256:624bad2fe79a8613aa3c5c9b765ebcab365080b8445cf1b05c357cc7753725f0"
  description = "S3 image override"
}

variable "git_version" {
  type        = string
  default     = "13"
  description = "Forgejo contract version"
}

variable "git_image" {
  type        = string
  default     = "codeberg.org/forgejo/forgejo:15@sha256:f99c4f5a08c34f51b06f4c0ba4f31ecb684e3e723e45963c07211031dcaa99a5"
  description = "Forgejo image override"
}

variable "drive_version" {
  type        = string
  default     = "latest"
  description = "Drive contract version"
}

variable "drive_image" {
  type        = string
  default     = "docker.io/syncin/server:2.7.1@sha256:86c2d435a64b5e3f45cd953417fce3b8c3a56e8a121eb805f47cf334afe7eb95"
  description = "Drive image override"
}

variable "messaging_version" {
  type        = string
  default     = "2.57.0"
  description = "Messaging contract version"
}

variable "messaging_image" {
  type        = string
  default     = "docker.io/apache/artemis:2.57.0@sha256:e9e3b52cc887c571f5966dc4b9a5c179e2b686bedde90a687290e144ce4b02bc"
  description = "Messaging image override"
}

variable "vpn_version" {
  type        = string
  default     = "15"
  description = "VPN contract version"
}

variable "vpn_image" {
  type        = string
  default     = "ghcr.io/wg-easy/wg-easy:15@sha256:071f79a639e9361123a5e57733107320207b844ddbbd92dfa6962f541fe8aac8"
  description = "VPN image override"
}

variable "web_version" {
  type        = string
  default     = "2.10"
  description = "Web static contract version"
}

variable "web_image" {
  type        = string
  default     = "docker.io/library/caddy:2.10-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d"
  description = "Web static image override"
}

variable "portal_image" {
  type        = string
  default     = "docker.io/library/caddy:2.10-alpine@sha256:4c6e91c6ed0e2fa03efd5b44747b625fec79bc9cd06ac5235a779726618e530d"
  description = "Container App portal image override"
}

variable "dbstudio_version" {
  type        = string
  default     = "2.5.0"
  description = "MiniCloud Database Studio (LibreDB) contract version"
}

variable "dbstudio_image" {
  type        = string
  default     = "ghcr.io/libredb/libredb-studio:2.5.0@sha256:50ced4daf2d0f424b4a528a7f9033778fe28129ac4ff79dfe92a1f587fbd2984"
  description = "MiniCloud Database Studio (LibreDB) image override"
}

variable "backup_trigger" {
  type        = string
  default     = "initial"
  description = "Arbitrary value; change it to trigger a new resource backup"
}

variable "retain_backups" {
  type        = bool
  default     = false
  description = "Keep resource backup artifacts on destroy"
}
