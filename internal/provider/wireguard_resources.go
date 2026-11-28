package provider

import (
	"context"
	"fmt"
	"net"
	"strconv"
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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/liketed/dreamrouter-go/check"
	"github.com/liketed/dreamrouter-go/unifi"
	"github.com/liketed/dreamrouter-go/wgconfig"
)

var (
	_ resource.ResourceWithConfigure      = &wgServerResource{}
	_ resource.ResourceWithImportState    = &wgServerResource{}
	_ resource.ResourceWithValidateConfig = &wgServerResource{}
	_ resource.ResourceWithConfigure      = &wgUserResource{}
	_ resource.ResourceWithImportState    = &wgUserResource{}
	_ resource.ResourceWithValidateConfig = &wgUserResource{}
	_ datasource.DataSource               = &wgConfigDataSource{}
)

func wgStringList(vals []string) types.List {
	if len(vals) == 0 {
		return types.ListNull(types.StringType)
	}
	elems := make([]attr.Value, len(vals))
	for i, v := range vals {
		elems[i] = types.StringValue(v)
	}
	return types.ListValueMust(types.StringType, elems)
}

// ---- dreamrouter_wireguard_server ----

type wgServerResource struct{ data *providerData }

type wgServerModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	Enabled    types.Bool   `tfsdk:"enabled"`
	Subnet     types.String `tfsdk:"subnet"`
	Port       types.Int64  `tfsdk:"port"`
	Interface  types.String `tfsdk:"interface"`
	DNSServers types.List   `tfsdk:"dns_servers"`
	PrivateKey types.String `tfsdk:"private_key"`
	PublicKey  types.String `tfsdk:"public_key"`
}

func newWGServerResource() resource.Resource { return &wgServerResource{} }

func (r *wgServerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_wireguard_server"
}

func (r *wgServerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		Description: "A WireGuard VPN server (Settings → VPN → VPN Server), for the WireGuard apps on macOS, iOS, Android, Windows and " +
			"Linux. Users are dreamrouter_wireguard_user resources. Enabled, the router accepts WireGuard on the UDP port from the internet.",
		Attributes: map[string]schema.Attribute{
			"id":   schema.StringAttribute{Computed: true, Description: "The server's ID on the router.", PlanModifiers: keep},
			"name": schema.StringAttribute{Required: true, Description: "Name shown in the web UI (at most 32 characters); no other network may have it."},
			"enabled": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				Description: "Whether clients can connect. Defaults to true."},
			"subnet": schema.StringAttribute{Required: true,
				Description: `The router's address on the VPN clients' network with its prefix, e.g. "192.168.4.1/24": a private range, /16 to /30, overlapping no network.`},
			"port": schema.Int64Attribute{Required: true, Description: "UDP port clients connect to, usually 51820.",
				Validators: []validator.Int64{int64validator.Between(1, 65535)}},
			"interface": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString("wan"),
				Description: `Internet connection clients connect to: "wan" (the default) or "wan2". Use one that is up (the provider warns).`},
			"dns_servers": schema.ListAttribute{Optional: true, ElementType: types.StringType,
				Description: "DNS servers for clients, at most two IPv4 addresses. Without it, clients use the router.",
				Validators:  []validator.List{listvalidator.SizeAtMost(2)}},
			"private_key": schema.StringAttribute{Optional: true, Computed: true, Sensitive: true, PlanModifiers: keep,
				Description: "The server's private key (wg genkey). Without it the provider makes one; changing it means every client needs the new public key."},
			"public_key": schema.StringAttribute{Computed: true, PlanModifiers: keep, Description: "The server's public key, which clients need."},
		},
	}
}

func (r *wgServerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (m wgServerModel) spec(ctx context.Context) (unifi.WireGuardServerSpec, diag.Diagnostics) {
	var dns []string
	diags := m.DNSServers.ElementsAs(ctx, &dns, false)
	pk := ""
	if !m.PrivateKey.IsUnknown() {
		pk = m.PrivateKey.ValueString()
	}
	return unifi.WireGuardServerSpec{Name: m.Name.ValueString(), Enabled: m.Enabled.ValueBool(), Subnet: m.Subnet.ValueString(),
		Port: int(m.Port.ValueInt64()), Interface: m.Interface.ValueString(), DNS: dns, PrivateKey: pk}, diags
}

func (r *wgServerResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg wgServerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || cfg.Name.IsUnknown() || cfg.Subnet.IsUnknown() || cfg.Port.IsUnknown() || cfg.Interface.IsUnknown() ||
		cfg.DNSServers.IsUnknown() || cfg.PrivateKey.IsUnknown() {
		return
	}
	spec, diags := cfg.spec(ctx)
	if diags.HasError() {
		return
	}
	orig := spec
	if err := check.WireGuardServer(&spec, "", nil, nil); err != nil {
		resp.Diagnostics.AddError("Invalid WireGuard server", err.Error())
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

func wgServerState(s unifi.VPNServer) wgServerModel {
	return wgServerModel{ID: types.StringValue(s.ID), Name: types.StringValue(s.Name), Enabled: types.BoolValue(s.Enabled),
		Subnet: types.StringValue(s.Subnet), Port: types.Int64Value(int64(s.LocalPort)), Interface: types.StringValue(s.WireGuardInterface),
		DNSServers: wgStringList(s.DNS()), PrivateKey: types.StringValue(s.WireGuardPrivateKey), PublicKey: types.StringValue(s.WireGuardPublicKey)}
}

func (r *wgServerResource) apply(ctx context.Context, plan wgServerModel, diags *diag.Diagnostics) (wgServerModel, error) {
	spec, d := plan.spec(ctx)
	diags.Append(d...)
	networks, err := r.data.client.ListNetworks(ctx)
	if err != nil {
		return wgServerModel{}, err
	}
	servers, err := r.data.client.ListVPNServers(ctx)
	if err != nil {
		return wgServerModel{}, err
	}
	id := plan.ID.ValueString()
	if err := check.WireGuardServer(&spec, id, networks, servers); err != nil {
		return wgServerModel{}, err
	}
	var s unifi.VPNServer
	if id == "" {
		s, err = r.data.client.CreateWireGuardServer(ctx, spec)
	} else {
		start, stop, rerr := unifi.VPNClientRange(spec.Subnet)
		if rerr != nil {
			return wgServerModel{}, rerr
		}
		fields := map[string]any{"name": spec.Name, "enabled": spec.Enabled, "ip_subnet": spec.Subnet, "dhcpd_start": start, "dhcpd_stop": stop,
			"local_port": spec.Port, "wireguard_interface": spec.Interface}
		if spec.PrivateKey != "" {
			pub, kerr := unifi.WireGuardPublicKey(spec.PrivateKey)
			if kerr != nil {
				return wgServerModel{}, kerr
			}
			fields["x_wireguard_private_key"], fields["wireguard_public_key"] = spec.PrivateKey, pub
		}
		for k, v := range unifi.VPNDNSFields(spec.DNS) {
			fields[k] = v
		}
		s, err = r.data.client.UpdateVPNServer(ctx, id, fields)
	}
	if err != nil {
		return wgServerModel{}, err
	}
	if spec.Enabled {
		if st, err := r.data.client.WANStatusOf(ctx, spec.Interface); err == nil && !st.Up {
			diags.AddAttributeWarning(path.Root("interface"), "Internet connection has no address",
				fmt.Sprintf("Internet connection %s has no address, so the WireGuard server won't start until it has one. Use a connection that is up (see dreamrouter_wans).", spec.Interface))
		}
	}
	return wgServerState(s), nil
}

func (r *wgServerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan wgServerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue("")
	state, err := r.apply(ctx, plan, &resp.Diagnostics)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error creating the WireGuard server", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *wgServerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state wgServerModel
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
			resp.Diagnostics.Append(resp.State.Set(ctx, wgServerState(s))...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *wgServerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state wgServerModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	newState, err := r.apply(ctx, plan, &resp.Diagnostics)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error updating the WireGuard server", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

// Delete deletes the server and any users left on it.
func (r *wgServerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state wgServerModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	if users, err := r.data.client.ListWireGuardUsers(ctx, id); err == nil && len(users) > 0 {
		var ids []string
		for _, u := range users {
			ids = append(ids, u.ID)
		}
		_ = r.data.client.DeleteWireGuardUsers(ctx, id, ids)
	}
	err := r.data.client.DeleteVPNServer(ctx, id)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil && !unifi.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting the WireGuard server", err.Error())
	}
}

// ImportState takes the server's name or ID.
func (r *wgServerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	servers, err := r.data.client.ListVPNServers(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading VPN servers", err.Error())
		return
	}
	for _, s := range servers {
		if s.VPNType == unifi.VPNTypeWireGuard && (s.ID == req.ID || strings.EqualFold(s.Name, req.ID)) {
			resp.Diagnostics.Append(resp.State.Set(ctx, wgServerState(s))...)
			return
		}
	}
	resp.Diagnostics.AddError("WireGuard server not found", fmt.Sprintf("No WireGuard server has the name or ID %q.", req.ID))
}

// ---- dreamrouter_wireguard_user ----

type wgUserResource struct{ data *providerData }

type wgUserModel struct {
	ID              types.String `tfsdk:"id"`
	ServerID        types.String `tfsdk:"server_id"`
	Name            types.String `tfsdk:"name"`
	Address         types.String `tfsdk:"address"`
	PublicKey       types.String `tfsdk:"public_key"`
	PrivateKey      types.String `tfsdk:"private_key"`
	PresharedKey    types.String `tfsdk:"preshared_key"`
	UsePresharedKey types.Bool   `tfsdk:"use_preshared_key"`
}

func newWGUserResource() resource.Resource { return &wgUserResource{} }

func (r *wgUserResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_wireguard_user"
}

func (r *wgUserResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A client (peer) of a WireGuard server. Without public_key the provider makes the client's key pair and keeps the " +
			"private key in the state, for dreamrouter_wireguard_config; with public_key (from a device that made its own keys) the " +
			"private key stays on the device. The router only ever gets the public key.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: keep, Description: "The user's ID on the router."},
			"server_id": schema.StringAttribute{Required: true, PlanModifiers: replace,
				Description: "The WireGuard server, e.g. dreamrouter_wireguard_server.home.id. Changing it replaces the user."},
			"name": schema.StringAttribute{Required: true, Description: "Name, 1 to 32 characters, unique on the server."},
			"address": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keep,
				Description: "The client's address in the server's subnet. Defaults to the first free one."},
			"public_key": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keep,
				Description: "The client's public key. Without it the provider makes a key pair (and private_key)."},
			"private_key": schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: keep,
				Description: "The client's private key, if the provider made the key pair; empty if public_key was given."},
			"use_preshared_key": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				Description: "Add a random preshared key, an extra secret shared by this client and the server. Defaults to true."},
			"preshared_key": schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: keep, Description: "The preshared key, if any."},
		},
	}
}

func (r *wgUserResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.data = providerDataFrom(req.ProviderData, &resp.Diagnostics)
}

func (r *wgUserResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg wgUserModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if n := knownString(cfg.Name); n != nil && (strings.TrimSpace(*n) != *n || *n == "" || len(*n) > 32) {
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Invalid name", "a name of 1 to 32 characters, without leading or trailing spaces")
	}
	if k := knownString(cfg.PublicKey); k != nil {
		if _, err := unifi.WireGuardPublicKey(*k); err != nil { // any 32-byte key decodes as an X25519 scalar
			resp.Diagnostics.AddAttributeError(path.Root("public_key"), "Invalid public key", "a WireGuard key is 32 bytes in base64 (44 characters)")
		}
	}
}

func (r *wgUserResource) server(ctx context.Context, id string) (unifi.VPNServer, error) {
	servers, err := r.data.client.ListVPNServers(ctx)
	if err != nil {
		return unifi.VPNServer{}, err
	}
	for _, s := range servers {
		if s.ID == id && s.VPNType == unifi.VPNTypeWireGuard {
			return s, nil
		}
	}
	return unifi.VPNServer{}, fmt.Errorf("no WireGuard server with the ID %q", id)
}

func wgUserState(u unifi.WireGuardUser, prev wgUserModel) wgUserModel {
	m := wgUserModel{ID: types.StringValue(u.ID), ServerID: types.StringValue(u.NetworkID), Name: types.StringValue(u.Name),
		Address: types.StringValue(u.InterfaceIP), PublicKey: types.StringValue(u.PublicKey), PresharedKey: types.StringValue(u.PresharedKey),
		UsePresharedKey: types.BoolValue(u.PresharedKey != ""), PrivateKey: types.StringValue("")}
	if u.NetworkID == "" {
		m.ServerID = prev.ServerID
	}
	// The router never has the private key: keep the one made here, while it
	// still matches the stored public key.
	if pk := prev.PrivateKey.ValueString(); pk != "" {
		if pub, err := unifi.WireGuardPublicKey(pk); err == nil && pub == u.PublicKey {
			m.PrivateKey = types.StringValue(pk)
		}
	}
	return m
}

func (r *wgUserResource) apply(ctx context.Context, plan, prev wgUserModel) (wgUserModel, error) {
	srv, err := r.server(ctx, plan.ServerID.ValueString())
	if err != nil {
		return wgUserModel{}, err
	}
	users, err := r.data.client.ListWireGuardUsers(ctx, srv.ID)
	if err != nil {
		return wgUserModel{}, err
	}
	u := unifi.WireGuardUser{ID: plan.ID.ValueString(), Name: plan.Name.ValueString()}
	if a := knownString(plan.Address); a != nil {
		u.InterfaceIP = *a
	} else if u.InterfaceIP, err = check.FreeWireGuardAddress(srv, users); err != nil {
		return wgUserModel{}, err
	}
	private := prev.PrivateKey.ValueString()
	switch k := knownString(plan.PublicKey); {
	case k != nil:
		u.PublicKey = *k
	case private != "":
		u.PublicKey, _ = unifi.WireGuardPublicKey(private)
	default:
		if private, u.PublicKey, err = unifi.NewWireGuardKeyPair(); err != nil {
			return wgUserModel{}, err
		}
	}
	if plan.UsePresharedKey.ValueBool() {
		if u.PresharedKey = prev.PresharedKey.ValueString(); u.PresharedKey == "" {
			if u.PresharedKey, err = unifi.NewWireGuardPresharedKey(); err != nil {
				return wgUserModel{}, err
			}
		}
	}
	if err := check.WireGuardUser(&u, srv, users); err != nil {
		return wgUserModel{}, err
	}
	var saved []unifi.WireGuardUser
	if u.ID == "" {
		saved, err = r.data.client.CreateWireGuardUsers(ctx, srv.ID, []unifi.WireGuardUser{u})
	} else {
		saved, err = r.data.client.UpdateWireGuardUsers(ctx, srv.ID, []unifi.WireGuardUser{u})
	}
	if err != nil {
		return wgUserModel{}, err
	}
	prev.PrivateKey = types.StringValue(private)
	prev.ServerID = plan.ServerID
	return wgUserState(saved[0], prev), nil
}

func (r *wgUserResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan wgUserModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue("")
	state, err := r.apply(ctx, plan, wgUserModel{PrivateKey: types.StringValue(""), PresharedKey: types.StringValue("")})
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error creating the WireGuard user", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *wgUserResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state wgUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	users, err := r.data.client.ListWireGuardUsers(ctx, state.ServerID.ValueString())
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if unifi.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading WireGuard users", err.Error())
		return
	}
	for _, u := range users {
		if u.ID == state.ID.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, wgUserState(u, state))...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *wgUserResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state wgUserModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	if !plan.UsePresharedKey.ValueBool() {
		state.PresharedKey = types.StringValue("")
	}
	newState, err := r.apply(ctx, plan, state)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error updating the WireGuard user", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

func (r *wgUserResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state wgUserModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.data.client.DeleteWireGuardUsers(ctx, state.ServerID.ValueString(), []string{state.ID.ValueString()})
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil && !unifi.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting the WireGuard user", err.Error())
	}
}

// ImportState takes SERVER/USER (names or IDs). The private key isn't on the
// router, so an imported user has none.
func (r *wgUserResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	srvName, userName, ok := strings.Cut(req.ID, "/")
	if !ok {
		resp.Diagnostics.AddError("Invalid import ID", `Import a WireGuard user as "SERVER/USER", e.g. "WireGuard VPN/anne".`)
		return
	}
	servers, err := r.data.client.ListVPNServers(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading VPN servers", err.Error())
		return
	}
	for _, s := range servers {
		if s.VPNType != unifi.VPNTypeWireGuard || (s.ID != srvName && !strings.EqualFold(s.Name, srvName)) {
			continue
		}
		users, err := r.data.client.ListWireGuardUsers(ctx, s.ID)
		if err != nil {
			resp.Diagnostics.AddError("Error reading WireGuard users", err.Error())
			return
		}
		for _, u := range users {
			if u.ID == userName || strings.EqualFold(u.Name, userName) {
				if u.NetworkID == "" {
					u.NetworkID = s.ID
				}
				resp.Diagnostics.Append(resp.State.Set(ctx, wgUserState(u, wgUserModel{PrivateKey: types.StringValue("")}))...)
				return
			}
		}
	}
	resp.Diagnostics.AddError("WireGuard user not found", fmt.Sprintf("No WireGuard user %q.", req.ID))
}

// ---- dreamrouter_wireguard_config (data source) ----

type wgConfigDataSource struct{}

type wgConfigModel struct {
	PrivateKey      types.String `tfsdk:"private_key"`
	Address         types.String `tfsdk:"address"`
	DNS             types.List   `tfsdk:"dns"`
	ServerPublicKey types.String `tfsdk:"server_public_key"`
	PresharedKey    types.String `tfsdk:"preshared_key"`
	Endpoint        types.String `tfsdk:"endpoint"`
	Port            types.Int64  `tfsdk:"port"`
	AllowedIPs      types.List   `tfsdk:"allowed_ips"`
	Content         types.String `tfsdk:"content"`
}

func newWGConfigDataSource() datasource.DataSource { return &wgConfigDataSource{} }

func (d *wgConfigDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_wireguard_config"
}

func (d *wgConfigDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		Description: "A WireGuard client configuration (.conf), as the web UI offers for download: write content to a file with " +
			"local_sensitive_file and import it into the WireGuard app, or show it as a QR code. It holds the client's private key.",
		Attributes: map[string]dschema.Attribute{
			"private_key":       dschema.StringAttribute{Required: true, Sensitive: true, Description: "The client's private key, e.g. dreamrouter_wireguard_user.anne.private_key."},
			"address":           dschema.StringAttribute{Required: true, Description: "The client's address, e.g. dreamrouter_wireguard_user.anne.address."},
			"dns":               dschema.ListAttribute{Optional: true, ElementType: types.StringType, Description: "DNS servers; e.g. the router's address on the VPN subnet."},
			"server_public_key": dschema.StringAttribute{Required: true, Description: "dreamrouter_wireguard_server.home.public_key."},
			"preshared_key":     dschema.StringAttribute{Optional: true, Sensitive: true, Description: "dreamrouter_wireguard_user.anne.preshared_key, if any."},
			"endpoint":          dschema.StringAttribute{Required: true, Description: `Host clients connect to, e.g. "home.duckdns.org".`},
			"port":              dschema.Int64Attribute{Required: true, Description: "dreamrouter_wireguard_server.home.port."},
			"allowed_ips": dschema.ListAttribute{Optional: true, ElementType: types.StringType,
				Description: `What goes through the VPN; default everything ("0.0.0.0/0"), to reach the LAN and use the home connection.`},
			"content": dschema.StringAttribute{Computed: true, Sensitive: true, Description: "The configuration."},
		},
	}
}

func (d *wgConfigDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m wgConfigModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var dns, allowed []string
	resp.Diagnostics.Append(m.DNS.ElementsAs(ctx, &dns, false)...)
	resp.Diagnostics.Append(m.AllowedIPs.ElementsAs(ctx, &allowed, false)...)
	conf, err := wgconfig.Client{PrivateKey: m.PrivateKey.ValueString(), Address: m.Address.ValueString(), DNS: dns,
		ServerPublicKey: m.ServerPublicKey.ValueString(), PresharedKey: m.PresharedKey.ValueString(),
		Endpoint: net.JoinHostPort(m.Endpoint.ValueString(), strconv.FormatInt(m.Port.ValueInt64(), 10)), AllowedIPs: allowed}.Config()
	if err != nil {
		resp.Diagnostics.AddError("Invalid WireGuard configuration", err.Error())
		return
	}
	m.Content = types.StringValue(conf)
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
