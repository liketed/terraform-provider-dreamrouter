# Import a WireGuard user as SERVER/USER (names or IDs). The router doesn't have its
# private key, so an imported user has none.
terraform import dreamrouter_wireguard_user.anne_phone "WireGuard VPN/anne-phone"
