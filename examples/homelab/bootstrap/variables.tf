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

variable "version" {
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
  description = "Public IP used for dynamic DNS answers"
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
