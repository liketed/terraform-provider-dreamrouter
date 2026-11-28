# An L2TP over IPsec VPN server for the VPN clients built into macOS, iOS and Windows.
resource "random_password" "vpn_key" {
  length  = 32
  special = false
}

resource "dreamrouter_l2tp_server" "home" {
  name           = "Home VPN"
  subnet         = "192.168.3.1/24" # the router's address on the VPN clients' network
  pre_shared_key = random_password.vpn_key.result
  interface      = "wan" # the internet connection that is up ("wan2" for Internet 2)
  # dns_servers  = ["1.1.1.1"]  # default: the router

  depends_on = [dreamrouter_radius_server.this]
}
