# The device's configuration, to import into the WireGuard app.
data "dreamrouter_wireguard_config" "anne_phone" {
  private_key       = dreamrouter_wireguard_user.anne_phone.private_key
  address           = dreamrouter_wireguard_user.anne_phone.address
  preshared_key     = dreamrouter_wireguard_user.anne_phone.preshared_key
  dns               = ["192.168.4.1"]
  server_public_key = dreamrouter_wireguard_server.home.public_key
  endpoint          = "home.duckdns.org"
  port              = dreamrouter_wireguard_server.home.port
}

resource "local_sensitive_file" "anne_phone" {
  filename        = "${path.module}/anne-phone.conf"
  content         = data.dreamrouter_wireguard_config.anne_phone.content
  file_permission = "0600"
}
