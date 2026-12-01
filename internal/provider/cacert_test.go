package provider

import (
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/liketed/dreamrouter-go/fakerouter"
)

func caConfig(r *fakerouter.Router, caFile string) string {
	return fmt.Sprintf(`
provider "dreamrouter" {
  host         = %q
  username     = %q
  password     = %q
  insecure     = true # ignored: the CA decides
  ca_cert_file = %q
}
data "dreamrouter_status" "s" {}
`, r.Host(), fakerouter.Username, fakerouter.Password, caFile)
}

func TestProviderCACert(t *testing.T) {
	r := fakerouter.New()
	defer r.Close()
	r.Config.ErrorLog = nil
	dir := t.TempDir()
	routerCA, otherCA := filepath.Join(dir, "router.crt"), filepath.Join(dir, "other.crt")
	other, _ := fakerouter.NewCertificate(time.Now().AddDate(1, 0, 0), "ca.home.internal")
	if os.WriteFile(routerCA, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: r.Certificate().Raw}), 0o644) != nil ||
		os.WriteFile(otherCA, []byte(other), 0o644) != nil {
		t.Fatal("writing CA files")
	}
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providerFactories,
		Steps: []resource.TestStep{
			{Config: caConfig(r, otherCA), ExpectError: regexp.MustCompile(`isn't\s+signed\s+by\s+the\s+given\s+CA`)},
			{Config: caConfig(r, filepath.Join(dir, "missing.crt")), ExpectError: regexp.MustCompile(`Cannot read the CA certificate`)},
			// Last, so the test's final destroy has a working configuration.
			{Config: caConfig(r, routerCA), Check: resource.TestCheckResourceAttrSet("data.dreamrouter_status.s", "name")},
		},
	})
}
