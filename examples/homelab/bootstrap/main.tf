provider "minicloud" {
  tenant = var.tenant
  host {
    transport        = var.host_transport
    address          = var.host_address
    port             = var.host_port
    user             = var.host_user
    private_key_file = var.host_private_key_file
    private_key      = var.host_private_key
    known_hosts_file = var.host_known_hosts_file
    prefix           = var.prefix
    state_dir        = var.state_dir
    systemd_dir      = var.systemd_dir
  }
}

resource "minicloud_host_installation" "this" {
  prefix                          = var.prefix
  state_dir                       = var.state_dir
  systemd_dir                     = var.systemd_dir
  version                         = var.minicloud_version
  archive                         = var.archive
  sha256                          = var.archive_sha256
  github_repo                     = var.github_repo
  listen                          = var.listen
  public_url                      = var.public_url
  systemd                         = var.systemd
  service_state                   = var.service_state
  dns_listen                      = var.dns_listen
  ingress_http                    = var.ingress_http
  ingress_https                   = var.ingress_https
  acme_email                      = var.acme_email
  tls_cert_file                   = var.tls_cert_file
  tls_key_file                    = var.tls_key_file
  public_ip                       = var.public_ip
  internal_domain                 = var.internal_domain
  public_ip_resolvers             = var.public_ip_resolvers
  ddns_interval_seconds           = var.ddns_interval_seconds
  ovh_dynhost_endpoint            = var.ovh_dynhost_endpoint
  ovh_dynhost_hostname            = var.ovh_dynhost_hostname
  ovh_dynhost_login               = var.ovh_dynhost_login
  ovh_dynhost_password_file       = var.ovh_dynhost_password_file
  ovh_api_endpoint                = var.ovh_api_endpoint
  ovh_api_zone                    = var.ovh_api_zone
  ovh_api_subdomain               = var.ovh_api_subdomain
  ovh_api_application_key         = var.ovh_api_application_key
  ovh_api_application_secret_file = var.ovh_api_application_secret_file
  ovh_api_consumer_key_file       = var.ovh_api_consumer_key_file
  dns_providers_file              = var.dns_providers_file
  database_mode                   = var.database_mode
  database_dsn_file               = var.database_dsn_file
  app_user                        = var.app_user
  app_group                       = var.app_group
  runtime_backend                 = var.runtime_backend
  remove_state_on_destroy         = var.remove_state_on_destroy
}

resource "minicloud_host_setup" "this" {
  depends_on    = [minicloud_host_installation.this]
  prefix        = var.prefix
  state_dir     = var.state_dir
  tenant        = var.tenant
  admin_subject = var.admin_subject
  admin_email   = var.admin_email
  admin_groups  = var.admin_groups
}

resource "minicloud_host_backup_repo" "this" {
  count             = var.enable_host_backups ? 1 : 0
  path              = var.backup_repo_path
  passphrase        = var.backup_passphrase
  passphrase_file   = var.backup_passphrase_file
  keep_last         = var.backup_keep_last
  keep_daily        = var.backup_keep_daily
  keep_weekly       = var.backup_keep_weekly
  keep_monthly      = var.backup_keep_monthly
  remove_on_destroy = var.backup_remove_on_destroy
  depends_on        = [minicloud_host_installation.this]
}

resource "minicloud_host_backup_snapshot" "this" {
  count             = var.enable_host_backups ? 1 : 0
  repo              = var.backup_repo_path
  passphrase        = var.backup_passphrase
  passphrase_file   = var.backup_passphrase_file
  state_dir         = var.state_dir
  triggers          = var.host_backup_triggers
  delete_on_destroy = var.backup_delete_on_destroy
  depends_on        = [minicloud_host_backup_repo.this]
}

resource "minicloud_host_restore" "this" {
  count           = var.enable_host_backups && var.host_restore_snapshot_id != "" ? 1 : 0
  repo            = var.backup_repo_path
  passphrase      = var.backup_passphrase
  passphrase_file = var.backup_passphrase_file
  snapshot_id     = var.host_restore_snapshot_id
  state_dir       = var.state_dir
  triggers        = var.host_backup_triggers
  depends_on      = [minicloud_host_backup_repo.this]
}
