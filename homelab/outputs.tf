output "tenant_uid" {
  value = data.minicloud_tenant.current.uid
}

output "project_uid" {
  value = minicloud_project.homelab.uid
}

output "resource_uids" {
  value = {
    sql         = minicloud_resource.sql.uid
    s3          = minicloud_resource.s3.uid
    keyvault    = minicloud_resource.keyvault.uid
    dns         = minicloud_resource.dns.uid
    forgejo     = minicloud_resource.forgejo.uid
    drive       = minicloud_resource.drive.uid
    notify      = minicloud_resource.notify.uid
    broker      = minicloud_resource.broker.uid
    vpn         = minicloud_resource.vpn.uid
    web         = minicloud_resource.web.uid
    vaultwarden = minicloud_resource.vaultwarden.uid
  }
}

output "group_uids" {
  value = {
    admins = minicloud_group.admins.uid
    users  = minicloud_group.users.uid
  }
}

output "forgejo_client_id" {
  value     = minicloud_application.forgejo.client_id
  sensitive = false
}

output "public_hostnames" {
  value = {
    git   = "git.${var.domain}"
    files = "files.${var.domain}"
    vpn   = "vpn.${var.domain}"
    web   = var.domain
    vault = "vault.${var.domain}"
  }
}

output "keyvault_name" {
  value = minicloud_resource.keyvault.name
}
