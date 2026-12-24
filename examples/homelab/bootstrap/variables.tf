variable "host_transport" {
  type        = string
  default     = "local"
  description = "Host transport: local or ssh"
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
  description = "MiniCloud state directory on the host"
}

variable "systemd_dir" {
  type        = string
  default     = "/etc/systemd/system"
  description = "systemd unit directory on the host"
}

variable "minicloud_version" {
  type        = string
  default     = "latest"
  description = "MiniCloud release version to install (or latest)"
}

variable "archive" {
  type        = string
  default     = ""
  description = "Local release archive path or URL (overrides release discovery)"
}

variable "archive_sha256" {
  type        = string
  default     = ""
  description = "Expected SHA-256 of the release archive"
}

variable "github_repo" {
  type        = string
  default     = "philipota/minicloud"
  description = "GitHub repository used for release discovery"
}

variable "listen" {
  type        = string
  default     = "127.0.0.1:8443"
  description = "MiniCloud API listen address"
}

variable "public_url" {
  type        = string
  default     = "https://cloud.home.lab"
  description = "Public MiniCloud API/portal URL"
}

variable "systemd" {
  type        = bool
  default     = true
  description = "Install and supervise the systemd service unit"
}

variable "service_state" {
  type        = string
  default     = "running"
  description = "Desired service state: running or stopped"
}

variable "dns_listen" {
  type        = string
  default     = "0.0.0.0:53"
  description = "Authoritative DNS listen address"
}

variable "ingress_http" {
  type        = string
  default     = "0.0.0.0:80"
  description = "Ingress HTTP listen address"
}

variable "ingress_https" {
  type        = string
  default     = "0.0.0.0:443"
  description = "Ingress HTTPS listen address"
}

variable "acme_email" {
  type        = string
  default     = "admin@example.test"
  description = "ACME account email for public certificates"
}

variable "public_ip" {
  type        = string
  default     = ""
  description = "Static public IP used for dynamic DNS answers (empty to use public_ip_resolvers)"
}

variable "internal_domain" {
  type        = string
  default     = "home.lab"
  description = "Internal DNS domain served by the internal CA"
}

variable "public_ip_resolvers" {
  type        = list(string)
  default     = []
  description = "HTTP(S) endpoints used to discover the dynamic public IP"
}

variable "ddns_interval_seconds" {
  type        = number
  default     = 120
  description = "Public IP and DDNS refresh interval in seconds"
}

variable "ovh_dynhost_endpoint" {
  type        = string
  default     = ""
  description = "OVH DynHost update endpoint"
}

variable "ovh_dynhost_hostname" {
  type        = string
  default     = ""
  description = "OVH DynHost hostname to update"
}

variable "ovh_dynhost_login" {
  type        = string
  default     = ""
  description = "OVH DynHost login"
}

variable "ovh_dynhost_password_file" {
  type        = string
  default     = ""
  description = "On-host 0600 file containing the OVH DynHost password"
}

variable "ovh_api_endpoint" {
  type        = string
  default     = ""
  description = "OVH API endpoint (empty for EU API default)"
}

variable "ovh_api_zone" {
  type        = string
  default     = ""
  description = "OVH DNS zone to update through the API"
}

variable "ovh_api_subdomain" {
  type        = string
  default     = ""
  description = "OVH DNS subdomain to update (empty for apex)"
}

variable "ovh_api_application_key" {
  type        = string
  default     = ""
  description = "OVH API application key"
}

variable "ovh_api_application_secret_file" {
  type        = string
  default     = ""
  description = "On-host 0600 file containing the OVH API application secret"
}

variable "ovh_api_consumer_key_file" {
  type        = string
  default     = ""
  description = "On-host 0600 file containing the OVH API consumer key"
}

variable "dns_providers_file" {
  type        = string
  default     = ""
  description = "On-host JSON file listing DNS/DDNS providers (OVH, Cloudflare, Hetzner, deSEC, DigitalOcean, RFC2136, DynDNS2, DuckDNS, Dynv6, Dynu, No-IP, FreeDNS)"
}

variable "database_mode" {
  type        = string
  default     = ""
  description = "Control-plane database mode (immutable after install)"
}

variable "database_dsn_file" {
  type        = string
  default     = ""
  description = "File containing the external database DSN (immutable)"
}

variable "runtime_backend" {
  type        = string
  default     = ""
  description = "Execution runtime backend (immutable after install)"
}

variable "remove_state_on_destroy" {
  type        = bool
  default     = false
  description = "Remove the host state directory when the installation is destroyed"
}

variable "tls_cert_file" {
  type        = string
  default     = ""
  description = "Optional static TLS certificate file on the host"
}

variable "tls_key_file" {
  type        = string
  default     = ""
  description = "Optional static TLS private key file on the host"
}

variable "app_user" {
  type        = string
  default     = ""
  description = "Optional Unix account owning container-generated files"
}

variable "app_group" {
  type        = string
  default     = ""
  description = "Optional Unix group owning container-generated files"
}

variable "enable_host_backups" {
  type        = bool
  default     = false
  description = "Declare host backup repository and snapshot resources (requires backup_passphrase or backup_passphrase_file)"
}

variable "backup_repo_path" {
  type        = string
  default     = "/var/backups/minicloud/repo"
  description = "Host backup repository directory"
}

variable "backup_passphrase" {
  type        = string
  default     = ""
  sensitive   = true
  description = "Host backup repository passphrase (prefer TF_VAR_backup_passphrase or backup_passphrase_file)"
}

variable "backup_passphrase_file" {
  type        = string
  default     = ""
  description = "On-host file containing the backup passphrase"
}

variable "backup_keep_last" {
  type        = number
  default     = 7
  description = "Keep the N most recent host snapshots"
}

variable "backup_keep_daily" {
  type        = number
  default     = 7
  description = "Keep one host snapshot per day for N days"
}

variable "backup_keep_weekly" {
  type        = number
  default     = 4
  description = "Keep one host snapshot per week for N weeks"
}

variable "backup_keep_monthly" {
  type        = number
  default     = 6
  description = "Keep one host snapshot per month for N months"
}

variable "backup_remove_on_destroy" {
  type        = bool
  default     = false
  description = "Remove the host backup repository directory on destroy"
}

variable "backup_delete_on_destroy" {
  type        = bool
  default     = false
  description = "Remove host snapshots from the repository on destroy"
}

variable "host_backup_triggers" {
  type        = map(string)
  default     = { reason = "initial" }
  description = "Arbitrary values; changing them creates a new host snapshot"
}

variable "host_restore_snapshot_id" {
  type        = string
  default     = ""
  description = "Optional snapshot ID or latest to restore on the host (one-shot)"
}

variable "tenant" {
  type        = string
  default     = "homelab"
  description = "Tenant to bootstrap"
}

variable "admin_subject" {
  type        = string
  default     = "admin"
  description = "Bootstrap administrator subject"
}

variable "admin_email" {
  type        = string
  default     = "admin@example.test"
  description = "Bootstrap administrator email"
}

variable "admin_groups" {
  type        = list(string)
  default     = ["admins"]
  description = "Groups assigned to the bootstrap administrator"
}

variable "domain" {
  type        = string
  default     = "home.lab"
  description = "Homelab DNS domain used to compute public hostnames"
}
