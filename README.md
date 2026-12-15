# Terraform provider for Dream Router 7 DNS and DHCP

Manage a UniFi Dream Router 7's (or other UniFi OS gateway's) local network settings with
Terraform or OpenTofu:

- **Static DNS records** (`dreamrouter_dns_record`) of every type the router supports:
  **A, AAAA, CNAME, MX, NS, SRV and TXT**.
- **DHCP reservations** (`dreamrouter_dhcp_reservation`): fixed IP addresses for devices.
- **Hosts** (`dreamrouter_host`): a device's fixed IP and its DNS name, managed together.
- **Network DHCP settings** (`dreamrouter_network_dhcp`): network boot (PXE), the TFTP
  server, and the DNS servers, lease time, NTP servers and domain name handed out on an
  existing network.
- **Blocked devices** (`dreamrouter_client_block`): devices that can't connect, by MAC
  address.
- **Port forwarding** (`dreamrouter_port_forward`): ports opened to the internet and
  forwarded to a device on your network.
- **SSH** (`dreamrouter_ssh`): SSH to the router and to adopted devices, on or off.
- **The router's HTTPS certificate** (`dreamrouter_certificate`): a certificate from your own
  certificate authority for the web interface and API, instead of the self-signed one.
- **Networks and Wi-Fi networks** (`dreamrouter_network`, `dreamrouter_wifi`): e.g. a Wi-Fi
  network for children with its own DNS servers.
- **Static routes** (`dreamrouter_static_route`, data source `dreamrouter_static_routes`):
  e.g. to a network behind another router on your LAN.
- **Dynamic DNS** (`dreamrouter_dynamic_dns`, data source `dreamrouter_dynamic_dns_entries`):
  keep a name such as `home.duckdns.org` pointed at your internet address.
- **VPN servers**: WireGuard (`dreamrouter_wireguard_server`, `dreamrouter_wireguard_user`,
  data source `dreamrouter_wireguard_config`) for the WireGuard app on every platform,
  OpenVPN (`dreamrouter_openvpn_server`, data source `dreamrouter_openvpn_config`) over TCP
  for networks that block other VPNs, and
  L2TP over IPsec (`dreamrouter_l2tp_server`, `dreamrouter_vpn_user`,
  `dreamrouter_radius_server`, data source `dreamrouter_vpn_profile`) for the built-in VPN
  clients of macOS, iOS and Windows.
- **IPv6** (`ipv6` on `dreamrouter_wan`, `dreamrouter_network_ipv6`): from your provider,
  with the delegated prefix shared out as a /64 per network.
- **Internet connections** (`dreamrouter_wan`): PPPoE login, VLAN, DHCP or static, DNS, and the
  port each connection uses, with automatic rollback; data sources `dreamrouter_wans` and
  `dreamrouter_ports`.
- Data sources for the router's DNS names (`dreamrouter_dns_records`), networks
  (`dreamrouter_networks`), current DHCP leases (`dreamrouter_leases`), devices
  (`dreamrouter_clients`), port forwards (`dreamrouter_port_forwards`) and the router's
  status (`dreamrouter_status`).

Everything is managed through the UniFi Network application's own API, so it is the same
as settings made in the web UI (**Settings → Routing → DNS**, and each client's fixed IP
and local DNS record): it appears there, survives reboots and firmware updates, and
reaches the router's DNS and DHCP server (dnsmasq) within about 10–20 seconds of an apply.

The API client and validation are shared with the [drctl](https://github.com/liketed/drctl)
command-line tool, in [dreamrouter-go](https://github.com/liketed/dreamrouter-go).

## Requirements

- Terraform 1.5+ (tested with Terraform 1.15 and 1.16). OpenTofu works too, but the
  provider isn't on the OpenTofu Registry yet; see [OpenTofu](#opentofu).
- A **local** UniFi OS admin account on the router, with permission to change network
  settings. A UI.com cloud account with SSO/2FA will not work.

## Installing

The provider is published on the Terraform Registry as
[`liketed/dreamrouter`](https://registry.terraform.io/providers/liketed/dreamrouter/latest),
with documentation for every resource and data source
([docs](https://registry.terraform.io/providers/liketed/dreamrouter/latest/docs)).
Add it to your configuration and run `terraform init`:

```hcl
terraform {
  required_providers {
    dreamrouter = {
      source  = "liketed/dreamrouter"
      version = "~> 0.1"
    }
  }
}

provider "dreamrouter" {}
```

```bash
export DREAMROUTER_PASSWORD='...'   # see Provider configuration below
terraform init
terraform plan
```

`terraform init` downloads the build for your platform (macOS, Linux, Windows or
FreeBSD, on amd64 or arm64 and more) and checks its signature. Releases are listed on
the [GitHub releases page](https://github.com/liketed/terraform-provider-dreamrouter/releases).

The provider is at version 0.x: its interface may still change between minor versions,
so pin it with `~> 0.1` (any 0.1.x) and read the release notes before moving to 0.2.

### OpenTofu

The provider isn't on the OpenTofu Registry yet. Until it is, OpenTofu users can build it
from source and use a `dev_overrides` block in `~/.tofurc`, as described below.

### Building from source

For local development, or to try unreleased changes, build the provider and tell
Terraform (or OpenTofu) to use your build instead of the registry's:

```bash
# Install the latest commit from GitHub into $(go env GOPATH)/bin (usually ~/go/bin):
go install github.com/liketed/terraform-provider-dreamrouter@latest

# Or build from a clone of this repository:
git clone https://github.com/liketed/terraform-provider-dreamrouter.git
cd terraform-provider-dreamrouter
go build -o terraform-provider-dreamrouter .
```

This needs Go 1.26 or later. Then add a `dev_overrides` block to `~/.terraformrc`
(Terraform) or `~/.tofurc` (OpenTofu), pointing at the **directory** that contains the
binary: `~/go/bin` after `go install`, or the clone's directory after `go build`. Use an
absolute path:

```hcl
provider_installation {
  dev_overrides {
    "liketed/dreamrouter" = "/Users/you/go/bin"
  }
  direct {}
}
```

With `dev_overrides` there is no need to run `terraform init` for this provider, and
Terraform prints a warning that development overrides are in effect, which is expected.
After changing the code, rebuild (or re-run `go install`) and the next `plan` uses the new
binary. Remove the `dev_overrides` entry to go back to the published version.

## Provider configuration

```hcl
provider "dreamrouter" {
  # All optional; shown with their defaults.
  host     = "192.168.1.1"   # or DREAMROUTER_HOST
  username = "admin"         # or DREAMROUTER_USERNAME, then UNIFI_USER
  site     = "default"
  insecure = true            # skip TLS verification (the router's certificate is self-signed;
                             # see dreamrouter_certificate to use your own and verify it)

  login_retry_timeout = "2m" # or DREAMROUTER_LOGIN_RETRY_TIMEOUT; "0" disables retrying
}
```

| Argument | Default | Environment variable | Meaning |
|---|---|---|---|
| `host` | `192.168.1.1` | `DREAMROUTER_HOST` | Router address, optionally with a port. |
| `username` | `admin` | `DREAMROUTER_USERNAME`, `UNIFI_USER` | Local UniFi OS account. |
| `password` | – (required) | `DREAMROUTER_PASSWORD`, `UNIFI_PASS` | Password for that account. |
| `site` | `default` | – | UniFi Network site name. |
| `insecure` | `true` | `DREAMROUTER_INSECURE` | Skip TLS certificate verification. Ignored with `ca_cert_file`. |
| `ca_cert_file` | – | `DREAMROUTER_CA_CERT` | Verify the router against this CA certificate (PEM). See [`dreamrouter_certificate`](#resource-dreamrouter_certificate). |
| `login_retry_timeout` | `2m` | `DREAMROUTER_LOGIN_RETRY_TIMEOUT` | How long to keep retrying when the router's login limit is reached. See [Login limit](#login-limit). |

Set the password in the environment rather than in configuration:

```bash
read -s DREAMROUTER_PASSWORD; export DREAMROUTER_PASSWORD
```

`UNIFI_PASS` also works, so the same variable can serve the command-line scripts.

## Resource: `dreamrouter_dns_record`

```hcl
resource "dreamrouter_dns_record" "nas" {
  type  = "A"
  name  = "nas.home.internal"
  value = "192.168.1.50"
}
```

| Argument | Required | Notes |
|---|---|---|
| `type` | yes | `A`, `AAAA`, `CNAME`, `MX`, `NS`, `SRV` or `TXT`. Changing it replaces the record. |
| `name` | yes | e.g. `nas.home.internal`. For SRV: `_service._protocol.domain`, e.g. `_sip._tcp.home.internal`. Changing it replaces the record. |
| `value` | yes | See the table below. |
| `ttl` | no | Seconds, for A, AAAA and CNAME only. `0` (default) means automatic. |
| `priority` | no | MX and SRV only. Default `0`. |
| `weight` | no | SRV only. Default `0`. |
| `port` | no | SRV only. Default `0`. |
| `enabled` | no | Default `true`. A disabled record is kept on the router but not served. |

`id` is exported: the record's ID on the router. Every other change is made in place.

What `value` means for each type, and the rules the router enforces (the provider checks
them during `plan`, before anything is sent):

| Type | `value` | Extra fields | Router behaviour |
|---|---|---|---|
| A | IPv4 address | `ttl` | Several A records may share a name (round robin). |
| AAAA | IPv6 address | `ttl` | |
| CNAME | target hostname | `ttl` | A CNAME can't share its name with any other record, can't point to itself, and chains can't loop. |
| MX | mail server hostname | `priority` | |
| NS | **IP address** of a DNS server | – | The router implements NS records as conditional forwarders (dnsmasq `server=/name/ip`): queries for the name and its subdomains are forwarded to that server. |
| SRV | target hostname | `priority`, `weight`, `port` | |
| TXT | text | – | Double quotes are only allowed around the whole value (`"\"hello world\""`), and each line is at most 255 characters. |

### Examples

```hcl
locals {
  hosts = {
    "nas.home.internal"     = "192.168.1.50"
    "printer.home.internal" = "192.168.1.60"
  }
}

resource "dreamrouter_dns_record" "host" {
  for_each = local.hosts
  type     = "A"
  name     = each.key
  value    = each.value
}

resource "dreamrouter_dns_record" "files" {
  type  = "CNAME"
  name  = "files.home.internal"
  value = dreamrouter_dns_record.host["nas.home.internal"].name
  ttl   = 300
}

resource "dreamrouter_dns_record" "sip" {
  type     = "SRV"
  name     = "_sip._tcp.home.internal"
  value    = "pbx.home.internal"
  priority = 10
  weight   = 5
  port     = 5060
}
```

A fuller example with every type is in [`examples/basic/main.tf`](examples/basic/main.tf).

### Import

Existing records (for example ones created in the web UI or with the command-line
scripts) can be brought under Terraform without recreating them. The import ID is
`TYPE/name`, or `TYPE/name/value` when several records share a type and name:

```bash
terraform import 'dreamrouter_dns_record.host["nas.home.internal"]' A/nas.home.internal
terraform import dreamrouter_dns_record.rr A/rr.home.internal/192.168.1.11
```

Or with `import` blocks (Terraform 1.5+), which also work with `for_each` (1.7+):

```hcl
import {
  for_each = local.hosts
  to       = dreamrouter_dns_record.host[each.key]
  id       = "A/${each.key}"
}
```

The router's record ID also works as an import ID. If you try to create a record that
already exists, the error message shows the import command to use instead.

### Drift

`terraform plan` compares every managed record with the router. A record edited in the
web UI is changed back in place; a record deleted in the web UI is recreated.

### Several Terraform projects, and records created elsewhere

Each project only manages the records in its own state. Records created by other
Terraform projects, in the web UI, or with drctl are left alone:
they don't appear in `plan`, aren't warned about, and are never changed or deleted,
including by `terraform destroy`. Several projects can therefore share one router, and
can even use the same name with different record types or values (e.g. an A record in
one project and an AAAA record for the same name in another).

A given record (same type, name and value) should belong to **one** project:

- If a second project tries to create a record another project already created, the
  router rejects it as a duplicate and the apply fails with an "already exists" error;
  nothing is changed or deleted. Remove the record from one of the configurations.
- Don't `terraform import` a record that another project manages. Both projects would
  then own it, and destroying either one would delete it for both.

A static record can't use a name that is already a device's DNS name (see
[`dreamrouter_host`](#resource-dreamrouter_host)); the apply fails with an error saying so.

## Resource: `dreamrouter_dhcp_reservation`

A fixed IP address for a device, identified by its MAC address.

```hcl
resource "dreamrouter_dhcp_reservation" "printer" {
  mac  = "aa:bb:cc:dd:ee:02"
  ip   = "192.168.1.60"
  name = "printer"   # optional: the name shown in the web UI
}
```

| Argument | Required | Notes |
|---|---|---|
| `mac` | yes | Lower-case colon form, `aa:bb:cc:dd:ee:ff` (the form the router uses; other forms are rejected with the correct spelling). Changing it replaces the reservation. |
| `ip` | yes | Must be in one of the router's networks, not the router's own, network or broadcast address, and not reserved for another device. Changed in place. |
| `name` | no | Device name shown in the web UI. If not set, a device the router already knows keeps its name. |
| `network_id` | no | Network the IP belongs to (see [`dreamrouter_networks`](#data-source-dreamrouter_networks)). Defaults to the network whose subnet contains `ip`. |
| `forget_on_destroy` | no | Default `false`: destroy removes only the reservation and keeps the device (its name and history). `true` removes the device from the router entirely. |

- A device the router doesn't know yet (never connected) is created with the reservation.
- The provider **won't take over a device that already has a reservation** (made in the
  web UI, with drctl, or by another project). The apply fails and shows the
  `terraform import` command to use if nothing else manages it.
- If another device currently uses the IP, the apply warns: that device gets another
  address when its lease renews.
- Drift: a changed IP is set back; a reservation removed in the web UI is recreated.
- Import by MAC address: `terraform import dreamrouter_dhcp_reservation.printer aa:bb:cc:dd:ee:02`.

## Resource: `dreamrouter_host`

A device with a fixed IP address **and** a DNS name. The router serves the name like an A
record, but stores it on the device and only serves it while the device has a fixed IP,
so the two are managed together.

```hcl
resource "dreamrouter_host" "nas" {
  name = "nas.home.internal"
  ip   = "192.168.1.50"
  mac  = "aa:bb:cc:dd:ee:01"
}

resource "dreamrouter_dns_record" "files" {
  type  = "CNAME"
  name  = "files.home.internal"
  value = dreamrouter_host.nas.name
}
```

`ip`, `mac`, `network_id` and `forget_on_destroy` work as for
`dreamrouter_dhcp_reservation`. `name` is the DNS name; changing it renames the host in
place. It can't be a static DNS record's name or another device's DNS name: the apply
fails and says which record is in the way. `device_name` sets the name shown in the web
UI; a new device is labelled with the host name.

Use either `dreamrouter_host` or `dreamrouter_dhcp_reservation` for a device, not both.
Drift: a changed IP or name is set back, a DNS name turned off in the web UI is turned
back on, and a removed reservation is recreated. Import by host name (or MAC address):
`terraform import dreamrouter_host.nas nas.home.internal`.

## Resource: `dreamrouter_network_dhcp`

DHCP settings of an existing network: network boot (PXE), the TFTP server, and the DNS
servers, lease time, NTP servers and domain name handed out. It never creates or deletes
networks.

```hcl
resource "dreamrouter_network_dhcp" "lan" {
  network = "Default"

  boot = {                              # omit to keep network boot off
    server = "192.168.1.20"
    file   = "netboot.xyz.efi"
  }

  tftp_server = "tftp.home.internal"    # optional (DHCP option 66)

  # Optional; each one left out is left alone.
  dns_servers = ["192.168.1.1", "1.1.1.1"]  # [] hands out the router itself (the default)
  lease_time  = 43200                       # seconds; default 86400
  ntp_servers = ["192.168.1.1"]             # [] hands out none (the default)
  domain_name = "home.internal"             # default "localdomain"
}
```

| Argument | Required | Notes |
|---|---|---|
| `network` | yes | Network name, e.g. `Default` (case-insensitive). Changing it replaces the resource. |
| `boot.server` | with `boot` | IPv4 address of the boot server. |
| `boot.file` | with `boot` | File a network-booting machine should load; may include a path. No spaces or commas. |
| `tftp_server` | no | TFTP server name or IP handed out as DHCP option 66 (e.g. for IP phones). |
| `dns_servers` | no | Up to 4 IPv4 addresses; `[]` hands out the router itself. Left out: not managed. |
| `lease_time` | no | Seconds, 120 (2 minutes) to 31536000 (a year). Left out: not managed. |
| `ntp_servers` | no | Up to 2 IPv4 addresses (DHCP option 42); `[]` hands out none. Left out: not managed. |
| `domain_name` | no | Search domain handed out, e.g. `home.internal`. Left out: not managed. |

- These are the web UI's **Network Boot**, **Network Boot Server IP**, **Network Boot
  Filename** and **TFTP Server** settings. Devices pick up changes the next time they ask
  for an address; a network-booting machine does so when it starts.
- The TFTP server is **independent of `boot`**: the router hands it out whenever it is set.
- Removing `boot` turns network boot off; the router keeps the last server and file
  stored, as the web UI does. **Destroying** the resource turns network boot off, clears
  the boot server and stops handing out the TFTP server. (The router doesn't allow
  clearing a stored boot file, so that stays, inactive.)
- The router accepts values that would break its dnsmasq configuration (commas, spaces,
  a host name as the server); the provider rejects them at plan time. The same goes for
  DNS servers: the router stores anything (host names, several in one field, IPv6,
  gaps), and it accepts lease times down to 0 seconds (dnsmasq raises anything under 2
  minutes to 2 minutes).
- **`dns_servers`, `lease_time`, `ntp_servers` and `domain_name` are only managed when
  set**, so adding the resource (or upgrading the provider) never changes DHCP options you
  haven't put in the configuration. Destroying the resource puts the managed ones back
  to the router's defaults. Devices pick up changes when they renew their lease.
- **One boot file per network, and no per-device boot settings**: the router only exposes
  a single file per network, and reservations hold just a MAC address and IP. For
  different behaviour per machine (or UEFI vs BIOS), hand out a boot loader such as iPXE
  or netboot.xyz that decides per machine on the server.
- Manage each network from one `dreamrouter_network_dhcp` resource only. Drift (e.g. a
  boot server changed in the web UI) is set back. Import by network name:
  `terraform import dreamrouter_network_dhcp.lan Default`.

## Resources: `dreamrouter_network` and `dreamrouter_wifi`

A network is a VLAN with its own subnet and DHCP (and so its own DNS servers); a Wi-Fi
network's devices join one network. Together they give a group of devices different DNS,
for example AdGuard DNS Family for children:

```hcl
resource "dreamrouter_network" "kids" {
  name        = "Kids"
  vlan        = 30
  subnet      = "192.168.30.1/24"                # the router's address on it
  dns_servers = ["94.140.14.15", "94.140.15.16"] # AdGuard DNS Family
}

variable "kids_wifi_password" {
  type      = string
  sensitive = true
}

resource "dreamrouter_wifi" "kids" {
  name       = "home-kids"
  password   = var.kids_wifi_password
  network_id = dreamrouter_network.kids.id
  # bands = ["2g", "5g", "6g"]; hidden = true; enabled = false
}
```

- **Network:** `vlan` (2–4094) and `subnet` can't be changed in place; changing them
  replaces the network. `dhcp_start`/`dhcp_stop` default to `.6` and the last address but
  one. `dns_servers` left out isn't managed here (so `dreamrouter_network_dhcp` can manage
  it instead). The provider checks what the router doesn't: a unique name and a private
  subnet (the router accepts e.g. `8.8.8.1/24`, which would hide those internet addresses).
  A network still used by a Wi-Fi network isn't deleted.
- **Wi-Fi network:** WPA2/WPA3 with a password, on all access points; `bands` defaults to
  2.4 and 5 GHz. The provider refuses duplicate names (the router accepts them, even the
  name of an existing Wi-Fi network) and passwords the router accepts but devices can't
  use. A password changed in the web UI is set back.
- **Every change to a Wi-Fi network briefly disconnects all Wi-Fi devices**, on every Wi-Fi
  network, while the access points apply it (about 15–30 seconds); the provider warns
  each time. It refuses to disable or delete the Wi-Fi network the machine running
  Terraform is connected through.
- **DNS from DHCP is a default, not a lock:** a device can still use other DNS (set by
  hand, "Private DNS" on Android, DNS over HTTPS in browsers, iCloud Private Relay).
- Import by name: `terraform import dreamrouter_network.kids Kids`,
  `terraform import dreamrouter_wifi.kids home-kids`. The router's own network (Default)
  can't be imported as a `dreamrouter_network`; use `dreamrouter_network_dhcp` for it.

## Resource: `dreamrouter_wan`

The settings of an existing internet connection ("Internet 1", "Internet 2"), and
optionally the port it uses:

```hcl
resource "dreamrouter_wan" "failover" {
  name     = "Internet 2"
  type     = "pppoe"            # or "dhcp", or "static" with ip = "203.0.113.10/24" and gateway
  username = "eir@eir.ie"
  password = var.eir_password   # sensitive
  vlan     = 10                 # left out: no VLAN
  port     = "Port 3"           # name, number or interface; left out: not managed
  # dns_servers = ["1.1.1.1"]   # the router's own DNS; left out: the provider's
  # primary  = true             # make this the primary connection
}
```

- **Changing a working connection makes it reconnect.** The provider gives the router 20
  seconds, then watches for up to 2 minutes; **if the connection doesn't come back, it puts
  the previous settings (or ports) back** and the apply fails with that message.
- `port` moves the connection; the port it leaves becomes a LAN port. The web UI numbers
  ports from 1 (Port 3 is `eth2`). The provider refuses a port with LAN devices on it
  (`force_port = true` to insist), a port another connection uses, and the port the machine
  running Terraform is connected to.
- **Review plans for the primary connection carefully**: it carries your internet, and a
  wrong value takes it down until the rollback. The router's connections can't be deleted,
  so destroying the resource leaves the connection as it is.
- `primary = true` makes the connection the primary one: new traffic goes out through it
  and the previous primary becomes its failover. The provider refuses a connection that is
  down, checks that traffic really moves, and switches back if it doesn't within 2 minutes.
  Set it on one connection only; `primary = false` only checks (it doesn't switch away).
  Open connections break and reconnect, and the public IP changes.
- A password or port changed in the web UI is set back. Import by name:
  `terraform import dreamrouter_wan.failover "Internet 2"`.
- Data sources: `dreamrouter_wans` (each connection's port, type, login, VLAN, up/down, IP and
  role) and `dreamrouter_ports` (each port's interface, media, link, speed and role).
  `dreamrouter_status` also has `wans`, every connection's live state.

## Resource: `dreamrouter_dynamic_dns`

A dynamic DNS entry: the router keeps `host_name` at a dynamic DNS service pointed at an
internet connection's address (**Settings → Internet → a WAN → Dynamic DNS**).

```hcl
resource "dreamrouter_dynamic_dns" "home" {
  service   = "duckdns"
  host_name = "home.duckdns.org"   # the full name
  secret    = var.duckdns_token    # no login for DuckDNS
  # interface = "wan"              # or "wan2", …
}

resource "dreamrouter_dynamic_dns" "cloudflare" {
  service   = "cloudflare"
  host_name = "home.example.com"
  login     = "example.com"        # the zone
  secret    = var.cloudflare_token # an API token
}

data "dreamrouter_dynamic_dns_entries" "all" {}   # every entry, without secrets
```

- **DuckDNS has no username:** the router sends the *login* field as the token and ignores
  the password, so an entry made in the web UI with the token as the password never
  updates. The provider puts `secret` where the service reads it, refuses a `login` for
  DuckDNS, and sets such an entry back if it is changed in the web UI.
- The provider also checks what the web UI doesn't: DuckDNS host names must be the full
  name (with only `home` the router can't look up the current address and updates on every
  run), DuckDNS secrets must look like a DuckDNS token, and a second entry for the same
  name and connection (e.g. a new token added instead of changed) is refused.
- Changing `service` replaces the entry; anything else changes it in place. A deleted
  entry is created again. Import by host name, `INTERFACE/HOST-NAME` or ID:
  `terraform import dreamrouter_dynamic_dns.home home.duckdns.org`.
- `secret` is sensitive but, like every Terraform secret, stored in the state.

## VPN server: `dreamrouter_wireguard_server` and `dreamrouter_wireguard_user`

**WireGuard** is the VPN to choose unless a device can't install an app: it is faster and
simpler than L2TP, uses modern cryptography, and the free **WireGuard app** exists for
**macOS, iOS, iPadOS, Android, Windows and Linux**. Each device has its own key pair, so a
lost phone is removed without touching the others. WireGuard needs no RADIUS server.

| | |
|---|---|
| `dreamrouter_wireguard_server` | The server: its clients' network, UDP port, internet connection and key pair. There can be several. |
| `dreamrouter_wireguard_user` | A device that can connect: its address and key pair. |
| `dreamrouter_wireguard_config` (data source) | The device's configuration file, to import into the WireGuard app. |

The requirements are the same as for [L2TP](#vpn-server-dreamrouter_l2tp_server-dreamrouter_vpn_user-dreamrouter_radius_server):
a **public IPv4 address**, a **dynamic DNS name** such as `home.duckdns.org`, and the
**internet connection that is up**. Use a private network for VPN clients that no network
uses, e.g. `192.168.4.1/24`.

### A complete WireGuard VPN

```hcl
terraform {
  required_providers {
    dreamrouter = { source = "liketed/dreamrouter" }
    local       = { source = "hashicorp/local" }
  }
}

provider "dreamrouter" {} # DREAMROUTER_HOST, DREAMROUTER_USERNAME, DREAMROUTER_PASSWORD

locals {
  endpoint = "home.duckdns.org" # your dynamic DNS name
  devices  = ["anne-phone", "anne-laptop", "bob-phone"]
}

resource "dreamrouter_wireguard_server" "home" {
  name      = "WireGuard VPN"
  subnet    = "192.168.4.1/24"
  port      = 51820
  interface = "wan" # or "wan2": the connection that is up
}

# The provider makes each device's key pair; the router only gets the public key.
resource "dreamrouter_wireguard_user" "device" {
  for_each  = toset(local.devices)
  server_id = dreamrouter_wireguard_server.home.id
  name      = each.key
}

data "dreamrouter_wireguard_config" "device" {
  for_each          = dreamrouter_wireguard_user.device
  private_key       = each.value.private_key
  address           = each.value.address
  preshared_key     = each.value.preshared_key
  dns               = ["192.168.4.1"] # the router, on the VPN subnet
  server_public_key = dreamrouter_wireguard_server.home.public_key
  endpoint          = local.endpoint
  port              = dreamrouter_wireguard_server.home.port
}

resource "local_sensitive_file" "conf" {
  for_each        = data.dreamrouter_wireguard_config.device
  filename        = "${path.module}/${each.key}.conf"
  content         = each.value.content
  file_permission = "0600"
}
```

```bash
terraform init
terraform apply      # writes anne-phone.conf, anne-laptop.conf, bob-phone.conf
```

- **The router accepts WireGuard on the UDP port from the internet.** WireGuard doesn't
  answer anything not signed with a key it knows.
- **Keys:** the provider makes the server's key pair (or set `private_key`) and each user's
  (the private key is kept in the Terraform state, so the configuration can be written; keep
  the state private). For a device that makes its own keys, set `public_key` instead: its
  private key never leaves the device, and you set up that device by hand.
- Each user gets the next free `address` unless you set one, and a random preshared key
  (`use_preshared_key = false` leaves it out). `allowed_ips` on the data source sends only
  some networks through the VPN, e.g. `["192.168.1.0/24", "192.168.4.0/24"]`.
- **A lost or stolen device:** remove its user (from `local.devices`), and apply. It takes
  effect at once, even if the device is connected: the router drops everything from a key
  it no longer has. **New keys
  for a device:** `terraform apply -replace='dreamrouter_wireguard_user.device["anne-phone"]'`,
  then import its new file.
- A user deleted in the web UI is created again (with new keys: import the new file).
  Changing `port` changes the server in place, and every device needs a new file (they are
  rewritten on apply). Destroying the server deletes its users.
- Import: `terraform import dreamrouter_wireguard_server.home "WireGuard VPN"` and
  `terraform import 'dreamrouter_wireguard_user.device["anne-phone"]' "WireGuard VPN/anne-phone"`.
  The router doesn't have users' private keys, so an imported user has none: give it new keys
  with `-replace` to write its file.

### Setting up devices

Install the **WireGuard app** (App Store, Google Play, <https://www.wireguard.com/install/>),
then import the device's `.conf` file:

- **iPhone / iPad:** AirDrop the file and open it with WireGuard, or **+** → **Create from
  file or archive**. Or show it as a QR code on your computer (`qrencode -t ansiutf8 <
  anne-phone.conf`) and use **+** → **Create from QR code**.
- **Android:** **+** → **Scan from QR code** or **Import from file or archive**.
- **macOS / Windows:** **Import tunnel(s) from file**.
- **Linux:** `sudo cp anne-laptop.conf /etc/wireguard/wg0.conf && sudo wg-quick up wg0`.

Delete the file once it is imported: it holds the device's private key. **Test from
outside your home** (a phone on mobile data with Wi-Fi off): the app shows a handshake once
the router answers, and the router's address (e.g. `http://192.168.1.1`) then opens.

### Troubleshooting

- **No handshake:** the server is on a connection without an address (the provider warns;
  set `interface` to the one that is up), the dynamic DNS name doesn't point at your
  address, or the router has no public address.
- **A handshake but nothing loads:** the file was made with `allowed_ips` for some networks
  only, or for another server.
- **It stopped after a key or port change:** the device has the old file; import the new one.

## VPN server: `dreamrouter_openvpn_server`

**OpenVPN** is for networks that block other VPNs: over **TCP** it gets through hotel,
office and school networks that stop WireGuard and L2TP (both UDP). It needs the **OpenVPN
Connect** app or another OpenVPN client; otherwise prefer WireGuard (above). Its users are
the same `dreamrouter_vpn_user` resources as the L2TP server's, signing in through the
router's RADIUS server, and one `.ovpn` file (data source `dreamrouter_openvpn_config`)
serves them all. The router makes the certificates.

```hcl
resource "random_password" "radius" {
  length  = 32
  special = false
}

resource "dreamrouter_radius_server" "this" {
  secret = random_password.radius.result
}

resource "dreamrouter_openvpn_server" "home" {
  name      = "OpenVPN"
  subnet    = "192.168.5.1/24"
  protocol  = "tcp" # or "udp" (the default)
  port      = 1194  # not TCP 22, 80, 443 or 8443: the router's own
  interface = "wan" # the connection that is up

  depends_on = [dreamrouter_radius_server.this]
}

resource "random_password" "anne" {
  length  = 20
  special = false
}

resource "dreamrouter_vpn_user" "anne" {
  name       = "anne"
  password   = random_password.anne.result
  depends_on = [dreamrouter_radius_server.this]
}

data "dreamrouter_openvpn_config" "home" {
  server_id = dreamrouter_openvpn_server.home.id
  endpoint  = "home.duckdns.org" # your dynamic DNS name
}

resource "local_sensitive_file" "ovpn" {
  filename        = "${path.module}/home.ovpn"
  content         = data.dreamrouter_openvpn_config.home.content
  file_permission = "0600"
}
```

- Import `home.ovpn` into OpenVPN Connect and sign in with the user's name and password
  (`terraform output`, or the random_password result). **Test from outside your home.**
- The file sends all traffic through the VPN: the router's own file only routes the LAN, and
  then iPhones and Macs don't resolve names on the LAN. `split_tunnel = true` keeps it that way.
- The router allows one OpenVPN server. `protocol` and `port` change in place, and every
  device then needs the new file. TCP 22, 80, 443 and 8443 are refused: the router's web UI
  listens on 443 on every interface, so a VPN there couldn't start and the router's own
  service would be exposed instead.
- Right after the server is created the router takes a few seconds to make its certificates;
  the data source waits. Import: `terraform import dreamrouter_openvpn_server.home OpenVPN`.
- **Someone should lose access:** remove their `dreamrouter_vpn_user`. The password is only
  checked when a device connects, so a connected device stays connected until it
  disconnects; to cut it off now, set `enabled = false`, apply, then set it back (the same
  holds for the L2TP server).
- **Troubleshooting:** "Auth failed" is a wrong user name or password; names on the LAN not
  resolving means a split-tunnel file; no connection at all is the same as for WireGuard.

## VPN server: `dreamrouter_l2tp_server`, `dreamrouter_vpn_user`, `dreamrouter_radius_server`

A VPN lets your laptop or phone use your home network from anywhere: reach devices at
home, and send your traffic out through your home connection. The router's **L2TP over
IPsec** server works with the VPN clients built into **macOS, iOS, iPadOS and Windows**, so
nothing has to be installed on them. Android 12 and later have no L2TP client, so they can't
use it: use WireGuard (above) for them, and for anything that can install an app.

Three resources make up the VPN, and a data source writes a profile that sets up Macs,
iPhones and iPads:

| | |
|---|---|
| `dreamrouter_radius_server` | The router's own RADIUS server, which VPN users sign in through. One per router. |
| `dreamrouter_l2tp_server` | The VPN server: its clients' network, pre-shared key and internet connection. One per router. |
| `dreamrouter_vpn_user` | A person (or device) who can sign in, with a password. |
| `dreamrouter_vpn_profile` (data source) | An Apple configuration profile (.mobileconfig) with every setting a device needs. |

### Before you start

1. **The router needs a public IPv4 address.** Compare the address of the connection in
   `dreamrouter_wans` (or the router's status) with the one websites see, e.g. from
   <https://ifconfig.me> on a computer at home. If they differ, or the router's starts with
   `100.64`–`100.127`, your provider shares addresses between customers (CGNAT) and nothing
   on the internet can reach the router.
2. **Give your address a name** that keeps working when it changes, with dynamic DNS (see
   `dreamrouter_dynamic_dns`), e.g. `home.duckdns.org`. Clients connect to that name.
3. **Use the internet connection that is up.** With two connections, check which one has an
   address:

   ```hcl
   data "dreamrouter_wans" "all" {}

   output "wans" {
     value = [for w in data.dreamrouter_wans.wans : "${w.network_group}: ${w.up ? w.ip : "down"} (${w.role})"]
   }
   ```

   `WAN` is `interface = "wan"`, `WAN2` is `"wan2"`. A VPN server on a connection without an
   address doesn't start; the provider warns when you pick one.
4. **Choose a network for VPN clients:** a private range none of your networks uses, written
   as the router's address on it, e.g. `192.168.3.1/24` (clients get 192.168.3.2–254).

### A complete VPN

This creates the VPN with two users and writes a profile for each. The secrets come from
the `random` provider; nothing secret is written in the configuration.

```hcl
terraform {
  required_providers {
    dreamrouter = { source = "liketed/dreamrouter" }
    random      = { source = "hashicorp/random" }
    local       = { source = "hashicorp/local" }
  }
}

provider "dreamrouter" {} # DREAMROUTER_HOST, DREAMROUTER_USERNAME, DREAMROUTER_PASSWORD

locals {
  vpn_name   = "Home VPN"
  vpn_server = "home.duckdns.org" # your dynamic DNS name
  vpn_users  = ["anne", "bob"]
}

resource "random_password" "radius" {
  length  = 32
  special = false
}

resource "random_password" "vpn_key" {
  length  = 32
  special = false
}

resource "random_password" "user" {
  for_each = toset(local.vpn_users)
  length   = 20
  special  = false
}

# Users sign in through the router's RADIUS server.
resource "dreamrouter_radius_server" "this" {
  secret = random_password.radius.result
}

resource "dreamrouter_l2tp_server" "home" {
  name           = local.vpn_name
  subnet         = "192.168.3.1/24"
  pre_shared_key = random_password.vpn_key.result
  interface      = "wan" # or "wan2": the connection that is up

  depends_on = [dreamrouter_radius_server.this]
}

resource "dreamrouter_vpn_user" "user" {
  for_each = toset(local.vpn_users)
  name     = each.key
  password = random_password.user[each.key].result

  depends_on = [dreamrouter_radius_server.this]
}

# One profile per user, for their Mac, iPhone or iPad.
data "dreamrouter_vpn_profile" "user" {
  for_each      = dreamrouter_vpn_user.user
  name          = local.vpn_name
  server        = local.vpn_server
  account       = each.value.name
  password      = each.value.password
  shared_secret = dreamrouter_l2tp_server.home.pre_shared_key
}

resource "local_sensitive_file" "profile" {
  for_each        = data.dreamrouter_vpn_profile.user
  filename        = "${path.module}/${each.key}.mobileconfig"
  content         = each.value.content
  file_permission = "0600"
}

# For devices set up by hand (Windows, or typing it in):
output "vpn_pre_shared_key" {
  value     = dreamrouter_l2tp_server.home.pre_shared_key
  sensitive = true
}

output "vpn_passwords" {
  value     = { for name, u in dreamrouter_vpn_user.user : name => u.password }
  sensitive = true
}
```

```bash
terraform init
terraform apply
terraform output -raw vpn_pre_shared_key     # for devices set up by hand
terraform output -json vpn_passwords
```

- **Enabled, the server opens the router to IPsec from the internet** (UDP 500 and 4500,
  and ESP) on the connection, and accepts L2TP (UDP 1701) only inside IPsec. The RADIUS
  server listens on the LAN; the firewall keeps it unreachable from the internet.
- `depends_on` makes Terraform turn the RADIUS server on first; without it the router refuses
  the server (`api.err.RadiusServerNotEnabled`) and the provider says what to add.
- `enabled = false` closes the ports and keeps the configuration. `dns_servers` (at most two)
  gives clients DNS servers other than the router; `legacy_ciphers = true` lets old clients
  in (less secure); `require_mschapv2 = true` accepts only MS-CHAPv2.
- The pre-shared key, passwords and the RADIUS secret are sensitive, but like every
  Terraform secret they are stored in the state: keep the state private. The profiles hold
  the password and pre-shared key too: send each one privately, and delete it after
  installing.
- Changes made in the web UI (a new password, key or connection) are set back on the next
  apply, and a deleted user or server is created again. Destroying `dreamrouter_radius_server`
  turns the RADIUS server off.
- Import: `terraform import dreamrouter_l2tp_server.home "Home VPN"` (name or ID),
  `terraform import 'dreamrouter_vpn_user.user["anne"]' anne`,
  `terraform import dreamrouter_radius_server.this radius`.

### Setting up devices

Every device needs these settings:

| Setting | Value |
|---|---|
| Type | L2TP over IPsec (Windows: "L2TP/IPsec with pre-shared key") |
| Server | `home.duckdns.org` |
| Account / user name | the VPN user, e.g. `anne` |
| Password | `terraform output -json vpn_passwords` |
| Shared secret / pre-shared key | `terraform output -raw vpn_pre_shared_key` |
| Send all traffic | on, to reach your home network and use your home connection |

- **Mac, with the profile:** open `anne.mobileconfig`, then **System Settings → General →
  Device Management**, choose the profile and click **Install**. It is unsigned, so macOS
  warns first.
- **iPhone / iPad, with the profile:** AirDrop the file to the device (or open it from
  Files), then **Settings → Profile Downloaded → Install**.
- **Mac by hand:** System Settings → **VPN** → **Add VPN Configuration** → **L2TP over
  IPSec**: Display name, Server address, Account name, User authentication **Password**,
  Machine authentication **Shared secret**, and under Options **Send all traffic over VPN
  connection**.
- **iPhone / iPad by hand:** Settings → General → **VPN & Device Management** → VPN → **Add
  VPN Configuration** → Type **L2TP**: Description, Server, Account, Password, Secret, and
  **Send All Traffic** on.
- **Windows 10 and 11:** Settings → Network & internet → **VPN** → **Add VPN**: VPN provider
  **Windows (built-in)**, Server name, VPN type **L2TP/IPsec with pre-shared key**, the
  pre-shared key, Type of sign-in info **User name and password**, and the user name and
  password.

### Connecting and testing

**Test from outside your home**, e.g. with a laptop on a phone's hotspot: from inside, the
router can't tell whether the VPN would work from the internet.

- **macOS:** connect from **System Settings → VPN** or the VPN menu-bar icon. Started from
  the command line (`scutil --nc start`), macOS can't read the shared secret from its
  keychain and fails with "incorrect user shared secret found".
- **iPhone / iPad:** Settings → VPN, or Control Center. **Windows:** the network icon in
  the taskbar → VPN → Connect.

Once connected, `curl -4 https://ifconfig.me` shows your home address, and the router
answers on its LAN address (e.g. `ping 192.168.1.1`; it doesn't answer on 192.168.3.1).

### Troubleshooting

- **No device can connect, and the provider warned "Internet connection has no address":**
  the server is on a connection that is down; set `interface` to the one that is up. (The
  router logs "AddressSelector is not ready".)
- **"Host not found":** check `dig +short home.duckdns.org` prints your router's address,
  and that the device has the name right.
- **It works at home but not outside, or the other way round:** only a test from outside
  counts; check the router has a public address.
- **macOS "incorrect user shared secret found"** when started with `scutil --nc start`:
  start it from System Settings or the menu bar. If it fails there too, the device's shared
  secret doesn't match `pre_shared_key`.
- **"Authentication failed":** the user name or password is wrong. After the pre-shared key
  changes, every device needs the new one: write new profiles, or edit each device.
- **Someone should lose access:** remove their user. If they knew the pre-shared key, change
  it too (e.g. `terraform apply -replace=random_password.vpn_key`) and give everyone the new
  one.

## Resource: `dreamrouter_network_ipv6` (and IPv6 on `dreamrouter_wan`)

IPv6 takes two steps: the internet connection gets IPv6 and a **delegated prefix** from
the provider (often a /56: 256 /64 networks), then each network takes a /64 of it and
advertises it to devices, which make their own addresses.

The router doesn't report the delegated prefix, only the size it asks for
(`ipv6_pd_size`), so neither Terraform nor `dreamrouter_status` can tell you the size the
provider actually gave; the networks' `subnets` show where it starts.

```hcl
resource "dreamrouter_wan" "internet" {
  name = "Internet 2"
  type = "pppoe"
  # ... username, password, vlan
  ipv6 = "dhcpv6"         # the usual, also over PPPoE; prefix delegation is on by default
  # ipv6_pd_size = 56     # ask for a size; left out, whatever the provider gives
}

resource "dreamrouter_network_ipv6" "default" {
  network = "Default"
  from    = dreamrouter_wan.internet.name
  # prefix_id = "0"       # which /64, in hex; left out, the router picks
}

output "lan_ipv6" {
  value = dreamrouter_network_ipv6.default.subnets # e.g. ["2001:db8:2200::1/64"]
}
```

- `ipv6` on `dreamrouter_wan`: `"dhcpv6"`, `"slaac"`, `"static"` (with `ipv6_address` and
  `ipv6_gateway`) or `"off"`. Left out, IPv6 isn't managed. Changing it makes the
  connection reconnect, watched and rolled back like its other settings.
  `ipv6_prefix_delegation = false` gives IPv6 to the router only; `ipv6_dns_servers` sets
  the router's own IPv6 DNS servers.
- `dreamrouter_network_ipv6`: `from` (`"wan"`, `"wan2"` or the connection's name),
  `prefix_id` (hex: 0 to ff for a /56), `addresses` (`"slaac"`, the default, or
  `"dhcpv6"`), `ra_priority`, or `static_subnet` for a fixed /64. `subnets` is the /64 the
  network has now. Destroying it turns the network's IPv6 off. Import with
  `terraform import dreamrouter_network_ipv6.default Default`.
- The provider checks before sending: the connection must get IPv6 by DHCPv6 and delegate
  its prefix, a prefix ID must fit a fixed prefix size, and two networks can't share one.
  Reference the connection (`from = dreamrouter_wan.internet.name`) so it is set up first,
  and on destroy turned off last.
- New connections from the internet to your devices over IPv6 stay blocked by the router's
  firewall. The prefix may change when the connection reconnects; `subnets` follows it.
- `dreamrouter_status` lists each connection's IPv6 addresses in `wans[*].ipv6`.

## Resource: `dreamrouter_static_route`

A static route: traffic for `network` goes to `next_hop`, for example a second router on
your LAN with its own network behind it.

```hcl
resource "dreamrouter_static_route" "cudy" {
  name     = "cudy"
  network  = "192.168.2.0/24"   # network form; not one of the router's own networks
  next_hop = "192.168.1.4"      # a device on one of your networks
  # distance = 1                # 1-255, lower wins
  # enabled  = true
}

data "dreamrouter_static_routes" "all" {}   # every route, including ones made in the web UI
```

- The provider checks what the router doesn't: the next hop must be a device on one of your
  networks (the router accepts unreachable next hops, and itself, which would loop), and
  names are unique. The router refuses routes to its own networks, the same network twice
  and default routes.
- Changes made in the web UI are set back, and a route deleted there is created again.
  Import by network, name or ID: `terraform import dreamrouter_static_route.cudy 192.168.2.0/24`.
- The other router must let the traffic in (consumer routers often do NAT and block
  incoming connections on their internet port).

## Resource: `dreamrouter_client_block`

Blocks a device by MAC address: it is disconnected and can't connect again, on Wi-Fi or
wired ports. Destroying the resource unblocks it.

```hcl
resource "dreamrouter_client_block" "old_tablet" {
  mac = "aa:bb:cc:dd:ee:40"
}
```

- The MAC address may be one the router **doesn't know yet** (a device that has never
  connected), to block it before it joins. The plan applies with an "Unknown device"
  warning. The router creates a record for the device; destroying the resource removes it
  again, as long as the device never connected and has no name, note or reservation.
- The provider **refuses to block the machine Terraform runs on**, recognised by its MAC
  or IP address, so an apply can't cut itself off.
- If the device is unblocked in the web UI (or forgotten), the next plan blocks it again.
- Import a blocked device by its MAC address:
  `terraform import dreamrouter_client_block.old_tablet aa:bb:cc:dd:ee:40`.

## Resource: `dreamrouter_port_forward`

A port forwarding rule: connections from the internet to `port` on the router go to
`forward_ip`. **An enabled rule opens that port to the internet**, or only to `source`.

```hcl
resource "dreamrouter_port_forward" "web" {
  name         = "web"
  port         = "8443"         # a port, an ascending range ("40010-40020") or a list ("80,443")
  forward_ip   = "192.168.1.20"
  forward_port = "443"          # optional; defaults to the same as port
  protocol     = "tcp"          # "tcp", "udp" or "tcp_udp" (the default)
  source       = "any"          # the default; or an address or network, e.g. "203.0.113.0/24"
  enabled      = true           # the default; false keeps the rule but opens nothing
}
```

The router accepts several rules that don't work or conflict, so the provider checks
them before applying:

- `forward_ip` must be a device on one of the router's networks, not the router itself.
- Ranges must be ascending. **Only a single port can be forwarded to a different port**:
  the router forwards a range or list only to the same ports, so leave `forward_port` out
  for those.
- Names are unique, and no two **enabled** rules may forward the same port and protocol.
  A disabled duplicate is allowed; enabling it while the other is enabled fails.
- `wan = "wan2"` or `"both"` needs a router with a second internet connection.

Changes made in the web UI are put back on the next apply, a rule deleted there is created
again, and rules made in the web UI can be imported by name:
`terraform import dreamrouter_port_forward.web web`.

## Resource: `dreamrouter_certificate`

Out of the box the router's web interface and API use a self-signed certificate for
`unifi.local`, so browsers warn about it and the provider needs `insecure = true`. If your
devices trust a certificate authority (CA) of your own, give the router a certificate from it
(UniFi OS: **Settings → Control Plane → Console → Certificates**):

```hcl
resource "dreamrouter_dns_record" "gw" {
  type  = "A"
  name  = "gw.home.internal"
  value = "192.168.1.1"
}

resource "dreamrouter_certificate" "gw" {
  name            = "gw.home.internal ${substr(sha256(file("gw.home.internal.crt")), 0, 8)}"
  certificate_pem = file("gw.home.internal.crt")
  private_key_pem = file("gw.home.internal.key")

  lifecycle {
    create_before_destroy = true
  }
}
```

**The certificate.** Browsers, and especially Apple devices, accept it only with:

- the router's name, and its IP address if you also open it by address, as **Subject
  Alternative Names**;
- **extended key usage: server authentication**;
- a validity of **825 days or less**. iPhones, iPads and Macs refuse longer ones, even from a
  CA they trust;
- an RSA or EC key **without a passphrase**.

The [drctl README](https://github.com/liketed/drctl#the-routers-https-certificate) shows
how to issue one with OpenSSL. The provider checks the files at plan time: what the router
would refuse (a key that isn't the certificate's, an encrypted key, an expired
certificate, no host name) is an error; what browsers would refuse, or a certificate that
doesn't cover the provider's `host`, is a warning.

**The account.** Only the **Owner** and **Super Administrators** may manage certificates.
If the provider logs in with a local account limited to the Network application (a custom
role), the router answers HTTP 403. Give that account Full admin privileges (the Super
Administrator role) in **Settings → Admins & Users**.

**What happens:**

- `active` (default `true`) makes the router serve the certificate: its web server reloads,
  nothing restarts, and VPNs and the network aren't affected. `active = false`, or
  destroying the active certificate, goes back to the router's own certificate.
- If another certificate is activated in the web interface, the next apply sets this one
  back. Only one certificate can be active: don't make two resources active.
- **Renewing.** Changing `certificate_pem` or `private_key_pem` replaces the certificate.
  The router refuses a second certificate with the same name, so name it after the
  certificate as above. With `create_before_destroy` the new one is uploaded and activated
  before the old one is deleted, so the router never falls back to its own certificate.
- The private key is sent only to the router, but it is kept in the Terraform state: protect
  the state. The router's list of certificates never includes the key, so certificates
  can't be imported.
- `valid_to` shows when it expires; the router doesn't renew uploaded certificates.

**Verifying the router.** Once the certificate is active, the provider can check the
router's certificate instead of skipping the check. Give it your CA's certificate (public,
not its key); this works on any machine, whether or not it trusts the CA, and only that CA
is accepted:

```hcl
provider "dreamrouter" {
  host         = "gw.home.internal" # a name or address the router's certificate covers
  ca_cert_file = pathexpand("~/ca/ca.crt") # or DREAMROUTER_CA_CERT
}
```

If the router presents a certificate that CA didn't sign, or `host` isn't one the
certificate covers, the provider stops and says which. Alternatively, on a machine that
already trusts the CA (on macOS, in the System keychain; on Linux, in the system's CA
bundle), `insecure = false` verifies against the system's trusted CAs.

## Resource: `dreamrouter_ssh`

The router's two SSH settings: SSH to **the router itself** (UniFi OS: Control Plane →
Console → SSH) and SSH to **adopted devices** such as access points (Network: Device SSH
Authentication).

```hcl
resource "dreamrouter_ssh" "this" {
  router  = false   # leave out to leave this setting alone
  devices = true
}
```

- There is one per router. Destroying it leaves SSH as it is.
- Passwords aren't managed: turning router SSH on keeps the root password set before.
- If a setting is changed in the web UI, the next apply sets it back.
- Device SSH is only written when it changes: every write makes the router issue its
  devices a new internal API token.
- Import the current settings with `terraform import dreamrouter_ssh.this ssh`.

## Data source: `dreamrouter_dns_records`

Lists the names the router answers for: static DNS records and devices' DNS names,
including ones Terraform doesn't manage. It is read-only: listing a record doesn't make
the project manage it.

```hcl
data "dreamrouter_dns_records" "all" {}

data "dreamrouter_dns_records" "mail" {
  type        = "MX"             # optional filter
  name        = "home.internal"  # optional filter, exact match
  static_only = true             # optional: leave out devices' DNS names
}

output "all_records" {
  value = [for r in data.dreamrouter_dns_records.all.records : "${r.type} ${r.name} -> ${r.value}"]
}
```

Each entry in `records` has `id`, `type`, `name`, `value`, `ttl`, `priority`, `weight`,
`port`, `enabled`, `source` and `mac`, sorted by name, type and value. `source` is
`"static"` for a static record, or `"host"` for a device's DNS name (type `A`, with the
device's `mac`).

## Data source: `dreamrouter_networks`

Lists the router's networks, e.g. to find the `network_id` for a reservation on a
network other than the default.

```hcl
data "dreamrouter_networks" "iot" {
  name = "IoT"   # optional; fails if there is no such network
}

resource "dreamrouter_dhcp_reservation" "sensor" {
  mac        = "aa:bb:cc:dd:ee:20"
  ip         = "10.0.20.5"
  network_id = data.dreamrouter_networks.iot.networks[0].id
}
```

Each entry in `networks` has `id`, `name`, `purpose`, `subnet` (e.g. `192.168.1.1/24`),
`vlan`, `dhcp_enabled`, `dhcp_start`, `dhcp_stop` and `domain_name`.

## Data source: `dreamrouter_leases`

Lists the router's current DHCP leases: which device has which address.

```hcl
data "dreamrouter_leases" "all" {}

data "dreamrouter_leases" "online" {
  network = "Default"   # optional filter
  status  = "online"    # optional: "online" or "offline"
}

# Look a device up by host name and reserve its current address.
locals {
  tv = one([for l in data.dreamrouter_leases.all.leases : l if l.hostname == "tv"])
}

resource "dreamrouter_dhcp_reservation" "tv" {
  mac = local.tv.mac
  ip  = local.tv.ip
}
```

Each entry in `leases` has `ip`, `mac`, `name`, `hostname`, `vendor`, `status`
(`online`/`offline`), `connection` (`wired`/`wireless`), `expires` (RFC 3339, UTC; empty if
unknown), `reserved`, `dns_name` and `network_id`, sorted by IP. `name` is the name set in
the web UI, else the router's name for the device, else its host name.

Leases describe the network **right now**: expiry times change constantly and devices come
and go. Use the data source for lookups, as above, rather than passing changing values
such as `expires` into resources, which would show changes on every plan. Once a device is
reserved, the reservation keeps its address even if the lease data later changes.

### Filtering the leases with `locals`

The data source returns every lease (optionally filtered by network and status); pick out
what you need with `for` expressions in `locals`:

```hcl
data "dreamrouter_leases" "all" {}

locals {
  leases = data.dreamrouter_leases.all.leases

  # One device. one() returns null if nothing matches and fails if several do.
  printer = one([for l in local.leases : l if l.mac == "aa:bb:cc:dd:ee:02"])
  by_ip   = one([for l in local.leases : l if l.ip == "192.168.1.37"])
  nas     = one([for l in local.leases : l if l.dns_name == "nas.home.internal"])
  tv      = one([for l in local.leases : l if l.hostname == "tv"])

  # Groups of devices.
  unreserved = [for l in local.leases : l if !l.reserved]
  online     = [for l in local.leases : l if l.status == "online"]
  wireless   = [for l in local.leases : l if l.connection == "wireless"]
  apple      = [for l in local.leases : l if startswith(l.vendor, "Apple")]
  cameras    = [for l in local.leases : l if can(regex("(?i)cam", l.name))]

  # Lookup maps. Host names aren't unique, so group them with "..." (each value is a list).
  mac_by_ip       = { for l in local.leases : l.ip => l.mac }
  ips_by_hostname = { for l in local.leases : l.hostname => l.ip... if l.hostname != "" }
}

output "unreserved_devices" {
  value = [for l in local.unreserved : "${l.ip}  ${l.mac}  ${l.name}"]
}
```

**Host names aren't unique.** Many devices send a generic one (`wlan0`, `android-…`) or
none at all, so on a real network several leases can share a host name. Then `one()` fails
with "Invalid function argument", and a plain `{ for l in … : l.hostname => l.ip }` map
fails with "Duplicate object key". Look single devices up by **MAC address** (or by
`dns_name`, which this provider and drctl keep unique), and use the `...` grouping form for
host-name maps.

**Reserving several devices at once** works with `for_each`, keyed by MAC address:

```hcl
locals {
  cameras_by_mac = { for l in local.leases : l.mac => l if can(regex("(?i)cam", l.name)) }
}

resource "dreamrouter_dhcp_reservation" "cameras" {
  for_each = local.cameras_by_mac

  mac  = each.key
  ip   = each.value.ip
  name = each.value.name
}
```

Be careful with this pattern: the set of reservations then follows the **current**
leases. If a camera is offline long enough for its lease to disappear, or is renamed so
the filter no longer matches, it drops out of the map and the next apply **removes its
reservation**. For devices you want to keep, use the data source once to discover their
MAC and IP addresses, then write those values into the configuration, e.g. as a map in
`locals`, so the reservations no longer depend on what is online.

## Data source: `dreamrouter_clients`

Lists the devices on the network: those connected now, those seen in the last `days`
(default 7), and blocked devices however long ago they were seen.

```hcl
data "dreamrouter_clients" "all" {}

data "dreamrouter_clients" "wifi" {
  status          = "online"   # or "offline"
  connection_type = "wifi"     # or "wired"
  network         = "Default"
}

data "dreamrouter_clients" "blocked" {
  blocked = true
}
```

Each entry in `clients` has `mac`, `name`, `hostname`, `ip` (current, else last, else
reserved), `status`, `connection` (`wired` or `wifi`), `network_id`, `ssid`, `band`,
`signal` (dBm), `uplink` (access point, switch or router), `port`, `link_mbps`, `uptime`
(seconds), `download_bytes`, `upload_bytes`, `vendor`, `last_seen`, `blocked`,
`reserved`, `dns_name` and `note`. Entries are sorted by IP address.

As with leases, values such as uptime, traffic and signal change all the time: use the
data source for lookups and filtering, not as input to resources that should stay put.
Look devices up by MAC address; names and host names aren't unique.

## Data source: `dreamrouter_port_forwards`

Lists all port forwarding rules, including those made in the web UI, sorted by name.
Each has `id`, `name`, `port`, `forward_ip`, `forward_port`, `protocol`, `source`, `wan`,
`enabled` and `log`.

```hcl
data "dreamrouter_port_forwards" "all" {}

output "open_ports" {
  value = [for f in data.dreamrouter_port_forwards.all.port_forwards : "${f.protocol} ${f.port} -> ${f.forward_ip}" if f.enabled]
}
```

## Data source: `dreamrouter_status`

An overview of the router: versions, internet connection, load, client counts, firmware
and the last speed test.

```hcl
data "dreamrouter_status" "router" {}

output "wan_ip" {
  value = data.dreamrouter_status.router.wan_ip
}
```

Attributes: `name`, `model`, `os_version`, `network_version`, `timezone`, `uptime`,
`internet_status`, `wan_network_group`, `wan_up`, `wan_ip`, `isp`, `asn`, `wan_interface`, `wan_link_mbps`,
`pppoe`, `latency_ms`, `cpu_percent`, `memory_percent`, `cpu_temperature`, `clients`,
`wired_clients`, `wifi_clients`, `access_points`, `switches`, `update_available`,
`speedtest_run`, `speedtest_download_mbps`, `speedtest_upload_mbps`, and `devices` (each
with `name`, `model`, `type`, `mac`, `ip`, `version`, `online`, `upgradable` and
`upgrade_to`), and `wans` (every internet connection: `network_group`, `interface`, `up`,
`ip`). The `wan_*` attributes describe the connection in use, named by `wan_network_group`
(`"WAN"` for Internet 1, `"WAN2"` for Internet 2): after a failover, or with Internet 2
primary, that's Internet 2. The access point and switch counts include the router's own
built-in Wi-Fi and switch ports.

Most of these change all the time. The stable ones, such as `wan_ip` and the versions,
are the useful inputs elsewhere, for example the WAN IP address in a DNS record at another
DNS provider.

## Login limit

The router allows **5 successful logins per minute** by default. The limit is enforced by
UniFi OS's identity service, ulp-go, and set by `success.login.limit.count` in
`/usr/lib/ulp-go/config.props` on the router (a firmware update resets it to 5).

The provider logs in only when it first needs to, then reuses the session for every
resource. Measured with 50 records:

| Command | Logins |
|---|---|
| `terraform plan` with only new records | 0 |
| `terraform plan` or `apply` with no changes | 1 |
| `terraform apply` creating 50 records | 1 |
| `terraform destroy` of 50 records | 2 |

So normal use costs 1–2 logins per command regardless of the number of records, and a
plan followed by an apply fits comfortably within the default limit.

**When the limit is reached**, the router answers the login with HTTP 429. The provider
then waits and retries (after 5 s, 10 s, then every 20 s) for up to `login_retry_timeout`
(default `2m`). The router's window is one minute, so a burst of commands slows down
instead of failing. Each wait is logged as a warning (Terraform adds a timestamp and some
internal fields):

```
2026-09-27T20:23:57.796+0100 [WARN]  provider.terraform-provider-dreamrouter: router login limit reached, retrying in 5s: ...
```

Terraform only shows provider logs when asked, e.g. `TF_LOG_PROVIDER=WARN terraform apply`.
So that a wait doesn't go unnoticed, the provider also adds one warning to the normal
`plan`/`apply` output when it had to wait:

```
Warning: Router login limit reached

The router refused to log in because its login limit was reached, so the provider
waited 15s before retrying. The limit is set by success.login.limit.count in
/usr/lib/ulp-go/config.props on the router (default 5 logins per minute).
```

If the limit is still reached when `login_retry_timeout` runs out, or immediately with
`login_retry_timeout = "0"`, the command fails with the router's HTTP 429 error and a
pointer to the setting above. A wrong password is never retried.

If you routinely run many commands in quick succession (scripts, CI, the acceptance
tests), consider raising the limit on the router. The
[drctl README](https://github.com/liketed/drctl#login-rate-limiting) describes how.

## How it talks to the router

- **One login per Terraform command,** retried if the login limit is reached; see
  [Login limit](#login-limit). The provider logs in again automatically if the session
  expires.
- **One list call per command, shared.** The API has no way to fetch a single record or
  device, so reading means listing them all. The provider lists once, shares the result
  between all resources, and refreshes it after each change it makes. Listing 1000
  records takes about 0.2 s.
- **Changes are sent one at a time.** Each change makes the Network application rebuild
  and push the DNS configuration to the router; sending them one after another avoids
  overlapping provisioning runs. Each takes about 60 ms, so 50 records apply in a few
  seconds.
- **Propagation.** An apply finishes when the Network application has stored the change.
  The router's DNS server picks it up about 10–20 seconds later.
- The router uses a self-signed certificate, so TLS verification is off by default
  (`insecure = true`). Only point the provider at a router on a network you trust, or set
  `insecure = false` if you've installed a trusted certificate.
- It uses the Network application's internal (undocumented) API, the same one the web UI
  uses; a future UniFi Network update could change it.

## Development

```bash
go test ./...                     # unit tests, against an in-memory fake router
go vet ./... && gofmt -l .
```

The unit tests need the `terraform` binary on `PATH` (they run real Terraform commands
against the provider) but no network access. They use the in-memory fake router from
[dreamrouter-go](https://github.com/liketed/dreamrouter-go)'s `fakerouter` package, which
mimics the router's API, including its error codes, session handling and login limit.

Acceptance tests run against a real router and only when `TF_ACC=1` is set. They create
temporary records under `acc.tftest.internal` and a reservation and a host for made-up
MAC addresses (`02:00:00:dd:cc:1x`, removed entirely afterwards), check that the router's
DNS server answers for them, and destroy them at the end:

```bash
DREAMROUTER_PASSWORD=... TF_ACC=1 go test ./internal/provider -run TestAcc -v
```

One acceptance run executes many Terraform commands (plan, apply, refresh and import for
each step) in about 30 seconds, so it logs in more than 5 times. On a router with a
raised limit (for example 60) it takes about 30 seconds. With the default limit of 5,
expect the login retries to kick in and the run to take a few minutes longer. (The retry
behaviour itself is covered by tests against the fake router; the acceptance tests have
not yet been run on a real router at the default limit.)

Layout:

| Path | Contents |
|---|---|
| `main.go` | Provider entry point (source address `liketed/dreamrouter`). |
| `internal/provider` | Provider, resources, data sources and tests. The API client, validation and fake router come from [dreamrouter-go](https://github.com/liketed/dreamrouter-go). |
| `examples/basic` | Example configuration using every record type. |
| `examples/provider`, `examples/resources`, `examples/data-sources` | Examples used in the generated docs. |
| `templates/` | Doc templates for the provider and resource pages. |
| `docs/` | Generated registry documentation (don't edit by hand; see below). |
| `terraform-registry-manifest.json` | Declares plugin protocol 6.0 for the registries. |
| `.goreleaser.yml` | Release build: zips per OS/arch, `SHA256SUMS` and its GPG signature. |
| `.github/workflows/` | `test.yml` (build, vet, format, unit tests, docs check) and `release.yml` (publish on `v*` tags). |

### Documentation

`docs/` is generated by [tfplugindocs](https://github.com/hashicorp/terraform-plugin-docs)
(pinned as a Go tool dependency in `go.mod`) from the schema descriptions in the code,
`examples/` and `templates/`. After changing any of those, regenerate and commit the result:

```bash
go generate ./...
go tool tfplugindocs validate --provider-name dreamrouter
```

The Test workflow fails if `docs/` is out of date.

## Releasing

Releases are built and signed by GitHub Actions when a version tag is pushed. The
Terraform Registry picks them up from GitHub automatically (it is set up for this
repository); the OpenTofu Registry will too once the provider is submitted there.

One-time setup (already done for the Terraform Registry; kept here for reference):

1. Create an **RSA** GPG key for signing (the Terraform Registry doesn't accept ECC keys):
   `gpg --full-generate-key`, choosing RSA and RSA, 4096 bits.
2. In the GitHub repository, under Settings → Secrets and variables → Actions, add:
   - `GPG_PRIVATE_KEY`: the output of `gpg --armor --export-secret-keys <key-id>`
   - `PASSPHRASE`: the key's passphrase
3. Terraform Registry: sign in to registry.terraform.io with GitHub, add the public key
   (`gpg --armor --export <key-id>`) under User Settings → Signing Keys, then
   Publish → Provider and choose this repository.
4. OpenTofu Registry: open a "Submit new provider" issue in the
   [opentofu/registry](https://github.com/opentofu/registry) repository, and optionally a
   "Submit new provider signing key" issue with the public key.

To release, tag a semantic version with a `v` prefix and push it:

```bash
git tag v0.1.0
git push origin v0.1.0
```

The Release workflow builds zips for macOS, Linux, Windows and FreeBSD, signs the
`SHA256SUMS` file, and publishes a GitHub release. To try the release build locally
without signing or publishing:

```bash
goreleaser release --snapshot --clean --skip=sign,publish   # output in dist/
```

## License

Licensed under the [Apache License, Version 2.0](LICENSE) (SPDX: `Apache-2.0`).

You may use, modify and distribute this provider, including in commercial settings,
provided you keep the license and any copyright notices, and state significant changes
you make to the files. It is provided "as is", without warranties or conditions of any
kind; see the [LICENSE](LICENSE) file for the full terms.
