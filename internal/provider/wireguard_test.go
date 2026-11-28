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

func wgConfig(r *fakerouter.Router, port int, ownKey string) string {
	return fakeProviderConfig(r) + fmt.Sprintf(`
resource "dreamrouter_wireguard_server" "home" {
  name   = "Home WG"
  subnet = "192.168.4.1/24"
  port   = %d
}
resource "dreamrouter_wireguard_user" "anne" {
  server_id = dreamrouter_wireguard_server.home.id
  name      = "anne"
}
resource "dreamrouter_wireguard_user" "laptop" {
  server_id         = dreamrouter_wireguard_server.home.id
  name              = "laptop"
  public_key        = %q
  use_preshared_key = false
  depends_on        = [dreamrouter_wireguard_user.anne]
}
data "dreamrouter_wireguard_config" "anne" {
  private_key       = dreamrouter_wireguard_user.anne.private_key
  address           = dreamrouter_wireguard_user.anne.address
  dns               = ["192.168.4.1"]
  server_public_key = dreamrouter_wireguard_server.home.public_key
  preshared_key     = dreamrouter_wireguard_user.anne.preshared_key
  endpoint          = "home.duckdns.org"
  port              = dreamrouter_wireguard_server.home.port
}
`, port, ownKey)
}

func TestWireGuardResources(t *testing.T) {
	r := fakerouter.New()
	defer r.Close()
	_, ownPub, _ := unifi.NewWireGuardKeyPair()
	srv, anne := "dreamrouter_wireguard_server.home", "dreamrouter_wireguard_user.anne"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy: func(*terraform.State) error {
			if len(r.WireGuardUsers()) != 0 {
				return fmt.Errorf("users left: %v", r.WireGuardUsers())
			}
			for _, n := range r.Networks() {
				if n["vpn_type"] == "wireguard-server" {
					return fmt.Errorf("server left: %v", n)
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: wgConfig(r, 51820, ownPub),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(srv, "interface", "wan"),
					resource.TestCheckResourceAttrSet(srv, "public_key"),
					resource.TestCheckResourceAttr(anne, "address", "192.168.4.2"),
					resource.TestCheckResourceAttr("dreamrouter_wireguard_user.laptop", "address", "192.168.4.3"),
					resource.TestCheckResourceAttr("dreamrouter_wireguard_user.laptop", "private_key", ""),
					resource.TestCheckResourceAttr("dreamrouter_wireguard_user.laptop", "preshared_key", ""),
					func(s *terraform.State) error {
						a := s.RootModule().Resources[anne].Primary.Attributes
						pub, err := unifi.WireGuardPublicKey(a["private_key"])
						if err != nil || pub != a["public_key"] {
							return fmt.Errorf("anne's keys don't match: %v", err)
						}
						for _, u := range r.WireGuardUsers() {
							if _, ok := u["private_key"]; ok {
								return fmt.Errorf("a private key reached the router: %v", u)
							}
							if u["name"] == "laptop" && u["public_key"] != ownPub {
								return fmt.Errorf("laptop: %v", u)
							}
						}
						conf := s.RootModule().Resources["data.dreamrouter_wireguard_config.anne"].Primary.Attributes["content"]
						for _, want := range []string{"PrivateKey = " + a["private_key"], "Address = 192.168.4.2/32", "Endpoint = home.duckdns.org:51820",
							"PublicKey = " + s.RootModule().Resources[srv].Primary.Attributes["public_key"], "PresharedKey = " + a["preshared_key"]} {
							if !strings.Contains(conf, want) {
								return fmt.Errorf("config lacks %q:\n%s", want, conf)
							}
						}
						return nil
					},
				),
			},
			{
				// A new port: the server changes in place, the users stay.
				Config: wgConfig(r, 51830, ownPub),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(srv, plancheck.ResourceActionUpdate),
					plancheck.ExpectResourceAction(anne, plancheck.ResourceActionNoop),
				}},
				Check: resource.TestCheckResourceAttr(srv, "port", "51830"),
			},
			{
				// Deleted in the web UI: created again, with new keys.
				PreConfig: func() {
					c := newRouteClient(t, r)
					for _, u := range r.WireGuardUsers() {
						if u["name"] == "anne" {
							if err := c.DeleteWireGuardUsers(t.Context(), u["network_id"].(string), []string{u["_id"].(string)}); err != nil {
								t.Fatal(err)
							}
						}
					}
				},
				Config: wgConfig(r, 51830, ownPub),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(anne, plancheck.ResourceActionCreate),
				}},
			},
			{ResourceName: srv, ImportState: true, ImportStateId: "home wg", ImportStateVerify: true},
			{ResourceName: "dreamrouter_wireguard_user.laptop", ImportState: true, ImportStateId: "Home WG/LAPTOP", ImportStateVerify: true},
			// The private key isn't on the router, so an import has none.
			{ResourceName: anne, ImportState: true, ImportStateId: "Home WG/anne", ImportStateVerify: true, ImportStateVerifyIgnore: []string{"private_key"}},
		},
	})
}

func TestWireGuardValidation(t *testing.T) {
	r := fakerouter.New()
	defer r.Close()
	server := func(body string) string {
		return fakeProviderConfig(r) + "resource \"dreamrouter_wireguard_server\" \"x\" {\n  name = \"WG\"\n" + body + "\n}\n"
	}
	for name, tc := range map[string]struct{ cfg, want string }{
		"network address": {server(`subnet = "192.168.4.0/24"` + "\n" + `port = 51820`), `is a network address`},
		"port zero":       {server(`subnet = "192.168.4.1/24"` + "\n" + `port = 0`), `between 1 and 65535`},
		"bad private key": {server(`subnet = "192.168.4.1/24"` + "\n" + `port = 51820` + "\n" + `private_key = "nope"`), `32 bytes in base64`},
		"upper-case wan":  {server(`subnet = "192.168.4.1/24"` + "\n" + `port = 51820` + "\n" + `interface = "WAN"`), `write it "wan"`},
		"bad public key": {fakeProviderConfig(r) + "resource \"dreamrouter_wireguard_user\" \"x\" {\n  server_id = \"x\"\n  name = \"a\"\n  public_key = \"short\"\n}\n",
			`32 bytes in base64`},
		"long name": {fakeProviderConfig(r) + "resource \"dreamrouter_wireguard_user\" \"x\" {\n  server_id = \"x\"\n  name = \"" + strings.Repeat("n", 33) + "\"\n}\n",
			`1 to 32 characters`},
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactories,
				Steps:                    []resource.TestStep{{Config: tc.cfg, ExpectError: regexp.MustCompile(tc.want)}},
			})
		})
	}
}
