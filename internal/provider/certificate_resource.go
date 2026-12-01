package provider

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/liketed/dreamrouter-go/check"
	"github.com/liketed/dreamrouter-go/unifi"
)

var (
	_ resource.ResourceWithConfigure      = &certificateResource{}
	_ resource.ResourceWithValidateConfig = &certificateResource{}
)

// certificateResource is a certificate for the router's web interface and
// API, in UniFi OS's certificate manager. The router never returns the
// private key in its list, so the key in the state is the configured one;
// there is no import (a key can't be read back).
type certificateResource struct{ data *providerData }

type certificateModel struct {
	ID           types.String `tfsdk:"id"`
	Name         types.String `tfsdk:"name"`
	Certificate  types.String `tfsdk:"certificate_pem"`
	PrivateKey   types.String `tfsdk:"private_key_pem"`
	Active       types.Bool   `tfsdk:"active"`
	Fingerprint  types.String `tfsdk:"fingerprint"`
	SerialNumber types.String `tfsdk:"serial_number"`
	Names        types.List   `tfsdk:"names"`
	Issuer       types.String `tfsdk:"issuer"`
	ValidFrom    types.String `tfsdk:"valid_from"`
	ValidTo      types.String `tfsdk:"valid_to"`
}

func newCertificateResource() resource.Resource { return &certificateResource{} }

func (r *certificateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_certificate"
}

func (r *certificateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	computed := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc, PlanModifiers: keep}
	}
	resp.Schema = schema.Schema{
		Description: "A certificate for the router's web interface and API (UniFi OS: Settings → Control Plane → Console → " +
			"Certificates), e.g. from your own certificate authority, in place of the router's self-signed unifi.local " +
			"certificate. Activating it reloads the router's web server; nothing restarts. Needs the provider to log in as " +
			"the Owner or a Super Administrator (other roles get HTTP 403). The certificate is checked at plan time: what " +
			"the router would refuse is an error, and what browsers would refuse (over 825 days for Apple devices, no " +
			"server-authentication usage, not covering the router's address) a warning.",
		Attributes: map[string]schema.Attribute{
			"id": computed("The certificate's ID on the router."),
			"name": schema.StringAttribute{
				Required:      true,
				Description:   "Name shown in the web interface; unique on the router. Changing it replaces the certificate.",
				PlanModifiers: replace,
			},
			"certificate_pem": schema.StringAttribute{
				Required: true,
				Description: "The certificate, PEM, optionally followed by intermediate certificates, e.g. " +
					`file("gw.home.internal.crt"). Changing it replaces the certificate.`,
				PlanModifiers: replace,
			},
			"private_key_pem": schema.StringAttribute{
				Required:  true,
				Sensitive: true,
				Description: "Its private key, PEM, RSA or EC, without a passphrase. It is sent only to the router and is " +
					"kept in the Terraform state (as any sensitive value): protect the state. Changing it replaces the certificate.",
				PlanModifiers: replace,
			},
			"active": schema.BoolAttribute{
				Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				Description: "Whether the router serves this certificate. Defaults to true. Activating one deactivates any " +
					"other; false (or destroying the active one) goes back to the router's own certificate.",
			},
			"fingerprint":   computed("SHA-1 fingerprint, as the router shows it."),
			"serial_number": computed("Serial number, in hex."),
			"names": schema.ListAttribute{
				Computed: true, ElementType: types.StringType,
				Description:   "The DNS names, then the IP addresses, the certificate covers.",
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()},
			},
			"issuer":     computed("The issuer's Common Name."),
			"valid_from": computed("Start of validity, RFC 3339."),
			"valid_to":   computed("End of validity, RFC 3339. The router doesn't renew uploaded certificates."),
		},
	}
}

func (r *certificateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ValidateConfig checks the certificate and key, when known, at plan time.
func (r *certificateResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cfg certificateModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}
	crt, key := knownString(cfg.Certificate), knownString(cfg.PrivateKey)
	if crt == nil || key == nil {
		return
	}
	warnings, err := check.Certificate(*crt, *key, "")
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("certificate_pem"), "Invalid certificate", err.Error())
		return
	}
	for _, w := range warnings {
		resp.Diagnostics.AddAttributeWarning(path.Root("certificate_pem"), "Certificate browsers may refuse", w)
	}
}

func certificateState(c unifi.Certificate, crt, key types.String) certificateModel {
	names := []types.String{}
	for _, n := range c.DNSNames() {
		names = append(names, types.StringValue(n))
	}
	list, _ := types.ListValueFrom(context.Background(), types.StringType, names)
	return certificateModel{
		ID: types.StringValue(c.ID), Name: types.StringValue(c.Name), Certificate: crt, PrivateKey: key,
		Active: types.BoolValue(c.Active), Fingerprint: types.StringValue(c.Fingerprint),
		SerialNumber: types.StringValue(c.SerialNumber), Names: list, Issuer: types.StringValue(c.Issuer["CN"]),
		ValidFrom: types.StringValue(c.ValidFrom.UTC().Format(time.RFC3339)), ValidTo: types.StringValue(c.ValidTo.UTC().Format(time.RFC3339)),
	}
}

func (r *certificateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan certificateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	crt, key := plan.Certificate.ValueString(), plan.PrivateKey.ValueString()
	// The router's address is known only now: warn if the certificate
	// doesn't cover it (the other warnings were given at plan time).
	without, _ := check.Certificate(crt, key, "")
	with, _ := check.Certificate(crt, key, check.HostOnly(r.data.host))
	for _, w := range with {
		if !slices.Contains(without, w) {
			resp.Diagnostics.AddAttributeWarning(path.Root("certificate_pem"), "Certificate browsers may refuse", w)
		}
	}
	c, err := r.data.client.UploadCertificate(ctx, plan.Name.ValueString(), crt, key)
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error uploading certificate", err.Error())
		return
	}
	if plan.Active.ValueBool() {
		if err := r.data.client.SetCertificateActive(ctx, c.ID, true); err != nil {
			// Don't leave an upload Terraform doesn't know about: the
			// next apply would be refused as a duplicate.
			_ = r.data.client.DeleteCertificate(ctx, c.ID)
			resp.Diagnostics.AddError("Error activating certificate", err.Error())
			return
		}
		c.Active = true
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, certificateState(c, plan.Certificate, plan.PrivateKey))...)
}

func (r *certificateResource) find(ctx context.Context, id string) (unifi.Certificate, bool, error) {
	list, err := r.data.client.ListCertificates(ctx)
	if err != nil {
		return unifi.Certificate{}, false, err
	}
	for _, c := range list {
		if c.ID == id {
			return c, true, nil
		}
	}
	return unifi.Certificate{}, false, nil
}

func (r *certificateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state certificateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	c, ok, err := r.find(ctx, state.ID.ValueString())
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error reading certificates", err.Error())
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx) // deleted outside Terraform
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, certificateState(c, state.Certificate, state.PrivateKey))...)
}

// Update can only change active; everything else replaces the certificate.
func (r *certificateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state certificateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	err := r.data.client.SetCertificateActive(ctx, id, plan.Active.ValueBool())
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Error changing the active certificate", err.Error())
		return
	}
	c, ok, err := r.find(ctx, id)
	if err != nil || !ok {
		resp.Diagnostics.AddError("Error reading certificate", fmt.Sprintf("certificate %s: %v", id, err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, certificateState(c, state.Certificate, state.PrivateKey))...)
}

func (r *certificateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state certificateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	err := r.data.client.DeleteCertificate(ctx, state.ID.ValueString())
	r.data.warnIfLoginWaited(&resp.Diagnostics)
	if err != nil && !unifi.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting certificate", err.Error())
	}
}
