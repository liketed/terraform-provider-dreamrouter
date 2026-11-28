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

const (
	vpnKey1 = "abcdefghijkmnopqrstuvwxyz234567"
	vpnKey2 = "ABCDEFGHJKLMNPQRSTUVWXYZ234567"
)

func vpnConfig(r *fakerouter.Router, key, extra string) string {
	return fakeProviderConfig(r) + fmt.Sprintf(`
resource "dreamrouter_radius_server" "this" {
  secret = "radius-secret-1234"
}
resource "dreamrouter_l2tp_server" "home" {
  name           = "Home VPN"
  subnet         = "192.168.3.1/24"
  pre_shared_key = %q
%s
  depends_on = [dreamrouter_radius_server.this]
}
resource "dreamrouter_vpn_user" "anne" {
  name       = "anne"
  password   = "correct-horse-1"
  depends_on = [dreamrouter_radius_server.this]
}
data "dreamrouter_vpn_profile" "anne" {
  server        = "home.duckdns.org"
  account       = dreamrouter_vpn_user.anne.name
  password      = dreamrouter_vpn_user.anne.password
  shared_secret = dreamrouter_l2tp_server.home.pre_shared_key
}
`, key, extra)
}

func TestVPNResources(t *testing.T) {
	r := fakerouter.New()
	defer r.Close()
	srv := "dreamrouter_l2tp_server.home"
	vpnNet := func() map[string]any {
		for _, n := range r.Networks() {
			if n["purpose"] == "remote-user-vpn" {
				return n
			}
		}
		return nil
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy: func(*terraform.State) error {
			if vpnNet() != nil || len(r.RADIUSUsers()) != 0 {
				return fmt.Errorf("left: %v %v", vpnNet(), r.RADIUSUsers())
			}
			if rs := r.RADIUSSetting(); rs["enabled"] != false {
				return fmt.Errorf("RADIUS still on: %v", rs)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: vpnConfig(r, vpnKey1, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(srv, "interface", "wan"),
					resource.TestCheckResourceAttr(srv, "enabled", "true"),
					resource.TestCheckResourceAttr(srv, "client_range_start", "192.168.3.2"),
					resource.TestCheckResourceAttr(srv, "client_range_stop", "192.168.3.254"),
					resource.TestCheckNoResourceAttr(srv, "dns_servers"),
					resource.TestCheckResourceAttrSet("dreamrouter_vpn_user.anne", "id"),
					func(s *terraform.State) error {
						n := vpnNet()
						if n["vpn_type"] != "l2tp-server" || n["x_ipsec_pre_shared_key"] != vpnKey1 || n["l2tp_local_wan_ip"] != "any" {
							return fmt.Errorf("stored: %v", n)
						}
						if u := r.RADIUSUsers(); len(u) != 1 || u[0]["name"] != "anne" || u[0]["tunnel_type"] != 3.0 {
							return fmt.Errorf("users: %v", u)
						}
						content := s.RootModule().Resources["data.dreamrouter_vpn_profile.anne"].Primary.Attributes["content"]
						for _, want := range []string{"<string>home.duckdns.org</string>", "<string>anne</string>", "<string>Home VPN</string>", "<integer>1</integer>"} {
							if !strings.Contains(content, want) {
								return fmt.Errorf("profile lacks %s", want)
							}
						}
						return nil
					},
				),
			},
			{
				// A new key, DNS for clients, Internet 2, switched off: in place.
				PreConfig: func() { r.AddWAN2() },
				Config:    vpnConfig(r, vpnKey2, "  enabled = false\n  dns_servers = [\"1.1.1.1\"]\n  interface = \"wan2\"\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(srv, plancheck.ResourceActionUpdate),
				}},
				Check: func(*terraform.State) error {
					n := vpnNet()
					if n["x_ipsec_pre_shared_key"] != vpnKey2 || n["enabled"] != false || n["dhcpd_dns_1"] != "1.1.1.1" || n["l2tp_interface"] != "wan2" {
						return fmt.Errorf("stored: %v", n)
					}
					return nil
				},
			},
			{
				// The password changed in the web UI: set back.
				PreConfig: func() {
					c := newRouteClient(t, r)
					u, err := c.ListRADIUSUsers(t.Context())
					if err != nil {
						t.Fatal(err)
					}
					u[0].Password = "changed-elsewhere"
					if _, err := c.UpdateRADIUSUsers(t.Context(), u); err != nil {
						t.Fatal(err)
					}
				},
				Config: vpnConfig(r, vpnKey2, "  enabled = false\n  dns_servers = [\"1.1.1.1\"]\n  interface = \"wan2\"\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("dreamrouter_vpn_user.anne", plancheck.ResourceActionUpdate),
				}},
				Check: func(*terraform.State) error {
					if p := r.RADIUSUsers()[0]["x_password"]; p != "correct-horse-1" {
						return fmt.Errorf("not set back: %v", p)
					}
					return nil
				},
			},
			{ResourceName: srv, ImportState: true, ImportStateId: "home vpn", ImportStateVerify: true},
			{ResourceName: "dreamrouter_vpn_user.anne", ImportState: true, ImportStateId: "ANNE", ImportStateVerify: true},
			{ResourceName: "dreamrouter_radius_server.this", ImportState: true, ImportStateId: "radius", ImportStateVerify: true},
		},
	})
}

func TestVPNValidation(t *testing.T) {
	r := fakerouter.New()
	defer r.Close()
	server := func(body string) string {
		return fakeProviderConfig(r) + "resource \"dreamrouter_l2tp_server\" \"x\" {\n  name = \"VPN\"\n" + body + "\n}\n"
	}
	for name, tc := range map[string]struct{ cfg, want string }{
		"short key":       {server(`subnet = "192.168.3.1/24"` + "\n" + `pre_shared_key = "short"`), `at least 16 characters`},
		"network address": {server(`subnet = "192.168.3.0/24"` + "\n" + `pre_shared_key = "` + vpnKey1 + `"`), `is a network address`},
		"public subnet":   {server(`subnet = "8.8.8.1/24"` + "\n" + `pre_shared_key = "` + vpnKey1 + `"`), `private range`},
		"upper-case wan":  {server(`subnet = "192.168.3.1/24"` + "\n" + `interface = "WAN"` + "\n" + `pre_shared_key = "` + vpnKey1 + `"`), `write it "wan"`},
		"three dns":       {server(`subnet = "192.168.3.1/24"` + "\n" + `dns_servers = ["1.1.1.1", "8.8.8.8", "9.9.9.9"]` + "\n" + `pre_shared_key = "` + vpnKey1 + `"`), `at most 2`},
		"overlaps lan":    {server(`subnet = "192.168.1.129/25"` + "\n" + `pre_shared_key = "` + vpnKey1 + `"`), `overlaps network "Default"`},
		// The router itself refuses this; the provider says what to add.
		"no radius":      {server(`subnet = "192.168.3.1/24"` + "\n" + `pre_shared_key = "` + vpnKey1 + `"`), `add a dreamrouter_radius_server`},
		"short password": {fakeProviderConfig(r) + "resource \"dreamrouter_vpn_user\" \"x\" {\n  name = \"anne\"\n  password = \"short\"\n}\n", `at least 8 characters`},
		"bad secret":     {fakeProviderConfig(r) + "resource \"dreamrouter_radius_server\" \"x\" {\n  secret = \"has space\"\n}\n", `without spaces`},
		"profile no secret": {fakeProviderConfig(r) + "data \"dreamrouter_vpn_profile\" \"x\" {\n  server = \"home.duckdns.org\"\n  account = \"anne\"\n  password = \"p\"\n  shared_secret = \"\"\n}\n",
			`needs a shared secret`},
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
			t.Fatalf("invalid server left on the router: %v", n)
		}
	}
}
