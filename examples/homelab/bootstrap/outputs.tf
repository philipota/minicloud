output "api_endpoint" {
  value       = minicloud_host_setup.this.endpoint
  description = "MiniCloud API endpoint discovered from host setup"
}

output "tenant" {
  value       = var.tenant
  description = "Bootstrapped tenant name"
}

output "tenant_uid" {
  value       = minicloud_host_setup.this.tenant_uid
  description = "Bootstrapped tenant UID"
}

output "owner_principal_uid" {
  value       = minicloud_host_setup.this.owner_principal_uid
  description = "Owner principal UID"
}

output "client_id" {
  value       = minicloud_host_setup.this.client_id
  description = "Provider service principal client ID"
}

output "client_secret" {
  value       = minicloud_host_setup.this.client_secret
  sensitive   = true
  description = "Provider service principal client secret"
}

output "credentials_file" {
  value       = minicloud_host_setup.this.credentials_file
  description = "Path to provider-credentials.json on the host (mode 0600)"
}

output "public_hostnames" {
  value = {
    cloud = var.public_url
    git   = "git.${var.domain}"
    drive = "drive.${var.domain}"
    vpn   = "vpn.${var.domain}"
    db    = "db.${minicloud_host_setup.this.tenant_uid}.${var.domain}"
    web   = var.domain
  }
  description = "Public hostnames for the homelab platform layer"
}
