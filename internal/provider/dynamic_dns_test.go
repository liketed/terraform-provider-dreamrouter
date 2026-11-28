package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/liketed/dreamrouter-go/fakerouter"
)

const (
	duckTok1 = "1a2b3c4d-0000-4000-8000-0123456789ab"
	duckTok2 = "ffffffff-0000-4000-8000-0123456789ab"
)

func ddnsConfig(r *fakerouter.Router, host, token string) string {
	return fakeProviderConfig(r) + fmt.Sprintf(`
resource "dreamrouter_dynamic_dns" "home" {
  service   = "duckdns"
  host_name = %q
  secret    = %q
}
resource "dreamrouter_dynamic_dns" "cf" {
  service   = "cloudflare"
  interface = "wan2"
  host_name = "home.example.com"
  login     = "example.com"
  secret    = "cf-api-token"
}
data "dreamrouter_dynamic_dns_entries" "all" {
  depends_on = [dreamrouter_dynamic_dns.home, dreamrouter_dynamic_dns.cf]
}
`, host, token)
}

func TestDynamicDNSResource(t *testing.T) {
	r := fakerouter.New()
	defer r.Close()
	home := "dreamrouter_dynamic_dns.home"
	stored := func(host string) map[string]any {
		for _, d := range r.DynamicDNS() {
			if d["host_name"] == host {
				return d
			}
		}
		return nil
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy: func(*terraform.State) error {
			if n := len(r.DynamicDNS()); n != 0 {
				return fmt.Errorf("%d entries left", n)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: ddnsConfig(r, "home.duckdns.org", duckTok1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(home, "id"),
					resource.TestCheckResourceAttr(home, "interface", "wan"),
					resource.TestCheckNoResourceAttr(home, "login"),
					resource.TestCheckResourceAttr("data.dreamrouter_dynamic_dns_entries.all", "entries.#", "2"),
					resource.TestCheckResourceAttr("data.dreamrouter_dynamic_dns_entries.all", "entries.0.host_name", "home.duckdns.org"),
					resource.TestCheckNoResourceAttr("data.dreamrouter_dynamic_dns_entries.all", "entries.0.login"),
					resource.TestCheckResourceAttr("data.dreamrouter_dynamic_dns_entries.all", "entries.1.login", "example.com"),
					func(*terraform.State) error {
						// DuckDNS's token goes in the login; Cloudflare's in the password.
						if d := stored("home.duckdns.org"); d["login"] != duckTok1 || d["x_password"] != "unused" {
							return fmt.Errorf("duckdns stored: %v", d)
						}
						if d := stored("home.example.com"); d["login"] != "example.com" || d["x_password"] != "cf-api-token" || d["interface"] != "wan2" {
							return fmt.Errorf("cloudflare stored: %v", d)
						}
						return nil
					},
				),
			},
			{
				// A new token and host name: changed in place.
				Config: ddnsConfig(r, "cabin.duckdns.org", duckTok2),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(home, plancheck.ResourceActionUpdate),
				}},
				Check: func(*terraform.State) error {
					if d := stored("cabin.duckdns.org"); d == nil || d["login"] != duckTok2 {
						return fmt.Errorf("stored: %v", r.DynamicDNS())
					}
					return nil
				},
			},
			{
				// Changed in the web UI the way its fields suggest (token as
				// the password): set back.
				PreConfig: func() {
					c := newRouteClient(t, r)
					id := stored("cabin.duckdns.org")["_id"].(string)
					if _, err := c.UpdateDynamicDNS(t.Context(), id, map[string]any{"login": "nouser", "x_password": duckTok2}); err != nil {
						t.Fatal(err)
					}
				},
				Config: ddnsConfig(r, "cabin.duckdns.org", duckTok2),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(home, plancheck.ResourceActionUpdate),
				}},
				Check: func(*terraform.State) error {
					if d := stored("cabin.duckdns.org"); d["login"] != duckTok2 || d["x_password"] != "unused" {
						return fmt.Errorf("not set back: %v", d)
					}
					return nil
				},
			},
			{
				// Deleted in the web UI: created again.
				PreConfig: func() {
					c := newRouteClient(t, r)
					if err := c.DeleteDynamicDNS(t.Context(), stored("cabin.duckdns.org")["_id"].(string)); err != nil {
						t.Fatal(err)
					}
				},
				Config: ddnsConfig(r, "cabin.duckdns.org", duckTok2),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(home, plancheck.ResourceActionCreate),
				}},
			},
			{ResourceName: home, ImportState: true, ImportStateId: "CABIN.duckdns.org", ImportStateVerify: true},
			{ResourceName: "dreamrouter_dynamic_dns.cf", ImportState: true, ImportStateId: "wan2/home.example.com", ImportStateVerify: true},
		},
	})
}

func TestDynamicDNSValidation(t *testing.T) {
	r := fakerouter.New()
	defer r.Close()
	for name, tc := range map[string]struct{ body, want string }{
		"bare duckdns name":   {`service = "duckdns"` + "\n" + `host_name = "home"` + "\n" + `secret = "` + duckTok1 + `"`, `write the full name home.duckdns.org`},
		"not a duckdns name":  {`service = "duckdns"` + "\n" + `host_name = "home.example.com"` + "\n" + `secret = "` + duckTok1 + `"`, `must be a DuckDNS name`},
		"login for duckdns":   {`service = "duckdns"` + "\n" + `host_name = "home.duckdns.org"` + "\n" + `login = "nouser"` + "\n" + `secret = "` + duckTok1 + `"`, `token is the login`},
		"not a duckdns token": {`service = "duckdns"` + "\n" + `host_name = "home.duckdns.org"` + "\n" + `secret = "hunter2"`, `login must be the account token`},
		"unknown service":     {`service = "nope"` + "\n" + `host_name = "h"` + "\n" + `secret = "p"`, `value must be one of`},
		"no login for noip":   {`service = "noip"` + "\n" + `host_name = "h.ddns.net"` + "\n" + `secret = "p"`, `needs a username`},
		"custom no server":    {`service = "custom"` + "\n" + `host_name = "h"` + "\n" + `login = "u"` + "\n" + `secret = "p"`, `custom service needs a server`},
		"bad interface":       {`service = "noip"` + "\n" + `interface = "eth4"` + "\n" + `host_name = "h"` + "\n" + `login = "u"` + "\n" + `secret = "p"`, `must be an internet connection`},
		"upper-case wan":      {`service = "noip"` + "\n" + `interface = "WAN"` + "\n" + `host_name = "h"` + "\n" + `login = "u"` + "\n" + `secret = "p"`, `write it "wan"`},
		"server for cf":       {`service = "cloudflare"` + "\n" + `host_name = "h.example.com"` + "\n" + `login = "example.com"` + "\n" + `server = "x"` + "\n" + `secret = "p"`, `uses no server`},
	} {
		t.Run(name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: providerFactories,
				Steps: []resource.TestStep{{
					Config:      fakeProviderConfig(r) + "resource \"dreamrouter_dynamic_dns\" \"x\" {\n" + tc.body + "\n}\n",
					ExpectError: regexp.MustCompile(tc.want),
				}},
			})
		})
	}
	// Two entries for the same name on the same connection.
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		Steps: []resource.TestStep{{
			Config: fakeProviderConfig(r) + `
resource "dreamrouter_dynamic_dns" "a" {
  service   = "duckdns"
  host_name = "home.duckdns.org"
  secret    = "` + duckTok1 + `"
}
resource "dreamrouter_dynamic_dns" "b" {
  service    = "duckdns"
  host_name  = "HOME.duckdns.org"
  secret     = "` + duckTok2 + `"
  depends_on = [dreamrouter_dynamic_dns.a]
}
`,
			ExpectError: regexp.MustCompile(`already exists`),
		}},
	})
	if n := len(r.DynamicDNS()); n != 0 {
		t.Fatalf("invalid entries left on the router: %v", r.DynamicDNS())
	}
}
