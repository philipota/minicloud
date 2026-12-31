output "tenant_uid" {
  value = data.minicloud_tenant.current.uid
}

output "project_uid" {
  value = minicloud_project.homelab.uid
}

output "subscription_uid" {
  value = minicloud_subscription.homelab.uid
}

output "resource_uids" {
  value = {
    sql         = minicloud_resource.sql.uid
    dbstudio_db = minicloud_resource.dbstudio_governance.uid
    dbstudio    = minicloud_resource.dbstudio.uid
    s3          = minicloud_resource.s3.uid
    keyvault    = minicloud_resource.keyvault.uid
    dns         = minicloud_resource.dns.uid
    forgejo     = minicloud_resource.forgejo.uid
    drive       = minicloud_resource.drive.uid
    notify      = minicloud_resource.notify.uid
    broker      = minicloud_resource.broker.uid
    vpn         = minicloud_resource.vpn.uid
    web         = minicloud_resource.web.uid
    portal      = minicloud_resource.portal.uid
  }
}

output "group_uids" {
  value = {
    admins = minicloud_group.admins.uid
    users  = minicloud_group.users.uid
  }
}

output "admin_user_uid" {
  value = minicloud_user.admin.uid
}

output "forgejo_client_id" {
  value = minicloud_application.forgejo.client_id
}

output "keyvault_name" {
  value = minicloud_resource.keyvault.name
}

output "backup_uid" {
  value = minicloud_resource_backup.sql.backup_uid
}

output "public_hostnames" {
  value = {
    cloud  = "cloud.${var.domain}"
    git    = "git.${var.domain}"
    drive  = "drive.${var.domain}"
    mqtt   = "mqtt.${var.domain}"
    broker = "broker.${var.domain}"
    vpn    = "vpn.${var.domain}"
    portal = "portal.${var.domain}"
    db     = "db.${data.minicloud_tenant.current.uid}.${var.domain}"
    web    = var.domain
  }
}

output "broker_url" {
  value       = "https://broker.${var.domain}"
  description = "URL publique de la console web Artemis (MiniCloud Message Broker)"
}

output "messaging_urls" {
  value = {
    mqtt_tls           = "mqtts://mqtt.${var.domain}:8883"
    mqtt_websocket_tls = "wss://mqtt.${var.domain}/mqtt"
    console            = "https://broker.${var.domain}"
  }
}
