package provider

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"

	"github.com/liketed/dreamrouter-go/fakerouter"
	"github.com/liketed/dreamrouter-go/unifi"
)

func certConfig(r *fakerouter.Router, name, crt, key string, active bool) string {
	return fakeProviderConfig(r) + fmt.Sprintf(`
resource "dreamrouter_certificate" "gw" {
  name            = %q
  certificate_pem = %q
  private_key_pem = %q
  active          = %t
}
`, name, crt, key, active)
}

func TestCertificateResource(t *testing.T) {
	r := fakerouter.New()
	defer r.Close()
	year := time.Now().AddDate(1, 0, 0)
	// The fake router is reached at 127.0.0.1.
	crt, key := fakerouter.NewCertificate(year, "gw.home.internal", "127.0.0.1")
	crt2, key2 := fakerouter.NewCertificate(year, "gw.home.internal", "127.0.0.1")
	expired, expiredKey := fakerouter.NewCertificate(time.Now().Add(-time.Minute), "old.home.internal")
	gw := "dreamrouter_certificate.gw"
	var firstID string
	active := func(want string) resource.TestCheckFunc {
		return func(*terraform.State) error {
			if got := r.ActiveCertificate(); got != want {
				return fmt.Errorf("active certificate %q, want %q", got, want)
			}
			return nil
		}
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		CheckDestroy: func(*terraform.State) error {
			if a := r.ActiveCertificate(); a != "" {
				return fmt.Errorf("%q still active", a)
			}
			return nil
		},
		Steps: []resource.TestStep{
			// Refused at plan time, before anything is sent.
			{Config: certConfig(r, "old", expired, expiredKey, true), ExpectError: regexp.MustCompile(`certificate expired`)},
			{Config: certConfig(r, "bad", crt, key2, true), ExpectError: regexp.MustCompile(`not the certificate's key`)},
			{
				Config: certConfig(r, "gw", crt, key, true),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(gw, "id"),
					resource.TestCheckResourceAttr(gw, "active", "true"),
					resource.TestCheckResourceAttr(gw, "names.#", "2"),
					resource.TestCheckResourceAttr(gw, "names.0", "gw.home.internal"),
					resource.TestCheckResourceAttr(gw, "names.1", "127.0.0.1"),
					resource.TestCheckResourceAttr(gw, "issuer", "gw.home.internal"),
					resource.TestMatchResourceAttr(gw, "fingerprint", regexp.MustCompile(`^([0-9A-F]{2}:){19}[0-9A-F]{2}$`)),
					resource.TestCheckResourceAttr(gw, "valid_to", year.UTC().Format(time.RFC3339)),
					resource.TestCheckResourceAttrWith(gw, "id", func(v string) error { firstID = v; return nil }),
					active("gw"),
				),
			},
			// No changes on a second plan.
			{Config: certConfig(r, "gw", crt, key, true), PlanOnly: true},
			// Deactivated in place: back to the router's own certificate.
			{
				Config: certConfig(r, "gw", crt, key, false),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(gw, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(resource.TestCheckResourceAttr(gw, "active", "false"), active("")),
			},
			// Activated outside Terraform: set back to inactive.
			{
				PreConfig: func() { activateFake(t, r) },
				Config:    certConfig(r, "gw", crt, key, false),
				Check:     active(""),
			},
			// A new certificate (renewal) replaces it.
			{
				Config: certConfig(r, "gw", crt2, key2, true),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(gw, plancheck.ResourceActionDestroyBeforeCreate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrWith(gw, "id", func(v string) error {
						if v == firstID {
							return fmt.Errorf("id unchanged after replacement")
						}
						return nil
					}),
					active("gw"),
				),
			},
		},
	})
}

// activateFake activates the fake router's only certificate, as someone
// would in the web interface.
func activateFake(t *testing.T, r *fakerouter.Router) {
	t.Helper()
	c, err := unifi.New(unifi.Config{Host: r.Host(), Username: fakerouter.Username, Password: fakerouter.Password, InsecureSkipVerify: true})
	if err != nil {
		t.Fatal(err)
	}
	list, err := c.ListCertificates(t.Context())
	if err != nil || len(list) != 1 {
		t.Fatalf("list: %v %v", list, err)
	}
	if err := c.SetCertificateActive(t.Context(), list[0].ID, true); err != nil {
		t.Fatal(err)
	}
}

func TestCertificateNeedsSuperAdmin(t *testing.T) {
	r := fakerouter.New()
	defer r.Close()
	r.SetCustomRole(true)
	crt, key := fakerouter.NewCertificate(time.Now().AddDate(1, 0, 0), "gw.home.internal", "127.0.0.1")
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		Steps: []resource.TestStep{{
			Config:      certConfig(r, "gw", crt, key, true),
			ExpectError: regexp.MustCompile(`Owner or a Super Administrator`),
		}},
	})
}

// The documented renewal: the name includes a hash of the certificate, and
// the new certificate is created (and activated) before the old one goes,
// so the router never falls back to its own certificate.
func renewableConfig(r *fakerouter.Router, crt, key string) string {
	return fakeProviderConfig(r) + fmt.Sprintf(`
locals {
  crt = %q
}
resource "dreamrouter_certificate" "gw" {
  name            = "gw.home.internal ${substr(sha256(local.crt), 0, 8)}"
  certificate_pem = local.crt
  private_key_pem = %q
  lifecycle {
    create_before_destroy = true
  }
}
`, crt, key)
}

func TestCertificateRenewal(t *testing.T) {
	r := fakerouter.New()
	defer r.Close()
	year := time.Now().AddDate(1, 0, 0)
	crt, key := fakerouter.NewCertificate(year, "gw.home.internal", "127.0.0.1")
	crt2, key2 := fakerouter.NewCertificate(year.AddDate(1, 0, 0), "gw.home.internal", "127.0.0.1")
	var first string
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		Steps: []resource.TestStep{
			{
				Config: renewableConfig(r, crt, key),
				Check: func(*terraform.State) error {
					first = r.ActiveCertificate()
					if !regexp.MustCompile(`^gw.home.internal [0-9a-f]{8}$`).MatchString(first) {
						return fmt.Errorf("active %q", first)
					}
					return nil
				},
			},
			{
				Config: renewableConfig(r, crt2, key2),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction("dreamrouter_certificate.gw", plancheck.ResourceActionCreateBeforeDestroy),
				}},
				Check: func(*terraform.State) error {
					c, _ := unifi.New(unifi.Config{Host: r.Host(), Username: fakerouter.Username, Password: fakerouter.Password, InsecureSkipVerify: true})
					list, err := c.ListCertificates(t.Context())
					if err != nil || len(list) != 1 || !list[0].Active || list[0].Name == first {
						return fmt.Errorf("after renewal: %+v %v", list, err)
					}
					return nil
				},
			},
		},
	})
}
