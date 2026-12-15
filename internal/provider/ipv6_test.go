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

func ipv6Config(r *fakerouter.Router, wanExtra, lanExtra string) string {
	return fakeProviderConfig(r) + fmt.Sprintf(`
resource "dreamrouter_wan" "i2" {
  name = "Internet 2"
  type = "dhcp"
  ipv6 = "dhcpv6"
  %s
}
resource "dreamrouter_network_ipv6" "lan" {
  network    = "Default"
  from       = dreamrouter_wan.i2.name
  %s
}
data "dreamrouter_status" "s" {
  depends_on = [dreamrouter_network_ipv6.lan]
}
`, wanExtra, lanExtra)
}

// As on the real router: Internet 2 gets IPv6 by DHCPv6 and delegates its
// prefix; the Default network takes a /64 of it.
func TestIPv6Resources(t *testing.T) {
	r := wanTestRouter(t)
	r.SetPortLink("eth4", true) // Internet 2 up
	lan, wan := "dreamrouter_network_ipv6.lan", "dreamrouter_wan.i2"
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy: func(*terraform.State) error {
			for _, n := range r.Networks() {
				if n["name"] == "Default" && n["ipv6_interface_type"] != "none" {
					return fmt.Errorf("Default still has IPv6: %v", n["ipv6_interface_type"])
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: ipv6Config(r, "", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(wan, "ipv6", "dhcpv6"),
					resource.TestCheckNoResourceAttr(wan, "ipv6_prefix_delegation"),
					resource.TestCheckResourceAttr(lan, "from", "Internet 2"),
					resource.TestCheckNoResourceAttr(lan, "prefix_id"),
					resource.TestCheckResourceAttr(lan, "addresses", "slaac"),
					resource.TestCheckResourceAttr(lan, "subnets.#", "1"),
					resource.TestCheckResourceAttr(lan, "subnets.0", "2001:db8:2200::1/64"),
					resource.TestCheckResourceAttr("data.dreamrouter_status.s", "wans.1.ipv6.0", "2001:db8:2200::"),
					func(*terraform.State) error {
						for _, n := range r.Networks() {
							if n["name"] == "Internet 2" && (n["wan_type_v6"] != "dhcpv6" || n["ipv6_wan_delegation_type"] != "pd") {
								return fmt.Errorf("Internet 2: %v %v", n["wan_type_v6"], n["ipv6_wan_delegation_type"])
							}
						}
						return nil
					},
				),
			},
			{Config: ipv6Config(r, "", ""), PlanOnly: true},
			// A fixed /64, in place.
			{
				Config: ipv6Config(r, "", `prefix_id = "1A"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(lan, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(lan, "prefix_id", "1A"),
					resource.TestCheckResourceAttr(lan, "subnets.0", "2001:db8:2200:1a::1/64"),
				),
			},
			{Config: ipv6Config(r, "", `prefix_id = "1A"`), PlanOnly: true},
			// A fixed prefix size the prefix ID doesn't fit: refused before anything is sent.
			{
				Config:      ipv6Config(r, "ipv6_pd_size = 60", `prefix_id = "1a"`),
				ExpectError: regexp.MustCompile(`prefix ID 1a doesn't fit Internet 2's /60`),
			},
			// Checked at plan time.
			{Config: ipv6Config(r, `ipv6_pd_size = 40`, ""), ExpectError: regexp.MustCompile(`between 48 and 64`)},
			{Config: ipv6Config(r, "", `prefix_id = "zz"`), ExpectError: regexp.MustCompile(`must be hex`)},
			{Config: ipv6Config(r, "ipv6_prefix_delegation = false\nipv6_pd_size = 56", ""), ExpectError: regexp.MustCompile(`ipv6_pd_size needs`)},
			// Back to what works, so the test's destroy has a valid configuration.
			{Config: ipv6Config(r, "", ""), Check: resource.TestCheckResourceAttr(lan, "subnets.0", "2001:db8:2200::1/64")},
		},
	})
}

func TestNetworkIPv6NeedsDHCPv6(t *testing.T) {
	r := wanTestRouter(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		Steps: []resource.TestStep{{
			Config: fakeProviderConfig(r) + `
resource "dreamrouter_network_ipv6" "lan" {
  network = "Default"
  from    = "wan"
}`,
			ExpectError: regexp.MustCompile(`Internet 1 doesn't get IPv6 by DHCPv6`),
		}},
	})
}
