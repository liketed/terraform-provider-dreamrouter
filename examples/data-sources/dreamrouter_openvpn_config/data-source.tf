# The clients' .ovpn file, pointed at your dynamic DNS name.
data "dreamrouter_openvpn_config" "home" {
  server_id = dreamrouter_openvpn_server.home.id
  endpoint  = "home.duckdns.org"
}

resource "local_sensitive_file" "ovpn" {
  filename        = "${path.module}/home.ovpn"
  content         = data.dreamrouter_openvpn_config.home.content
  file_permission = "0600"
}
