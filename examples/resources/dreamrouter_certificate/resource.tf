# The router's web interface and API with a certificate from your own CA.
# Browsers need a name for the router:
resource "dreamrouter_dns_record" "gw" {
  type  = "A"
  name  = "gw.home.internal"
  value = "192.168.1.1"
}

resource "dreamrouter_certificate" "gw" {
  # 825 days at most, with extendedKeyUsage = serverAuth.
  certificate_pem = file("gw.home.internal.crt")
  # No passphrase. It is kept in the Terraform state: protect the state.
  private_key_pem = file("gw.home.internal.key")

  # Renewing (a new certificate_pem) replaces the certificate. The router
  # refuses two certificates with the same name, so the name includes a
  # hash of the certificate, and the new one is uploaded and activated
  # before the old one is deleted: the router never falls back to its own.
  name = "gw.home.internal ${substr(sha256(file("gw.home.internal.crt")), 0, 8)}"
  lifecycle {
    create_before_destroy = true
  }
}
