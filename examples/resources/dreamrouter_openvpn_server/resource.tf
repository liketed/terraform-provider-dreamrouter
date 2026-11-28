# An OpenVPN server over TCP; its users are dreamrouter_vpn_user resources.
resource "dreamrouter_openvpn_server" "home" {
  name     = "OpenVPN"
  subnet   = "192.168.5.1/24"
  protocol = "tcp"
  port     = 1194

  depends_on = [dreamrouter_radius_server.this]
}
