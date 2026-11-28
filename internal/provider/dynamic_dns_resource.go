package provider

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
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
	_ resource.ResourceWithConfigure      = &dynamicDNSResource{}
	_ resource.ResourceWithImportState    = &dynamicDNSResource{}
	_ resource.ResourceWithValidateConfig = &dynamicDNSResource{}
	_ datasource.DataSourceWithConfigure  = &dynamicDNSEntriesDataSource{}
)

type dynamicDNSResource struct{ data *providerData }

type dynamicDNSModel struct {
	ID        types.String `tfsdk:"id"`
	Interface types.String `tfsdk:"interface"`
	Service   types.String `tfsdk:"service"`
	HostName  types.String `tfsdk:"host_name"`
	Login     types.String `tfsdk:"login"`
	Secret    types.String `tfsdk:"secret"`
	Server    types.String `tfsdk:"server"`
}

func newDynamicDNSResource() resource.Resource { return &dynamicDNSResource{} }

func (r *dynamicDNSResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dynamic_dns"
}

func (r *dynamicDNSResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		Description: "A dynamic DNS entry (Settings → Internet → a WAN → Dynamic DNS): the router keeps host_name at a " +
			"dynamic DNS service pointed at the internet connection's address. The provider puts the secret where the " +
			"service reads it (for DuckDNS that is the login, not the password the web UI suggests) and checks what " +
			"the web UI doesn't, such as DuckDNS's full host name.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:      true,
				Description:   "The entry's ID on the router.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			"interface": schema.StringAttribute{
				Optional: true, Computed: true, Default: stringdefault.StaticString("wan"),
				Description: `Internet connection whose address is published: "wan", "wan2", … Defaults to "wan".`,
			},
			"service": schema.StringAttribute{
				Required:      true,
				Description:   `Dynamic DNS service, e.g. "duckdns", "cloudflare", "noip", "dynv6" or "custom". Changing it replaces the entry.`,
				Validators:    []validator.String{stringvalidator.OneOf(unifi.DynamicDNSServices...)},
				PlanModifiers: replace,
			},
			"host_name": schema.StringAttribute{
				Required:    true,
				Description: `Name to keep updated, e.g. "home.duckdns.org" (for DuckDNS the full name).`,
			},
			"login": schema.StringAttribute{
				Optional: true,
				Description: "Username at the service; for cloudflare the zone name. Not used for duckdns, " +
					"whose token is the login (give it as secret).",
			},
			"secret": schema.StringAttribute{
				Required:    true,
				Sensitive:   true,
				Description: "Password or token: the DuckDNS token, a Cloudflare API token, or the account password. Changed in the web UI, it is set back.",
			},
			"server": schema.StringAttribute{
				Optional: true,
				Description: `Update server for the "custom" service, e.g. "www.example.com/update?host=%h&ip=%i" ` +
					`(%h host name, %u login, %p password, %i address).`,
			},
		},
	}
}

func (r *dynamicDNSResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig catches at plan time what needs no router: a login for a
// service whose secret is the login, and the entry's own rules.
func (r *dynamicDNSResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg dynamicDNSModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	svc, host := knownString(cfg.Service), knownString(cfg.HostName)
	if svc == nil || host == nil || cfg.Login.IsUnknown() || cfg.Interface.IsUnknown() || cfg.Server.IsUnknown() {
		return
	}
	if unifi.SecretInLogin(*svc) && !cfg.Login.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("login"), "No login for "+*svc,
			fmt.Sprintf("%s's token is the login: give it as secret and leave login out.", *svc))
		return
	}
	d := cfg.toAPI()
	if d.Interface == "" {
		d.Interface = "wan"
	}
	// A stand-in secret: the real one may be unknown until apply.
	d.SetSecret("00000000-0000-0000-0000-000000000000")
	if err := check.DynamicDNS(&d, nil); err != nil {
		resp.Diagnostics.AddError("Invalid dynamic DNS entry", err.Error())
		return
	}
	// check tidies values; the state must match the configuration exactly.
	if d.HostName != *host {
		resp.Diagnostics.AddAttributeError(path.Root("host_name"), "Invalid host name", fmt.Sprintf("write it %q, without spaces", d.HostName))
	}
	if i := knownString(cfg.Interface); i != nil && *i != d.Interface {
		resp.Diagnostics.AddAttributeError(path.Root("interface"), "Invalid interface", fmt.Sprintf("write it %q", d.Interface))
	}
	if !cfg.Server.IsNull() && d.Server == "" {
		resp.Diagnostics.AddAttributeError(path.Root("server"), "No server for "+*svc, *svc+" uses no server: leave server out.")
	}
}

func (m dynamicDNSModel) toAPI() unifi.DynamicDNS {
	d := unifi.DynamicDNS{ID: m.ID.ValueString(), Interface: m.Interface.ValueString(), Service: m.Service.ValueString(),
		HostName: m.HostName.ValueString(), Login: m.Login.ValueString(), Server: m.Server.ValueString()}
	d.SetSecret(m.Secret.ValueString())
	return d
}

func nullIfEmpty(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

func dynamicDNSState(d unifi.DynamicDNS) dynamicDNSModel {
	m := dynamicDNSModel{ID: types.StringValue(d.ID), Interface: types.StringValue(d.Interface), Service: types.StringValue(d.Service),
		HostName: types.StringValue(d.HostName), Login: nullIfEmpty(d.Login), Secret: types.StringValue(d.Secret()), Server: nullIfEmpty(d.Server)}
	if unifi.SecretInLogin(d.Service) {
		m.Login = types.StringNull() // the login is the secret
	}
	return m
}

// apply checks the entry against the router's others and creates or updates it.
func (r *dynamicDNSResource) apply(ctx context.Context, plan dynamicDNSModel) (dynamicDNSModel, error) {
	d := plan.toAPI()
	list, err := r.data.client.ListDynamicDNS(ctx)
	if err != nil {
		return dynamicDNSModel{}, err
	}
	if err := check.DynamicDNS(&d, list); err != nil {
		return dynamicDNSModel{}, err
	}
	if d.ID == "" {
		d, err = r.data.client.CreateDynamicDNS(ctx, d)
	} else {
		d, err = r.data.client.UpdateDynamicDNS(ctx, d.ID, map[string]any{"interface": d.Interface, "host_name": d.HostName,
			"login": d.Login, "x_password": d.Password, "server": d.Server})
	}
	if err != nil {
		return dynamicDNSModel{}, err
	}
	return dynamicDNSState(d), nil
}

func (r *dynamicDNSResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan dynamicDNSModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = types.StringValue("")
	state, err := r.apply(ctx, plan)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error creating dynamic DNS entry", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *dynamicDNSResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state dynamicDNSModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	list, err := r.data.client.ListDynamicDNS(ctx)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error reading dynamic DNS entries", err.Error())
		return
	}
	for _, d := range list {
		if d.ID == state.ID.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, dynamicDNSState(d))...)
			return
		}
	}
	resp.State.RemoveResource(ctx) // deleted outside Terraform
}

func (r *dynamicDNSResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state dynamicDNSModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	plan.ID = state.ID
	newState, err := r.apply(ctx, plan)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error updating dynamic DNS entry", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, newState)...)
}

func (r *dynamicDNSResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state dynamicDNSModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.data.client.DeleteDynamicDNS(ctx, state.ID.ValueString())
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil && !unifi.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting dynamic DNS entry", err.Error())
	}
}

// ImportState accepts the host name, INTERFACE/HOST-NAME (when the name is
// on several connections) or the ID.
func (r *dynamicDNSResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	list, err := r.data.client.ListDynamicDNS(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Error reading dynamic DNS entries", err.Error())
		return
	}
	iface, host, scoped := strings.Cut(req.ID, "/")
	if !scoped {
		iface, host = "", req.ID
	}
	var found []unifi.DynamicDNS
	for _, d := range list {
		if d.ID == req.ID || (strings.EqualFold(d.HostName, host) && (iface == "" || strings.EqualFold(d.Interface, iface))) {
			found = append(found, d)
		}
	}
	switch len(found) {
	case 1:
		resp.Diagnostics.Append(resp.State.Set(ctx, dynamicDNSState(found[0]))...)
	case 0:
		resp.Diagnostics.AddError("Dynamic DNS entry not found", fmt.Sprintf("No dynamic DNS entry has the host name or ID %q.", req.ID))
	default:
		resp.Diagnostics.AddError("Several dynamic DNS entries", fmt.Sprintf("%q is on several internet connections; import it as INTERFACE/%s, e.g. wan/%s.", host, host, host))
	}
}

// dynamicDNSEntriesDataSource lists the dynamic DNS entries, without secrets.
type dynamicDNSEntriesDataSource struct{ data *providerData }

type dynamicDNSEntryModel struct {
	ID        types.String `tfsdk:"id"`
	Interface types.String `tfsdk:"interface"`
	Service   types.String `tfsdk:"service"`
	HostName  types.String `tfsdk:"host_name"`
	Login     types.String `tfsdk:"login"`
	Server    types.String `tfsdk:"server"`
}

type dynamicDNSEntriesModel struct {
	Entries []dynamicDNSEntryModel `tfsdk:"entries"`
}

func newDynamicDNSEntriesDataSource() datasource.DataSource { return &dynamicDNSEntriesDataSource{} }

func (d *dynamicDNSEntriesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_dynamic_dns_entries"
}

func (d *dynamicDNSEntriesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	str := func(desc string) dschema.StringAttribute {
		return dschema.StringAttribute{Computed: true, Description: desc}
	}
	resp.Schema = dschema.Schema{
		Description: "Lists the router's dynamic DNS entries, including those made in the web UI, without their secrets.",
		Attributes: map[string]dschema.Attribute{
			"entries": dschema.ListNestedAttribute{
				Computed:    true,
				Description: "The entries, sorted by interface and host name.",
				NestedObject: dschema.NestedAttributeObject{Attributes: map[string]dschema.Attribute{
					"id":        str("The entry's ID."),
					"interface": str(`Internet connection, e.g. "wan".`),
					"service":   str(`Service, e.g. "duckdns".`),
					"host_name": str("Name kept updated."),
					"login":     str("Username or zone name; null for services whose secret is the login (duckdns)."),
					"server":    str(`Update server, for "custom".`),
				}},
			},
		},
	}
}

func (d *dynamicDNSEntriesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.data = configureDS(req, resp)
}

func (d *dynamicDNSEntriesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	list, err := d.data.client.ListDynamicDNS(ctx)
	d.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error listing dynamic DNS entries", err.Error())
		return
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Interface != list[j].Interface {
			return list[i].Interface < list[j].Interface
		}
		return list[i].HostName < list[j].HostName
	})
	m := dynamicDNSEntriesModel{Entries: []dynamicDNSEntryModel{}}
	for _, e := range list {
		s := dynamicDNSState(e)
		m.Entries = append(m.Entries, dynamicDNSEntryModel{ID: s.ID, Interface: s.Interface, Service: s.Service,
			HostName: s.HostName, Login: s.Login, Server: s.Server})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}
