# A profile that sets up the VPN on a Mac, iPhone or iPad, written to a file.
data "dreamrouter_vpn_profile" "anne" {
  server        = "home.duckdns.org"
  account       = dreamrouter_vpn_user.anne.name
  password      = dreamrouter_vpn_user.anne.password
  shared_secret = dreamrouter_l2tp_server.home.pre_shared_key
}

resource "local_sensitive_file" "anne_profile" {
  filename        = "${path.module}/anne.mobileconfig"
  content         = data.dreamrouter_vpn_profile.anne.content
  file_permission = "0600"
}
