# The router's own RADIUS server, which VPN users sign in through.
resource "random_password" "radius" {
  length  = 32
  special = false
}

resource "dreamrouter_radius_server" "this" {
  secret = random_password.radius.result
}
