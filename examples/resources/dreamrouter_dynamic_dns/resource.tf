# DuckDNS: the token is the secret, and there is no login.
resource "dreamrouter_dynamic_dns" "home" {
  service   = "duckdns"
  host_name = "home.duckdns.org"
  secret    = var.duckdns_token
}

# Cloudflare: the login is the zone name, the secret an API token that can edit its DNS.
resource "dreamrouter_dynamic_dns" "cloudflare" {
  service   = "cloudflare"
  interface = "wan2"
  host_name = "home.example.com"
  login     = "example.com"
  secret    = var.cloudflare_token
}

variable "duckdns_token" {
  type      = string
  sensitive = true
}

variable "cloudflare_token" {
  type      = string
  sensitive = true
}
