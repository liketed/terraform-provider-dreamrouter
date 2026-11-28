# A WireGuard VPN server; the provider makes its key pair.
resource "dreamrouter_wireguard_server" "home" {
  name      = "WireGuard VPN"
  subnet    = "192.168.4.1/24" # the router's address on the VPN clients' network
  port      = 51820
  interface = "wan" # the internet connection that is up ("wan2" for Internet 2)
}
