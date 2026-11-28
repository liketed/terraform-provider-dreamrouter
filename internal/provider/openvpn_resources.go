package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/liketed/dreamrouter-go/check"
	"github.com/liketed/dreamrouter-go/unifi"
)

var (
	_ resource.ResourceWithConfigure      = &ovpnServerResource{}
	_ resource.ResourceWithImportState    = &ovpnServerResource{}
	_ resource.ResourceWithValidateConfig = &ovpnServerResource{}
	_ datasource.DataSourceWithConfigure  = &ovpnConfigDataSource{}
)

// ---- dreamrouter_openvpn_server ----

type ovpnServerResource struct{ data *providerData }

type ovpnServerModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	Enabled    types.Bool   `tfsdk:"enabled"`
	Subnet     types.String `tfsdk:"subnet"`
	Port       types.Int64  `tfsdk:"port"`
	Protocol   types.String `tfsdk:"protocol"`
	Interface  types.String `tfsdk:"interface"`
	DNSServers types.List   `tfsdk:"dns_servers"`
}

func newOVPNServerResource() resource.Resource { return &ovpnServerResource{} }

func (r *ovpnServerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_openvpn_server"
}

func (r *ovpnServerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "The router's OpenVPN server (Settings → VPN → VPN Server), one per router, for the OpenVPN apps. Over TCP it gets " +
			"through networks that block other VPNs. Users are dreamrouter_vpn_user resources (the same as the L2TP server's), " +
			"which need dreamrouter_radius_server: give this resource a depends_on on it. The router makes the certificates; " +
			"dreamrouter_openvpn_config gives the clients' file.",
		Attributes: map[string]schema.Attribute{
			"id":   schema.StringAttribute{Computed: true, Description: "The server's ID on the router.", PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name": schema.StringAttribute{Required: true, Description: "Name shown in the web UI (at most 32 characters); no other network may have it."},
			"enabled": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				Description: "Whether clients can connect. Defaults to true."},
			"subnet": schema.StringAttribute{Required: true,
				Description: `The router's address on the VPN clients' network with its prefix, e.g. "192.168.5.1/24": a private range, /16 to /30, overlapping no network.`},
			"port": schema.Int64Attribute{Required: true, Description: "Port clients connect to, usually 1194. Not TCP 22, 80, 443 or 8443: the router's own services use them.",
				Validators: []validator.Int64{int64validator.Between(1, 65535)}},
			"protocol": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("udp"),
				Description: `"udp" (the default) or "tcp" (gets through more networks).`,
				Validators:  []validator.String{stringvalidator.OneOf("udp", "tcp")}},
			"interface": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("wan"),
				Description: `Internet connection clients connect to: "wan" (the default) or "wan2". Use one that is up (the provider warns).`},
			"dns_servers": schema.ListAttribute{Optional: true, ElementType: types.StringType,
				Description: "DNS servers for clients, at most two IPv4 addresses. Without it, clients use the router.",
				Validators:  []validator.List{listvalidator.SizeAtMost(2)}},
		},
	}
}

func (r *ovpnServerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (m ovpnServerModel) spec(ctx context.Context) (unifi.OpenVPNServerSpec, diag.Diagnostics) {
	var dns []string
	diags := m.DNSServers.ElementsAs(ctx, &dns, false)
	return unifi.OpenVPNServerSpec{Name: m.Name.ValueString(), Enabled: m.Enabled.ValueBool(), Subnet: m.Subnet.ValueString(),
		Port: int(m.Port.ValueInt64()), Protocol: m.Protocol.ValueString(), Interface: m.Interface.ValueString(), DNS: dns}, diags
}

func (r *ovpnServerResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg ovpnServerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.Name.IsUnknown() || cfg.Subnet.IsUnknown() || cfg.Port.IsUnknown() || cfg.Protocol.IsUnknown() ||
		cfg.Interface.IsUnknown() || cfg.DNSServers.IsUnknown() {
		return
	}
	spec, diags := cfg.spec(ctx)
	if diags.HasError() {
		return
	}
	orig := spec
	if err := check.OpenVPNServer(&spec, "", nil, nil); err != nil {
		resp.Diagnostics.AddError("Invalid OpenVPN server", err.Error())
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

func ovpnServerState(s unifi.VPNServer) ovpnServerModel {
	return ovpnServerModel{ID: types.StringValue(s.ID), Name: types.StringValue(s.Name), Enabled: types.BoolValue(s.Enabled),
		Subnet: types.StringValue(s.Subnet), Port: types.Int64Value(int64(s.LocalPort)), Protocol: types.StringValue(strings.ToLower(s.Protocol)),
		Interface: types.StringValue(s.OpenVPNInterface), DNSServers: wgStringList(s.DNS())}
}

func (r *ovpnServerResource) apply(ctx context.Context, plan ovpnServerModel, diags *diag.Diagnostics) (ovpnServerModel, error) {
	spec, d := plan.spec(ctx)
	diags.Append(d...)
	networks, err := r.data.client.ListNetworks(ctx)
	if err != nil {
		return ovpnServerModel{}, err
	}
	servers, err := r.data.client.ListVPNServers(ctx)
	if err != nil {
		return ovpnServerModel{}, err
	}
	id := plan.ID.ValueString()
	if err := check.OpenVPNServer(&spec, id, networks, servers); err != nil {
		return ovpnServerModel{}, err
	}
	var s unifi.VPNServer
	if id == "" {
		s, err = r.data.client.CreateOpenVPNServer(ctx, spec)
	} else {
		start, stop, rerr := unifi.VPNClientRange(spec.Subnet)
		if rerr != nil {
			return ovpnServerModel{}, rerr
		}
		fields := map[string]any{"name": spec.Name, "enabled": spec.Enabled, "ip_subnet": spec.Subnet, "dhcpd_start": start, "dhcpd_stop": stop,
			"local_port": spec.Port, "vpn_protocol": spec.Protocol, "openvpn_interface": spec.Interface}
		for k, v := range unifi.VPNDNSFields(spec.DNS) {
			fields[k] = v
		}
		s, err = r.data.client.UpdateVPNServer(ctx, id, fields)
	}
	if unifi.HasCode(err, unifi.CodeRADIUSServerNotEnabled) {
		return ovpnServerModel{}, fmt.Errorf("%w: add a dreamrouter_radius_server resource and give this one depends_on = [dreamrouter_radius_server.<name>]", err)
	}
	if err != nil {
		return ovpnServerModel{}, err
	}
	if spec.Enabled {
		if st, err := r.data.client.WANStatusOf(ctx, spec.Interface); err == nil && !st.Up {
			diags.AddAttributeWarning(path.Root("interface"), "Internet connection has no address",
				fmt.Sprintf("Internet connection %s has no address, so the OpenVPN server won't start until it has one. Use a connection that is up (see dreamrouter_wans).", spec.Interface))
		}
	}
	return ovpnServerState(s), nil
}

func (r *ovpnServerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ovpnServerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue("")
	state, err := r.apply(ctx, plan, &resp.Diagnostics)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error creating the OpenVPN server", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *ovpnServerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ovpnServerModel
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
			resp.Diagnostics.Append(resp.State.Set(ctx, ovpnServerState(s))...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *ovpnServerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ovpnServerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	newState, err := r.apply(ctx, plan, &resp.Diagnostics)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error updating the OpenVPN server", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

func (r *ovpnServerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ovpnServerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.data.client.DeleteVPNServer(ctx, state.ID.ValueString())
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil && !unifi.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting the OpenVPN server", err.Error())
	}
}

// ImportState takes the server's name or ID.
func (r *ovpnServerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	servers, err := r.data.client.ListVPNServers(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading VPN servers", err.Error())
		return
	}
	for _, s := range servers {
		if s.VPNType == unifi.VPNTypeOpenVPN && (s.ID == req.ID || strings.EqualFold(s.Name, req.ID)) {
			resp.Diagnostics.Append(resp.State.Set(ctx, ovpnServerState(s))...)
			return
		}
	}
	resp.Diagnostics.AddError("OpenVPN server not found", fmt.Sprintf("No OpenVPN server has the name or ID %q.", req.ID))
}

// ---- dreamrouter_openvpn_config (data source) ----

type ovpnConfigDataSource struct{ data *providerData }

type ovpnConfigModel struct {
	ServerID    types.String `tfsdk:"server_id"`
	Endpoint    types.String `tfsdk:"endpoint"`
	SplitTunnel types.Bool   `tfsdk:"split_tunnel"`
	Content     types.String `tfsdk:"content"`
}

func newOVPNConfigDataSource() datasource.DataSource { return &ovpnConfigDataSource{} }

func (d *ovpnConfigDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_openvpn_config"
}

func (d *ovpnConfigDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		Description: "The OpenVPN server's client file (.ovpn), as the router makes it, pointed at endpoint and sending all traffic " +
			"through the VPN: write content to a file with local_sensitive_file and import it into the OpenVPN app. It is the same " +
			"for every user (they sign in with their dreamrouter_vpn_user name and password) and holds the server's certificates.",
		Attributes: map[string]dschema.Attribute{
			"server_id": dschema.StringAttribute{Required: true, Description: "dreamrouter_openvpn_server.home.id."},
			"endpoint":  dschema.StringAttribute{Required: true, Description: `Address clients connect to, e.g. "home.duckdns.org" (instead of the router's current address).`},
			"split_tunnel": dschema.BoolAttribute{Optional: true,
				Description: "Send only the LAN through the VPN. Defaults to false: with a split tunnel, iPhones and Macs don't resolve names on the LAN."},
			"content": dschema.StringAttribute{Computed: true, Sensitive: true, Description: "The file."},
		},
	}
}

func (d *ovpnConfigDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.data = configureDS(req, resp)
}

func (d *ovpnConfigDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m ovpnConfigModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	conf, err := d.data.client.OpenVPNClientConfig(ctx, m.ServerID.ValueString())
	d.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error getting the OpenVPN client file", err.Error())
		return
	}
	conf = unifi.ReplaceOpenVPNRemote(conf, m.Endpoint.ValueString())
	if !m.SplitTunnel.ValueBool() {
		conf = unifi.OpenVPNFullTunnel(conf)
	}
	m.Content = types.StringValue(conf)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
