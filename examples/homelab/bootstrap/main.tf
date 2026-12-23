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
  prefix                  = var.prefix
  state_dir               = var.state_dir
  systemd_dir             = var.systemd_dir
  version                 = var.version
  archive                 = var.archive
  sha256                  = var.archive_sha256
  github_repo             = var.github_repo
  listen                  = var.listen
  public_url              = var.public_url
  systemd                 = var.systemd
  service_state           = var.service_state
  dns_listen              = var.dns_listen
  ingress_http            = var.ingress_http
  ingress_https           = var.ingress_https
  acme_email              = var.acme_email
  public_ip               = var.public_ip
  database_mode           = var.database_mode
  database_dsn_file       = var.database_dsn_file
  runtime_backend         = var.runtime_backend
  remove_state_on_destroy = var.remove_state_on_destroy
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
