package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/liketed/dreamrouter-go/check"
	"github.com/liketed/dreamrouter-go/unifi"
)

var (
	_ resource.ResourceWithConfigure      = &networkIPv6Resource{}
	_ resource.ResourceWithImportState    = &networkIPv6Resource{}
	_ resource.ResourceWithValidateConfig = &networkIPv6Resource{}
)

// networkIPv6Resource manages the IPv6 of an existing LAN network: a /64 of
// an internet connection's delegated prefix, or a fixed /64. Destroying it
// turns the network's IPv6 off; it never creates or deletes networks.
type networkIPv6Resource struct{ data *providerData }

type networkIPv6Model struct {
	ID           types.String `tfsdk:"id"`
	Network      types.String `tfsdk:"network"`
	From         types.String `tfsdk:"from"`
	PrefixID     types.String `tfsdk:"prefix_id"`
	StaticSubnet types.String `tfsdk:"static_subnet"`
	Addresses    types.String `tfsdk:"addresses"`
	RAPriority   types.String `tfsdk:"ra_priority"`
	Subnets      types.List   `tfsdk:"subnets"`
}

func newNetworkIPv6Resource() resource.Resource { return &networkIPv6Resource{} }

func (r *networkIPv6Resource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_network_ipv6"
}

func (r *networkIPv6Resource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "IPv6 for an existing LAN network: a /64 of an internet connection's delegated prefix (set the " +
			"connection to ipv6 = \"dhcpv6\" with dreamrouter_wan first), or a fixed /64. The router advertises it, and " +
			"devices make their own addresses (SLAAC) or get them by DHCPv6. Destroying it turns the network's IPv6 off. " +
			"New connections from the internet to the network stay blocked by the router's firewall.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The network's ID.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"network": schema.StringAttribute{
				Required:      true,
				Description:   `Name of the network, e.g. "Default". Changing it manages another network.`,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
			},
			"from": schema.StringAttribute{
				Optional: true,
				Description: `The internet connection whose delegated prefix to use: "wan", "wan2" or its name ` +
					`("Internet 2"). Required unless static_subnet is set.`,
			},
			"prefix_id": schema.StringAttribute{
				Optional: true,
				Description: `Which /64 of the delegated prefix, in hex: 0 to ff for a /56 (so 256 networks), 0 to f for ` +
					`a /60. Left out: the router picks one. Fix it if addresses should stay the same when networks change.`,
			},
			"static_subnet": schema.StringAttribute{
				Optional:    true,
				Description: `A fixed /64 instead of a delegated one: the router's address on it, e.g. "2001:db8:0:1::1/64".`,
			},
			"addresses": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("slaac"),
				Description: `How devices get addresses: "slaac" (they make their own; the default) or "dhcpv6".`,
				Validators:  []validator.String{stringvalidator.OneOf("slaac", "dhcpv6")},
			},
			"ra_priority": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("high"),
				Description: `Router advertisement priority: "high" (the default), "medium" or "low".`,
				Validators:  []validator.String{stringvalidator.OneOf("high", "medium", "low")},
			},
			"subnets": schema.ListAttribute{
				Computed: true, ElementType: types.StringType,
				Description: "The network's IPv6 subnets now, as the router's address with the prefix length, e.g. " +
					"\"2001:db8:1200::1/64\". Empty until the connection has its prefix. A provider may change the prefix.",
			},
		},
	}
}

func (r *networkIPv6Resource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	data, ok := req.ProviderData.(*providerData)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("got %T", req.ProviderData))
		return
	}
	r.data = data
}

func (r *networkIPv6Resource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg networkIPv6Model
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	switch {
	case !cfg.StaticSubnet.IsNull() && (!cfg.From.IsNull() || !cfg.PrefixID.IsNull()):
		resp.Diagnostics.AddError("Static and delegated IPv6", "static_subnet doesn't go with from or prefix_id.")
	case cfg.StaticSubnet.IsNull() && cfg.From.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("from"), "Missing from", "Say which connection's prefix to use with from, or set static_subnet.")
	}
	if p := knownString(cfg.PrefixID); p != nil && unifi.PrefixID(strings.ToLower(*p)).Int() < 0 {
		resp.Diagnostics.AddAttributeError(path.Root("prefix_id"), "Invalid prefix_id", fmt.Sprintf("%q must be hex, e.g. \"0\", \"1\" or \"1a\".", *p))
	}
}

func (r *networkIPv6Resource) lookup(ctx context.Context, nameOrID string) (unifi.Network, []unifi.Network, []unifi.WAN, error) {
	networks, err := r.data.client.ListNetworks(ctx)
	if err != nil {
		return unifi.Network{}, nil, nil, err
	}
	wans, err := r.data.client.ListWANs(ctx)
	if err != nil {
		return unifi.Network{}, nil, nil, err
	}
	var lans []unifi.Network
	for _, n := range networks {
		if !n.IsLAN() {
			continue
		}
		lans = append(lans, n)
		if strings.EqualFold(n.Name, nameOrID) || n.ID == nameOrID {
			return n, networks, wans, nil
		}
	}
	return unifi.Network{}, nil, nil, fmt.Errorf("the router has no network named %q (networks: %s)", nameOrID, check.NetworkNames(lans))
}

// wanIface resolves "wan", "wan2" or a connection's name to "wan", "wan2".
func wanIface(wans []unifi.WAN, from string) (string, error) {
	var names []string
	for _, w := range wans {
		iface := unifi.WANInterfaceName(w.NetworkGroup)
		if strings.EqualFold(from, iface) || strings.EqualFold(from, w.Name) || strings.EqualFold(from, w.NetworkGroup) {
			return iface, nil
		}
		names = append(names, fmt.Sprintf("%s (%s)", iface, w.Name))
	}
	return "", fmt.Errorf("no internet connection %q (connections: %s)", from, strings.Join(names, ", "))
}

func (m networkIPv6Model) settings(wans []unifi.WAN) (unifi.NetworkIPv6, error) {
	v := unifi.NetworkIPv6{IPv6Assignment: m.Addresses.ValueString(), IPv6RAPriority: m.RAPriority.ValueString(), IPv6RA: true}
	if !m.StaticSubnet.IsNull() {
		v.IPv6Type, v.IPv6Subnet = unifi.LANIPv6Static, m.StaticSubnet.ValueString()
		return v, nil
	}
	iface, err := wanIface(wans, m.From.ValueString())
	if err != nil {
		return v, err
	}
	v.IPv6Type, v.PDInterface = unifi.LANIPv6PD, iface
	if m.PrefixID.IsNull() {
		v.PDPrefixIDAuto = true
	} else {
		v.PDPrefixID = unifi.PrefixID(strings.ToLower(m.PrefixID.ValueString()))
	}
	return v, nil
}

// state describes network n's IPv6; prev keeps the configuration's way of
// writing things (a connection's name or interface, a prefix ID's case).
func (r *networkIPv6Resource) state(ctx context.Context, n unifi.Network, wans []unifi.WAN, prev networkIPv6Model) (networkIPv6Model, error) {
	v := n.NetworkIPv6
	m := networkIPv6Model{ID: types.StringValue(n.ID), Network: prev.Network, From: types.StringNull(), PrefixID: types.StringNull(),
		StaticSubnet: types.StringNull(), Addresses: types.StringValue(orDefault(v.IPv6Assignment, "slaac")),
		RAPriority: types.StringValue(orDefault(v.IPv6RAPriority, "high")), Subnets: listOf(nil)}
	if m.Network.IsNull() || m.Network.IsUnknown() {
		m.Network = types.StringValue(n.Name)
	}
	switch v.IPv6Type {
	case unifi.LANIPv6Static:
		m.StaticSubnet = types.StringValue(v.IPv6Subnet)
	case unifi.LANIPv6PD:
		m.From = types.StringValue(v.PDInterface)
		if p := prev.From.ValueString(); p != "" {
			if iface, err := wanIface(wans, p); err == nil && iface == v.PDInterface {
				m.From = prev.From
			}
		}
		if !v.PDPrefixIDAuto {
			m.PrefixID = types.StringValue(string(v.PDPrefixID))
			if p := prev.PrefixID.ValueString(); p != "" && unifi.PrefixID(strings.ToLower(p)).Int() == v.PDPrefixID.Int() {
				m.PrefixID = prev.PrefixID
			}
		}
	}
	_, live, err := r.data.client.IPv6Status(ctx)
	if err != nil {
		return m, err
	}
	for _, l := range live {
		if l.NetworkID == n.ID {
			m.Subnets = listOf(l.Subnets)
		}
	}
	return m, nil
}

func (r *networkIPv6Resource) apply(ctx context.Context, plan networkIPv6Model) (networkIPv6Model, error) {
	n, networks, wans, err := r.lookup(ctx, plan.Network.ValueString())
	if err != nil {
		return networkIPv6Model{}, err
	}
	v, err := plan.settings(wans)
	if err != nil {
		return networkIPv6Model{}, err
	}
	if err := check.NetworkIPv6(&v, n.ID, networks, wans); err != nil {
		return networkIPv6Model{}, err
	}
	if n, err = r.data.client.UpdateNetwork(ctx, n.ID, v.Fields()); err != nil {
		return networkIPv6Model{}, err
	}
	return r.state(ctx, n, wans, plan)
}

func (r *networkIPv6Resource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan networkIPv6Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.apply(ctx, plan)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error setting network IPv6", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *networkIPv6Resource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var prev networkIPv6Model
	resp.Diagnostics.Append(req.State.Get(ctx, &prev)...)
	if resp.Diagnostics.HasError() {
		return
	}
	n, _, wans, err := r.lookup(ctx, prev.ID.ValueString())
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		if strings.Contains(err.Error(), "has no network") {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Error reading network", err.Error())
		return
	}
	if !n.IPv6On() {
		resp.State.RemoveResource(ctx) // IPv6 turned off outside Terraform
		return
	}
	state, err := r.state(ctx, n, wans, prev)
	if err != nil {
		resp.Diagnostics.AddError("Error reading network IPv6", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *networkIPv6Resource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan networkIPv6Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.apply(ctx, plan)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error setting network IPv6", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *networkIPv6Resource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state networkIPv6Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	n, _, _, err := r.lookup(ctx, state.ID.ValueString())
	if err != nil {
		r.data.warnIfLoginWaited(&resp.Diagnostics)
		if !strings.Contains(err.Error(), "has no network") {
			resp.Diagnostics.AddError("Error turning network IPv6 off", err.Error())
		}
		return
	}
	_, err = r.data.client.UpdateNetwork(ctx, n.ID, unifi.NetworkIPv6{}.Fields())
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error turning network IPv6 off", err.Error())
	}
}

// ImportState accepts the network's name or ID.
func (r *networkIPv6Resource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	n, _, wans, err := r.lookup(ctx, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Network not found", err.Error())
		return
	}
	if !n.IPv6On() {
		resp.Diagnostics.AddError("No IPv6", fmt.Sprintf("Network %s has no IPv6 to import.", n.Name))
		return
	}
	state, err := r.state(ctx, n, wans, networkIPv6Model{Network: types.StringValue(n.Name)})
	if err != nil {
		resp.Diagnostics.AddError("Error reading network IPv6", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
