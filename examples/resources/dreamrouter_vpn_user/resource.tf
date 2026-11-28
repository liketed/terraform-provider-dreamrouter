resource "random_password" "anne" {
  length  = 20
  special = false
}

resource "dreamrouter_vpn_user" "anne" {
  name     = "anne"
  password = random_password.anne.result

  depends_on = [dreamrouter_radius_server.this]
}
