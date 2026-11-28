package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/liketed/dreamrouter-go/fakerouter"
	"github.com/liketed/dreamrouter-go/unifi"
)

func ovpnConfig(r *fakerouter.Router, proto string) string {
	return fakeProviderConfig(r) + fmt.Sprintf(`
resource "dreamrouter_radius_server" "this" {
  secret = "radius-secret-1234"
}
resource "dreamrouter_openvpn_server" "home" {
  name       = "OpenVPN"
  subnet     = "192.168.5.1/24"
  port       = 1194
  protocol   = %q
  depends_on = [dreamrouter_radius_server.this]
}
resource "dreamrouter_vpn_user" "anne" {
  name       = "anne"
  password   = "correct-horse-1"
  depends_on = [dreamrouter_radius_server.this]
}
data "dreamrouter_openvpn_config" "home" {
  server_id = dreamrouter_openvpn_server.home.id
  endpoint  = "home.duckdns.org"
}
`, proto)
}

func TestOpenVPNResources(t *testing.T) {
	r := fakerouter.New()
	defer r.Close()
	srv := "dreamrouter_openvpn_server.home"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy: func(*terraform.State) error {
			for _, n := range r.Networks() {
				if n["vpn_type"] == "openvpn-server" {
					return fmt.Errorf("server left: %v", n)
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: ovpnConfig(r, "tcp"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(srv, "protocol", "tcp"),
					resource.TestCheckResourceAttr(srv, "interface", "wan"),
					func(s *terraform.State) error {
						for _, n := range r.Networks() {
							if n["vpn_type"] == "openvpn-server" && (n["vpn_protocol"] != "TCP" || n["openvpn_compression_disabled"] != true) {
								return fmt.Errorf("stored: %v", n)
							}
						}
						conf := s.RootModule().Resources["data.dreamrouter_openvpn_config.home"].Primary.Attributes["content"]
						for _, want := range []string{"remote home.duckdns.org 1194", "proto tcp", "redirect-gateway def1", "BEGIN CERTIFICATE", "auth-user-pass"} {
							if !strings.Contains(conf, want) {
								return fmt.Errorf("file lacks %q:\n%s", want, conf)
							}
						}
						return nil
					},
				),
			},
			{
				Config: ovpnConfig(r, "udp"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(srv, plancheck.ResourceActionUpdate),
				}},
				Check: resource.TestCheckResourceAttr(srv, "protocol", "udp"),
			},
			{ResourceName: srv, ImportState: true, ImportStateId: "openvpn", ImportStateVerify: true},
		},
	})
}

func TestOpenVPNValidation(t *testing.T) {
	r := fakerouter.New()
	defer r.Close()
	server := func(body string) string {
		return fakeProviderConfig(r) + "resource \"dreamrouter_openvpn_server\" \"x\" {\n  name = \"OpenVPN\"\n  subnet = \"192.168.5.1/24\"\n" + body + "\n}\n"
	}
	for name, tc := range map[string]struct{ cfg, want string }{
		"tcp 443":         {server("port = 443\nprotocol = \"tcp\""), `TCP port 443 is the router's own`},
		"bad protocol":    {server("port = 1194\nprotocol = \"TCP\""), `value must be one of`},
		"port zero":       {server("port = 0"), `between 1 and 65535`},
		"no radius":       {server("port = 1194"), `add a dreamrouter_radius_server`},
		"network address": {fakeProviderConfig(r) + "resource \"dreamrouter_openvpn_server\" \"x\" {\n  name = \"x\"\n  subnet = \"192.168.5.0/24\"\n  port = 1194\n}\n", `is a network address`},
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactories,
				Steps:                    []resource.TestStep{{Config: tc.cfg, ExpectError: regexp.MustCompile(tc.want)}},
			})
		})
	}
	for _, n := range r.Networks() {
		if n["purpose"] == unifi.PurposeRemoteUserVPN {
			t.Fatalf("invalid server left: %v", n)
		}
	}
}
