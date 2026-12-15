# IPv6 from the provider over PPPoE: the connection gets a delegated prefix
# (e.g. a /56, room for 256 /64 networks) and each network takes a /64.
resource "dreamrouter_wan" "internet" {
  name     = "Internet 2"
  type     = "pppoe"
  username = var.pppoe_username
  password = var.pppoe_password
  vlan     = 10

  ipv6 = "dhcpv6" # prefix delegation is on by default
}

resource "dreamrouter_network_ipv6" "default" {
  network = "Default"
  from    = dreamrouter_wan.internet.name
}

# A VLAN with a fixed /64 of the prefix, so its addresses keep their place.
resource "dreamrouter_network_ipv6" "iot" {
  network   = "IoT"
  from      = dreamrouter_wan.internet.name
  prefix_id = "10"
}

output "lan_ipv6" {
  value = dreamrouter_network_ipv6.default.subnets
}

variable "pppoe_username" { type = string }
variable "pppoe_password" {
  type      = string
  sensitive = true
}
