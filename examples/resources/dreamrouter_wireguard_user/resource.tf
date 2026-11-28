# A device; the provider makes its key pair and the router gets only the public key.
resource "dreamrouter_wireguard_user" "anne_phone" {
  server_id = dreamrouter_wireguard_server.home.id
  name      = "anne-phone"
}

# A device that made its own keys: its private key never leaves it.
resource "dreamrouter_wireguard_user" "anne_laptop" {
  server_id  = dreamrouter_wireguard_server.home.id
  name       = "anne-laptop"
  public_key = "xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg="
}
