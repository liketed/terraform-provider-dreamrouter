package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/liketed/dreamrouter-go/appleprofile"
	"github.com/liketed/dreamrouter-go/check"
	"github.com/liketed/dreamrouter-go/unifi"
)

var (
	_ resource.ResourceWithConfigure      = &radiusServerResource{}
	_ resource.ResourceWithImportState    = &radiusServerResource{}
	_ resource.ResourceWithValidateConfig = &radiusServerResource{}
	_ resource.ResourceWithConfigure      = &l2tpServerResource{}
	_ resource.ResourceWithImportState    = &l2tpServerResource{}
	_ resource.ResourceWithValidateConfig = &l2tpServerResource{}
	_ resource.ResourceWithConfigure      = &vpnUserResource{}
	_ resource.ResourceWithImportState    = &vpnUserResource{}
	_ resource.ResourceWithValidateConfig = &vpnUserResource{}
	_ datasource.DataSource               = &vpnProfileDataSource{}
)

func providerDataFrom(pd any, diags *diag.Diagnostics) *providerData {
	if pd == nil {
		return nil
	}
	data, ok := pd.(*providerData)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("got %T", pd))
	}
	return data
}

// ---- dreamrouter_radius_server ----

type radiusServerResource struct{ data *providerData }

type radiusServerModel struct {
	ID       types.String `tfsdk:"id"`
	Enabled  types.Bool   `tfsdk:"enabled"`
	Secret   types.String `tfsdk:"secret"`
	AuthPort types.Int64  `tfsdk:"auth_port"`
	AcctPort types.Int64  `tfsdk:"acct_port"`
}

func newRADIUSServerResource() resource.Resource { return &radiusServerResource{} }

func (r *radiusServerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_radius_server"
}

func (r *radiusServerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	port := func(def int64, desc string) schema.Int64Attribute {
		return schema.Int64Attribute{Optional: true, Computed: true, Default: int64default.StaticInt64(def), Description: desc,
			Validators: []validator.Int64{int64validator.Between(1, 65535)}}
	}
	resp.Schema = schema.Schema{
		Description: "The router's own RADIUS server (Settings → Profiles → RADIUS), one per router. VPN servers need it for " +
			"their users (dreamrouter_vpn_user): give dreamrouter_l2tp_server a depends_on on it. It listens on the LAN; the " +
			"firewall keeps it unreachable from the internet. Destroying the resource turns the server off.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: `Always "radius".`,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"enabled": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				Description: "Whether the RADIUS server runs. Defaults to true."},
			"secret": schema.StringAttribute{Required: true, Sensitive: true,
				Description: "Shared secret of RADIUS clients (the router's VPN servers, or other devices): 1 to 48 printable characters without spaces, e.g. from random_password."},
			"auth_port": port(1812, "Authentication port (UDP). Defaults to 1812."),
			"acct_port": port(1813, "Accounting port (UDP). Defaults to 1813."),
		},
	}
}

func (r *radiusServerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *radiusServerResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg radiusServerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if s := knownString(cfg.Secret); s != nil {
		if err := check.RADIUSSecret(*s); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("secret"), "Invalid RADIUS secret", err.Error())
		}
	}
}

func (r *radiusServerResource) apply(ctx context.Context, plan radiusServerModel) (radiusServerModel, error) {
	rs, err := r.data.client.GetRADIUSServer(ctx)
	if err != nil {
		return radiusServerModel{}, err
	}
	rs.Enabled, rs.Secret = plan.Enabled.ValueBool(), plan.Secret.ValueString()
	rs.AuthPort, rs.AcctPort = int(plan.AuthPort.ValueInt64()), int(plan.AcctPort.ValueInt64())
	if err := r.data.client.SetRADIUSServer(ctx, rs); err != nil {
		return radiusServerModel{}, err
	}
	return radiusServerState(rs), nil
}

func radiusServerState(rs unifi.RADIUSServer) radiusServerModel {
	return radiusServerModel{ID: types.StringValue("radius"), Enabled: types.BoolValue(rs.Enabled), Secret: types.StringValue(rs.Secret),
		AuthPort: types.Int64Value(int64(rs.AuthPort)), AcctPort: types.Int64Value(int64(rs.AcctPort))}
}

func (r *radiusServerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan radiusServerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.apply(ctx, plan)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error setting the RADIUS server", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *radiusServerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	rs, err := r.data.client.GetRADIUSServer(ctx)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the RADIUS server", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, radiusServerState(rs))...)
}

func (r *radiusServerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan radiusServerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	state, err := r.apply(ctx, plan)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error setting the RADIUS server", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Delete turns the RADIUS server off.
func (r *radiusServerResource) Delete(ctx context.Context, _ resource.DeleteRequest, resp *resource.DeleteResponse) {
	rs, err := r.data.client.GetRADIUSServer(ctx)
	if err == nil && rs.Enabled {
		rs.Enabled = false
		err = r.data.client.SetRADIUSServer(ctx, rs)
	}
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error turning the RADIUS server off", err.Error())
	}
}

// ImportState takes "radius".
func (r *radiusServerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID != "radius" {
		resp.Diagnostics.AddError("Invalid import ID", `Import the RADIUS server as "radius".`)
		return
	}
	rs, err := r.data.client.GetRADIUSServer(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading the RADIUS server", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, radiusServerState(rs))...)
}

// ---- dreamrouter_l2tp_server ----

type l2tpServerResource struct{ data *providerData }

type l2tpServerModel struct {
	ID              types.String `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	Subnet          types.String `tfsdk:"subnet"`
	PreSharedKey    types.String `tfsdk:"pre_shared_key"`
	Interface       types.String `tfsdk:"interface"`
	DNSServers      types.List   `tfsdk:"dns_servers"`
	LegacyCiphers   types.Bool   `tfsdk:"legacy_ciphers"`
	RequireMSCHAPv2 types.Bool   `tfsdk:"require_mschapv2"`
	ClientStart     types.String `tfsdk:"client_range_start"`
	ClientStop      types.String `tfsdk:"client_range_stop"`
}

func newL2TPServerResource() resource.Resource { return &l2tpServerResource{} }

func (r *l2tpServerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_l2tp_server"
}

func (r *l2tpServerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
	}
	resp.Schema = schema.Schema{
		Description: "The router's L2TP over IPsec VPN server (Settings → VPN → VPN Server), for the built-in VPN clients of macOS, " +
			"iOS and Windows; one per router. Users are dreamrouter_vpn_user resources, which need dreamrouter_radius_server: " +
			"give this resource a depends_on on it. Enabled, the router accepts IPsec (UDP 500 and 4500, ESP) from the internet " +
			"on the connection, and L2TP only inside IPsec.",
		Attributes: map[string]schema.Attribute{
			"id":   computed("The server's ID on the router."),
			"name": schema.StringAttribute{Required: true, Description: "Name shown in the web UI; no other network may have it."},
			"enabled": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				Description: "Whether clients can connect. Defaults to true."},
			"subnet": schema.StringAttribute{Required: true,
				Description: `The router's address on the VPN clients' network with its prefix, e.g. "192.168.3.1/24": a private range, /16 to /30, overlapping no network.`},
			"pre_shared_key": schema.StringAttribute{Required: true, Sensitive: true,
				Description: "IPsec pre-shared key (\"shared secret\" on Macs and iPhones), shared by every user: at least 16 printable characters without spaces, e.g. from random_password."},
			"interface": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("wan"),
				Description: `Internet connection clients connect to: "wan" (Internet 1, the default) or "wan2". Use one that is up: on a connection without an address the server doesn't start (the provider warns).`},
			"dns_servers": schema.ListAttribute{Optional: true, ElementType: types.StringType,
				Description: "DNS servers for clients, at most two IPv4 addresses. Without it, clients use the router.",
				Validators:  []validator.List{listvalidator.SizeAtMost(2)}},
			"legacy_ciphers": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description: "Also allow weak ciphers, for old clients. Defaults to false."},
			"require_mschapv2": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				Description: "Accept only MS-CHAPv2 authentication. Defaults to false."},
			"client_range_start": computed("First address handed to clients."),
			"client_range_stop":  computed("Last address handed to clients."),
		},
	}
}

func (r *l2tpServerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (m l2tpServerModel) spec(ctx context.Context) (unifi.L2TPServerSpec, diag.Diagnostics) {
	var dns []string
	diags := m.DNSServers.ElementsAs(ctx, &dns, false)
	return unifi.L2TPServerSpec{Name: m.Name.ValueString(), Enabled: m.Enabled.ValueBool(), Subnet: m.Subnet.ValueString(),
		PreSharedKey: m.PreSharedKey.ValueString(), Interface: m.Interface.ValueString(), DNS: dns,
		AllowWeakCiphers: m.LegacyCiphers.ValueBool(), RequireMSCHAPv2: m.RequireMSCHAPv2.ValueBool()}, diags
}

// ValidateConfig applies the server's own rules at plan time, and requires
// values written as the router stores them.
func (r *l2tpServerResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg l2tpServerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.Name.IsUnknown() || cfg.Subnet.IsUnknown() || cfg.PreSharedKey.IsUnknown() ||
		cfg.Interface.IsUnknown() || cfg.DNSServers.IsUnknown() {
		return
	}
	spec, diags := cfg.spec(ctx)
	if diags.HasError() {
		return
	}
	orig := spec
	if err := check.L2TPServer(&spec, "", nil, nil); err != nil {
		resp.Diagnostics.AddError("Invalid L2TP server", err.Error())
		return
	}
	if spec.Name != orig.Name {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Invalid name", fmt.Sprintf("write it %q", spec.Name))
	}
	if spec.Subnet != orig.Subnet {
		resp.Diagnostics.AddAttributeError(path.Root("subnet"), "Invalid subnet", fmt.Sprintf("write it %q", spec.Subnet))
	}
	if !cfg.Interface.IsNull() && spec.Interface != orig.Interface {
		resp.Diagnostics.AddAttributeError(path.Root("interface"), "Invalid interface", fmt.Sprintf("write it %q", spec.Interface))
	}
}

func l2tpState(s unifi.VPNServer, plan l2tpServerModel) l2tpServerModel {
	dns := types.ListNull(types.StringType)
	if d := s.DNS(); len(d) > 0 {
		vals := make([]attr.Value, len(d))
		for i, v := range d {
			vals[i] = types.StringValue(v)
		}
		dns = types.ListValueMust(types.StringType, vals)
	} else if !plan.DNSServers.IsNull() && !plan.DNSServers.IsUnknown() && len(plan.DNSServers.Elements()) == 0 {
		dns = plan.DNSServers // [] in the configuration
	}
	return l2tpServerModel{ID: types.StringValue(s.ID), Name: types.StringValue(s.Name), Enabled: types.BoolValue(s.Enabled),
		Subnet: types.StringValue(s.Subnet), PreSharedKey: types.StringValue(s.PreSharedKey), Interface: types.StringValue(s.L2TPInterface),
		DNSServers: dns, LegacyCiphers: types.BoolValue(s.AllowWeakCiphers), RequireMSCHAPv2: types.BoolValue(s.RequireMSCHAPv2),
		ClientStart: types.StringValue(s.DHCPStart), ClientStop: types.StringValue(s.DHCPStop)}
}

func (r *l2tpServerResource) apply(ctx context.Context, plan l2tpServerModel, diags *diag.Diagnostics) (l2tpServerModel, error) {
	spec, d := plan.spec(ctx)
	diags.Append(d...)
	networks, err := r.data.client.ListNetworks(ctx)
	if err != nil {
		return l2tpServerModel{}, err
	}
	servers, err := r.data.client.ListVPNServers(ctx)
	if err != nil {
		return l2tpServerModel{}, err
	}
	id := plan.ID.ValueString()
	if err := check.L2TPServer(&spec, id, networks, servers); err != nil {
		return l2tpServerModel{}, err
	}
	var s unifi.VPNServer
	if id == "" {
		s, err = r.data.client.CreateL2TPServer(ctx, spec)
	} else {
		start, stop, rerr := unifi.VPNClientRange(spec.Subnet)
		if rerr != nil {
			return l2tpServerModel{}, rerr
		}
		fields := map[string]any{"name": spec.Name, "enabled": spec.Enabled, "ip_subnet": spec.Subnet, "dhcpd_start": start, "dhcpd_stop": stop,
			"l2tp_interface": spec.Interface, "x_ipsec_pre_shared_key": spec.PreSharedKey,
			"l2tp_allow_weak_ciphers": spec.AllowWeakCiphers, "require_mschapv2": spec.RequireMSCHAPv2}
		for k, v := range unifi.VPNDNSFields(spec.DNS) {
			fields[k] = v
		}
		s, err = r.data.client.UpdateVPNServer(ctx, id, fields)
	}
	if unifi.HasCode(err, unifi.CodeRADIUSServerNotEnabled) {
		return l2tpServerModel{}, fmt.Errorf("%w: add a dreamrouter_radius_server resource and give this one depends_on = [dreamrouter_radius_server.<name>]", err)
	}
	if err != nil {
		return l2tpServerModel{}, err
	}
	if spec.Enabled {
		if st, err := r.data.client.WANStatusOf(ctx, spec.Interface); err == nil && !st.Up {
			diags.AddAttributeWarning(path.Root("interface"), "Internet connection has no address",
				fmt.Sprintf("Internet connection %s has no address, so the L2TP server won't start until it has one. Use a connection that is up (see dreamrouter_wans).", spec.Interface))
		}
	}
	return l2tpState(s, plan), nil
}

func (r *l2tpServerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan l2tpServerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue("")
	state, err := r.apply(ctx, plan, &resp.Diagnostics)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error creating the L2TP server", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *l2tpServerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state l2tpServerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	servers, err := r.data.client.ListVPNServers(ctx)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error reading VPN servers", err.Error())
		return
	}
	for _, s := range servers {
		if s.ID == state.ID.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, l2tpState(s, state))...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *l2tpServerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state l2tpServerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	newState, err := r.apply(ctx, plan, &resp.Diagnostics)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error updating the L2TP server", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

func (r *l2tpServerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state l2tpServerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.data.client.DeleteVPNServer(ctx, state.ID.ValueString())
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil && !unifi.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting the L2TP server", err.Error())
	}
}

// ImportState takes the server's name or ID.
func (r *l2tpServerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	servers, err := r.data.client.ListVPNServers(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading VPN servers", err.Error())
		return
	}
	for _, s := range servers {
		if s.VPNType == unifi.VPNTypeL2TP && (s.ID == req.ID || strings.EqualFold(s.Name, req.ID)) {
			resp.Diagnostics.Append(resp.State.Set(ctx, l2tpState(s, l2tpServerModel{DNSServers: types.ListNull(types.StringType)}))...)
			return
		}
	}
	resp.Diagnostics.AddError("L2TP server not found", fmt.Sprintf("No L2TP server has the name or ID %q.", req.ID))
}

// ---- dreamrouter_vpn_user ----

type vpnUserResource struct{ data *providerData }

type vpnUserModel struct {
	ID       types.String `tfsdk:"id"`
	Name     types.String `tfsdk:"name"`
	Password types.String `tfsdk:"password"`
}

func newVPNUserResource() resource.Resource { return &vpnUserResource{} }

func (r *vpnUserResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vpn_user"
}

func (r *vpnUserResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "A user who can sign in to the L2TP VPN server: a user of the router's RADIUS server " +
			"(dreamrouter_radius_server) with the L2TP tunnel type. A password changed in the web UI is set back.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "The user's ID on the router.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name": schema.StringAttribute{Required: true, Description: "User (account) name, unique (case-insensitive), without spaces."},
			"password": schema.StringAttribute{Required: true, Sensitive: true,
				Description: "Password: at least 8 printable ASCII characters, e.g. from random_password."},
		},
	}
}

func (r *vpnUserResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *vpnUserResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg vpnUserModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if cfg.Name.IsUnknown() || cfg.Password.IsUnknown() || resp.Diagnostics.HasError() {
		return
	}
	u := unifi.NewL2TPUser(cfg.Name.ValueString(), cfg.Password.ValueString())
	if err := check.RADIUSUser(&u, nil); err != nil {
		resp.Diagnostics.AddError("Invalid VPN user", err.Error())
		return
	}
	if u.Name != cfg.Name.ValueString() {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Invalid name", fmt.Sprintf("write it %q", u.Name))
	}
}

func (r *vpnUserResource) apply(ctx context.Context, plan vpnUserModel) (vpnUserModel, error) {
	all, err := r.data.client.ListRADIUSUsers(ctx)
	if err != nil {
		return vpnUserModel{}, err
	}
	u := unifi.NewL2TPUser(plan.Name.ValueString(), plan.Password.ValueString())
	u.ID = plan.ID.ValueString()
	if err := check.RADIUSUser(&u, all); err != nil {
		return vpnUserModel{}, err
	}
	var saved []unifi.RADIUSUser
	if u.ID == "" {
		saved, err = r.data.client.CreateRADIUSUsers(ctx, []unifi.RADIUSUser{u})
	} else {
		saved, err = r.data.client.UpdateRADIUSUsers(ctx, []unifi.RADIUSUser{u})
	}
	if err != nil {
		return vpnUserModel{}, err
	}
	return vpnUserState(saved[0]), nil
}

func vpnUserState(u unifi.RADIUSUser) vpnUserModel {
	return vpnUserModel{ID: types.StringValue(u.ID), Name: types.StringValue(u.Name), Password: types.StringValue(u.Password)}
}

func (r *vpnUserResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan vpnUserModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue("")
	state, err := r.apply(ctx, plan)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error creating the VPN user", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *vpnUserResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state vpnUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	all, err := r.data.client.ListRADIUSUsers(ctx)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error reading VPN users", err.Error())
		return
	}
	for _, u := range all {
		if u.ID == state.ID.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, vpnUserState(u))...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *vpnUserResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state vpnUserModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	newState, err := r.apply(ctx, plan)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error updating the VPN user", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

func (r *vpnUserResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state vpnUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.data.client.DeleteRADIUSUsers(ctx, []string{state.ID.ValueString()})
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil && !unifi.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting the VPN user", err.Error())
	}
}

// ImportState takes the user's name or ID.
func (r *vpnUserResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	all, err := r.data.client.ListRADIUSUsers(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading VPN users", err.Error())
		return
	}
	for _, u := range all {
		if u.IsVPNUser() && (u.ID == req.ID || strings.EqualFold(u.Name, req.ID)) {
			resp.Diagnostics.Append(resp.State.Set(ctx, vpnUserState(u))...)
			return
		}
	}
	resp.Diagnostics.AddError("VPN user not found", fmt.Sprintf("No VPN user has the name or ID %q.", req.ID))
}

// ---- dreamrouter_vpn_profile (data source) ----

type vpnProfileDataSource struct{}

type vpnProfileModel struct {
	Name           types.String `tfsdk:"name"`
	Server         types.String `tfsdk:"server"`
	Account        types.String `tfsdk:"account"`
	Password       types.String `tfsdk:"password"`
	SharedSecret   types.String `tfsdk:"shared_secret"`
	SendAllTraffic types.Bool   `tfsdk:"send_all_traffic"`
	Content        types.String `tfsdk:"content"`
}

func newVPNProfileDataSource() datasource.DataSource { return &vpnProfileDataSource{} }

func (d *vpnProfileDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_vpn_profile"
}

func (d *vpnProfileDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		Description: "An Apple configuration profile (.mobileconfig) that sets up the L2TP VPN on a Mac, iPhone or iPad: write " +
			"content to a file with local_sensitive_file and open it on the device. It holds the password and pre-shared key. " +
			"The same inputs give the same content. On macOS, start the VPN from System Settings or the menu bar, not with " +
			"scutil, which can't read the shared secret.",
		Attributes: map[string]dschema.Attribute{
			"name":          dschema.StringAttribute{Optional: true, Description: `Name of the VPN on the device. Defaults to "Home VPN".`},
			"server":        dschema.StringAttribute{Required: true, Description: `Address clients connect to, e.g. "home.duckdns.org".`},
			"account":       dschema.StringAttribute{Required: true, Description: "VPN user name, e.g. dreamrouter_vpn_user.anne.name."},
			"password":      dschema.StringAttribute{Required: true, Sensitive: true, Description: "The user's password."},
			"shared_secret": dschema.StringAttribute{Required: true, Sensitive: true, Description: "The server's pre_shared_key."},
			"send_all_traffic": dschema.BoolAttribute{Optional: true,
				Description: "Send all traffic through the VPN (needed to reach the LAN behind the router). Defaults to true."},
			"content": dschema.StringAttribute{Computed: true, Sensitive: true, Description: "The profile (XML)."},
		},
	}
}

func (d *vpnProfileDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m vpnProfileModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	name := "Home VPN"
	if !m.Name.IsNull() {
		name = m.Name.ValueString()
	}
	all := m.SendAllTraffic.IsNull() || m.SendAllTraffic.ValueBool()
	b, err := appleprofile.L2TP{Name: name, Server: m.Server.ValueString(), Account: m.Account.ValueString(),
		Password: m.Password.ValueString(), SharedSecret: m.SharedSecret.ValueString(), SendAllTraffic: all}.Profile()
	if err != nil {
		resp.Diagnostics.AddError("Invalid VPN profile", err.Error())
		return
	}
	m.Content = types.StringValue(string(b))
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
