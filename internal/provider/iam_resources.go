package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func stringListValue(ctx context.Context, in []string, diags *diag.Diagnostics) types.List {
	if in == nil {
		in = []string{}
	}
	val, d := types.ListValueFrom(ctx, types.StringType, in)
	diags.Append(d...)
	return val
}

func readStringList(ctx context.Context, list types.List, diags *diag.Diagnostics) []string {
	if list.IsNull() || list.IsUnknown() {
		return []string{}
	}
	var out []string
	diags.Append(list.ElementsAs(ctx, &out, false)...)
	return out
}

func stringMapValue(ctx context.Context, in map[string]string, diags *diag.Diagnostics) types.Map {
	if in == nil {
		in = map[string]string{}
	}
	val, d := types.MapValueFrom(ctx, types.StringType, in)
	diags.Append(d...)
	return val
}

func readStringMap(ctx context.Context, m types.Map, diags *diag.Diagnostics) map[string]string {
	if m.IsNull() || m.IsUnknown() {
		return map[string]string{}
	}
	out := map[string]string{}
	diags.Append(m.ElementsAs(ctx, &out, false)...)
	return out
}

// ============================================================================
// 1. hostport_iam_role
// ============================================================================

type iamRoleResource struct{ client *Client }

var (
	_ resource.ResourceWithConfigure   = (*iamRoleResource)(nil)
	_ resource.ResourceWithImportState = (*iamRoleResource)(nil)
)

type iamRoleModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Permissions types.List   `tfsdk:"permissions"`
	BuiltIn     types.Bool   `tfsdk:"built_in"`
}

func (r *iamRoleResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "hostport_iam_role"
}

func (r *iamRoleResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = rschema.Schema{
		Description: "A custom Hostport IAM role within the active tenant.",
		Attributes: map[string]rschema.Attribute{
			"id": rschema.StringAttribute{Computed: true, Description: "The role's unique name.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"name": rschema.StringAttribute{Required: true, Description: "Custom role name.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"description": rschema.StringAttribute{Optional: true, Computed: true, Description: "Role description.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"permissions": rschema.ListAttribute{Required: true, ElementType: types.StringType,
				Description: "PDP permission verbs granted by this role."},
			"built_in": rschema.BoolAttribute{Computed: true, Description: "Whether the role is a platform built-in role.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}},
		},
	}
}

func (r *iamRoleResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*Client); ok {
		r.client = c
	}
}

func roleModelFromDTO(ctx context.Context, dto *iamRoleDTO, diags *diag.Diagnostics) iamRoleModel {
	return iamRoleModel{
		ID:          types.StringValue(dto.Name),
		Name:        types.StringValue(dto.Name),
		Description: types.StringValue(dto.Description),
		Permissions: stringListValue(ctx, dto.Permissions, diags),
		BuiltIn:     types.BoolValue(dto.BuiltIn),
	}
}

func (r *iamRoleResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan iamRoleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	perms := readStringList(ctx, plan.Permissions, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	desc := ""
	if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		desc = plan.Description.ValueString()
	}
	created, err := r.client.createIAMRole(ctx, map[string]any{
		"name":        plan.Name.ValueString(),
		"description": desc,
		"permissions": perms,
	})
	if err != nil {
		resp.Diagnostics.AddError("Creating IAM role "+plan.Name.ValueString(), err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, roleModelFromDTO(ctx, created, &resp.Diagnostics))...)
}

func (r *iamRoleResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state iamRoleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	roles, err := r.client.listIAMRoles(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading IAM role "+state.ID.ValueString(), err.Error())
		return
	}
	name := state.ID.ValueString()
	for i := range roles {
		if roles[i].Name == name {
			resp.Diagnostics.Append(resp.State.Set(ctx, roleModelFromDTO(ctx, &roles[i], &resp.Diagnostics))...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *iamRoleResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state iamRoleModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	perms := readStringList(ctx, plan.Permissions, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	desc := ""
	if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		desc = plan.Description.ValueString()
	}
	updated, err := r.client.updateIAMRole(ctx, state.ID.ValueString(), map[string]any{
		"description": desc,
		"permissions": perms,
	})
	if err != nil {
		resp.Diagnostics.AddError("Updating IAM role "+state.ID.ValueString(), err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, roleModelFromDTO(ctx, updated, &resp.Diagnostics))...)
}

func (r *iamRoleResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state iamRoleModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	if err := r.client.deleteIAMRole(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Deleting IAM role "+state.ID.ValueString(), err.Error())
	}
}

func (r *iamRoleResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ============================================================================
// 2. hostport_iam_role_binding
// ============================================================================

type iamRoleBindingResource struct{ client *Client }

var (
	_ resource.ResourceWithConfigure   = (*iamRoleBindingResource)(nil)
	_ resource.ResourceWithImportState = (*iamRoleBindingResource)(nil)
)

type iamRoleBindingModel struct {
	ID          types.String `tfsdk:"id"`
	Subject     types.String `tfsdk:"subject"`
	SubjectKind types.String `tfsdk:"subject_kind"`
	TenantID    types.String `tfsdk:"tenant_id"`
	Role        types.String `tfsdk:"role"`
	ScopeKind   types.String `tfsdk:"scope_kind"`
	ScopeID     types.String `tfsdk:"scope_id"`
	ConditionID types.String `tfsdk:"condition_id"`
	Effect      types.String `tfsdk:"effect"`
	ExpiresAt   types.String `tfsdk:"expires_at"`
	Source      types.String `tfsdk:"source"`
}

func (r *iamRoleBindingResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "hostport_iam_role_binding"
}

func (r *iamRoleBindingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = rschema.Schema{
		Description: "Binds a role to a principal (user, service principal, or group) with Allow or Deny effect and optional JIT expiry.",
		Attributes: map[string]rschema.Attribute{
			"id":      rschema.StringAttribute{Computed: true, Description: "Role binding ID.", PlanModifiers: keep},
			"subject": rschema.StringAttribute{Required: true, Description: "Principal subject (e.g. user_<guid>, spn_<guid>, or group:<guid>).", PlanModifiers: replace},
			"subject_kind": rschema.StringAttribute{Optional: true, Computed: true,
				Description:   "Principal kind: human_user, service_principal, or managed_identity.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()}},
			"tenant_id":    rschema.StringAttribute{Required: true, Description: "Owning tenant ID.", PlanModifiers: replace},
			"role":         rschema.StringAttribute{Required: true, Description: "Built-in or custom role name.", PlanModifiers: replace},
			"scope_kind":   rschema.StringAttribute{Required: true, Description: "Scope kind: tenant, project, environment, resource, or enterprise.", PlanModifiers: replace},
			"scope_id":     rschema.StringAttribute{Required: true, Description: "Target scope node ID.", PlanModifiers: replace},
			"condition_id": rschema.StringAttribute{Optional: true, Description: "Optional ABAC condition ID.", PlanModifiers: replace},
			"effect": rschema.StringAttribute{Optional: true, Computed: true, Description: "Binding effect: allow or deny (default: allow).",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()}},
			"expires_at": rschema.StringAttribute{Optional: true, Description: "Optional UTC RFC3339 expiration timestamp for JIT bindings.", PlanModifiers: replace},
			"source":     rschema.StringAttribute{Computed: true, Description: "Binding provenance (manual or directory).", PlanModifiers: keep},
		},
	}
}

func (r *iamRoleBindingResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*Client); ok {
		r.client = c
	}
}

func bindingModelFromDTO(dto *iamRoleBindingDTO) iamRoleBindingModel {
	effect := dto.Effect
	if effect == "" {
		effect = "allow"
	}
	source := dto.Source
	if source == "" {
		source = "manual"
	}
	return iamRoleBindingModel{
		ID:          types.StringValue(dto.ID),
		Subject:     types.StringValue(dto.Subject.Subject),
		SubjectKind: types.StringValue(dto.Subject.Kind),
		TenantID:    types.StringValue(dto.Subject.TenantID),
		Role:        types.StringValue(dto.Role),
		ScopeKind:   types.StringValue(dto.ScopeKind),
		ScopeID:     types.StringValue(dto.ScopeID),
		ConditionID: types.StringPointerValue(dto.ConditionID),
		Effect:      types.StringValue(effect),
		ExpiresAt:   types.StringPointerValue(dto.ExpiresAt),
		Source:      types.StringValue(source),
	}
}

func (r *iamRoleBindingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan iamRoleBindingModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	kind := "human_user"
	if !plan.SubjectKind.IsNull() && !plan.SubjectKind.IsUnknown() && plan.SubjectKind.ValueString() != "" {
		kind = plan.SubjectKind.ValueString()
	} else if strings.HasPrefix(plan.Subject.ValueString(), "spn_") {
		kind = "service_principal"
	}
	body := map[string]any{
		"subject": map[string]any{
			"kind":     kind,
			"subject":  plan.Subject.ValueString(),
			"tenantId": plan.TenantID.ValueString(),
		},
		"role":      plan.Role.ValueString(),
		"scopeKind": plan.ScopeKind.ValueString(),
		"scopeId":   plan.ScopeID.ValueString(),
	}
	if !plan.ConditionID.IsNull() && !plan.ConditionID.IsUnknown() {
		body["conditionId"] = plan.ConditionID.ValueString()
	}
	if !plan.Effect.IsNull() && !plan.Effect.IsUnknown() {
		body["effect"] = plan.Effect.ValueString()
	}
	if !plan.ExpiresAt.IsNull() && !plan.ExpiresAt.IsUnknown() {
		body["expiresAt"] = plan.ExpiresAt.ValueString()
	}
	created, err := r.client.createIAMRoleBinding(ctx, body)
	if err != nil {
		resp.Diagnostics.AddError("Creating IAM role binding", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, bindingModelFromDTO(created))...)
}

func (r *iamRoleBindingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state iamRoleBindingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	bindings, err := r.client.listIAMRoleBindings(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading IAM role binding "+state.ID.ValueString(), err.Error())
		return
	}
	for i := range bindings {
		if bindings[i].ID == state.ID.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, bindingModelFromDTO(&bindings[i]))...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *iamRoleBindingResource) Update(_ context.Context, _ resource.UpdateRequest, resp *resource.UpdateResponse) {
	resp.Diagnostics.AddError("Immutable resource", "Role bindings are immutable; Terraform replaces them on change.")
}

func (r *iamRoleBindingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state iamRoleBindingModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	if err := r.client.deleteIAMRoleBinding(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Deleting IAM role binding "+state.ID.ValueString(), err.Error())
	}
}

func (r *iamRoleBindingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ============================================================================
// 3. hostport_service_principal
// ============================================================================

type servicePrincipalResource struct{ client *Client }

var (
	_ resource.ResourceWithConfigure   = (*servicePrincipalResource)(nil)
	_ resource.ResourceWithImportState = (*servicePrincipalResource)(nil)
)

type servicePrincipalModel struct {
	ID                 types.String `tfsdk:"id"`
	TenantID           types.String `tfsdk:"tenant_id"`
	DisplayName        types.String `tfsdk:"display_name"`
	CredentialKind     types.String `tfsdk:"credential_kind"`
	Enabled            types.Bool   `tfsdk:"enabled"`
	AllowIAMManagement types.Bool   `tfsdk:"allow_iam_management"`
	Subject            types.String `tfsdk:"subject"`
	CanonicalID        types.String `tfsdk:"canonical_id"`
	CreatedAt          types.String `tfsdk:"created_at"`
}

func (r *servicePrincipalResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "hostport_service_principal"
}

func (r *servicePrincipalResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = rschema.Schema{
		Description: "A machine Service Principal for CI/CD, Terraform, and automation (supports keyless RFC 8693 OIDC WIF).",
		Attributes: map[string]rschema.Attribute{
			"id":           rschema.StringAttribute{Computed: true, Description: "Service principal client ID.", PlanModifiers: keep},
			"tenant_id":    rschema.StringAttribute{Required: true, Description: "Owning tenant ID.", PlanModifiers: replace},
			"display_name": rschema.StringAttribute{Required: true, Description: "Human-readable name.", PlanModifiers: replace},
			"credential_kind": rschema.StringAttribute{Optional: true, Computed: true,
				Description:   "Credential kind: attested, client_secret, or federated_oidc.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()}},
			"enabled": rschema.BoolAttribute{Optional: true, Computed: true, Description: "Whether the service principal may authenticate.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}},
			"allow_iam_management": rschema.BoolAttribute{Optional: true, Computed: true,
				Description:   "Opt-in gate allowing this service principal to call /v1/iam/* (requires human Owner step-up to enable).",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}},
			"subject":      rschema.StringAttribute{Computed: true, Description: "JWT subject (spn_<id>).", PlanModifiers: keep},
			"canonical_id": rschema.StringAttribute{Computed: true, Description: "Canonical IAM URI (iam://sp/<id>).", PlanModifiers: keep},
			"created_at":   rschema.StringAttribute{Computed: true, Description: "Creation timestamp.", PlanModifiers: keep},
		},
	}
}

func (r *servicePrincipalResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*Client); ok {
		r.client = c
	}
}

func spModelFromDTO(dto *servicePrincipalDTO) servicePrincipalModel {
	return servicePrincipalModel{
		ID:                 types.StringValue(dto.ID),
		TenantID:           types.StringValue(dto.TenantID),
		DisplayName:        types.StringValue(dto.DisplayName),
		CredentialKind:     types.StringValue(dto.CredentialKind),
		Enabled:            types.BoolValue(dto.Enabled),
		AllowIAMManagement: types.BoolValue(dto.AllowIamManagement),
		Subject:            types.StringValue(dto.Subject),
		CanonicalID:        types.StringValue(dto.CanonicalID),
		CreatedAt:          types.StringValue(dto.CreatedAt),
	}
}

func (r *servicePrincipalResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan servicePrincipalModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	kind := "attested"
	if !plan.CredentialKind.IsNull() && !plan.CredentialKind.IsUnknown() && plan.CredentialKind.ValueString() != "" {
		kind = plan.CredentialKind.ValueString()
	}
	created, err := r.client.createServicePrincipal(ctx, map[string]any{
		"tenantId":       plan.TenantID.ValueString(),
		"displayName":    plan.DisplayName.ValueString(),
		"credentialKind": kind,
	})
	if err != nil {
		resp.Diagnostics.AddError("Creating service principal "+plan.DisplayName.ValueString(), err.Error())
		return
	}
	if !plan.Enabled.IsNull() && !plan.Enabled.IsUnknown() && !plan.Enabled.ValueBool() && created.Enabled {
		if err := r.client.setServicePrincipalEnabled(ctx, created.ID, false); err != nil {
			resp.Diagnostics.AddError("Disabling newly created service principal", err.Error())
			return
		}
		created.Enabled = false
	}
	if !plan.AllowIAMManagement.IsNull() && !plan.AllowIAMManagement.IsUnknown() && plan.AllowIAMManagement.ValueBool() && !created.AllowIamManagement {
		updated, err := r.client.setServicePrincipalIAMManagement(ctx, created.ID, true)
		if err != nil {
			resp.Diagnostics.AddError("Enabling IAM management on service principal", err.Error())
			return
		}
		created = updated
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, spModelFromDTO(created))...)
}

func (r *servicePrincipalResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state servicePrincipalModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	sp, err := r.client.getServicePrincipal(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading service principal "+state.ID.ValueString(), err.Error())
		return
	}
	if sp == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, spModelFromDTO(sp))...)
}

func (r *servicePrincipalResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state servicePrincipalModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	if !plan.Enabled.IsNull() && !plan.Enabled.IsUnknown() && plan.Enabled.ValueBool() != state.Enabled.ValueBool() {
		if err := r.client.setServicePrincipalEnabled(ctx, state.ID.ValueString(), plan.Enabled.ValueBool()); err != nil {
			resp.Diagnostics.AddError("Updating service principal enabled state", err.Error())
			return
		}
	}
	if !plan.AllowIAMManagement.IsNull() && !plan.AllowIAMManagement.IsUnknown() && plan.AllowIAMManagement.ValueBool() != state.AllowIAMManagement.ValueBool() {
		if _, err := r.client.setServicePrincipalIAMManagement(ctx, state.ID.ValueString(), plan.AllowIAMManagement.ValueBool()); err != nil {
			resp.Diagnostics.AddError("Updating service principal IAM management flag", err.Error())
			return
		}
	}
	sp, err := r.client.getServicePrincipal(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Refreshing service principal "+state.ID.ValueString(), err.Error())
		return
	}
	if sp == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, spModelFromDTO(sp))...)
}

func (r *servicePrincipalResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state servicePrincipalModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	if err := r.client.deleteServicePrincipal(ctx, state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Deleting service principal "+state.ID.ValueString(), err.Error())
	}
}

func (r *servicePrincipalResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// ============================================================================
// 4. hostport_service_principal_federated_credential
// ============================================================================

type servicePrincipalFederatedCredentialResource struct{ client *Client }

var (
	_ resource.ResourceWithConfigure   = (*servicePrincipalFederatedCredentialResource)(nil)
	_ resource.ResourceWithImportState = (*servicePrincipalFederatedCredentialResource)(nil)
)

type federatedCredentialModel struct {
	ID                 types.String `tfsdk:"id"`
	ServicePrincipalID types.String `tfsdk:"service_principal_id"`
	Name               types.String `tfsdk:"name"`
	ProviderType       types.String `tfsdk:"provider_type"`
	Issuer             types.String `tfsdk:"issuer"`
	Audience           types.String `tfsdk:"audience"`
	Claims             types.Map    `tfsdk:"claims"`
	Enabled            types.Bool   `tfsdk:"enabled"`
	CreatedAt          types.String `tfsdk:"created_at"`
}

func (r *servicePrincipalFederatedCredentialResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "hostport_service_principal_federated_credential"
}

func (r *servicePrincipalFederatedCredentialResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = rschema.Schema{
		Description: "An external OIDC Workload Identity Federation trust rule on a Service Principal (RFC 8693).",
		Attributes: map[string]rschema.Attribute{
			"id":                   rschema.StringAttribute{Computed: true, Description: "Federated credential ID.", PlanModifiers: keep},
			"service_principal_id": rschema.StringAttribute{Required: true, Description: "Target service principal ID.", PlanModifiers: replace},
			"name":                 rschema.StringAttribute{Required: true, Description: "Rule name."},
			"provider_type": rschema.StringAttribute{Required: true,
				Description:   "OIDC provider preset: github_actions, gitlab_ci, terraform_cloud, or generic_oidc.",
				PlanModifiers: replace},
			"issuer":   rschema.StringAttribute{Optional: true, Computed: true, Description: "HTTPS OIDC issuer URL (optional for presets).", PlanModifiers: keep},
			"audience": rschema.StringAttribute{Required: true, Description: "Expected OIDC JWT audience."},
			"claims": rschema.MapAttribute{Required: true, ElementType: types.StringType,
				Description: "Required identity-anchoring OIDC claim matchers (e.g. repository, job_workflow_ref, sub)."},
			"enabled": rschema.BoolAttribute{Optional: true, Computed: true, Description: "Whether this rule is active.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}},
			"created_at": rschema.StringAttribute{Computed: true, Description: "Creation timestamp.", PlanModifiers: keep},
		},
	}
}

func (r *servicePrincipalFederatedCredentialResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*Client); ok {
		r.client = c
	}
}

func fedCredModelFromDTO(ctx context.Context, dto *federatedCredentialDTO, diags *diag.Diagnostics) federatedCredentialModel {
	return federatedCredentialModel{
		ID:                 types.StringValue(dto.ID),
		ServicePrincipalID: types.StringValue(dto.ServicePrincipalID),
		Name:               types.StringValue(dto.Name),
		ProviderType:       types.StringValue(dto.Provider),
		Issuer:             types.StringValue(dto.Issuer),
		Audience:           types.StringValue(dto.Audience),
		Claims:             stringMapValue(ctx, dto.Claims, diags),
		Enabled:            types.BoolValue(dto.Enabled),
		CreatedAt:          types.StringValue(dto.CreatedAt),
	}
}

func (r *servicePrincipalFederatedCredentialResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan federatedCredentialModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	claims := readStringMap(ctx, plan.Claims, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	enabled := true
	if !plan.Enabled.IsNull() && !plan.Enabled.IsUnknown() {
		enabled = plan.Enabled.ValueBool()
	}
	body := map[string]any{
		"name":     plan.Name.ValueString(),
		"provider": plan.ProviderType.ValueString(),
		"audience": plan.Audience.ValueString(),
		"claims":   claims,
		"enabled":  enabled,
	}
	if !plan.Issuer.IsNull() && !plan.Issuer.IsUnknown() && plan.Issuer.ValueString() != "" {
		body["issuer"] = plan.Issuer.ValueString()
	}
	created, err := r.client.createFederatedCredential(ctx, plan.ServicePrincipalID.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Creating federated credential "+plan.Name.ValueString(), err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, fedCredModelFromDTO(ctx, created, &resp.Diagnostics))...)
}

func (r *servicePrincipalFederatedCredentialResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state federatedCredentialModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	creds, err := r.client.listFederatedCredentials(ctx, state.ServicePrincipalID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading federated credential "+state.ID.ValueString(), err.Error())
		return
	}
	for i := range creds {
		if creds[i].ID == state.ID.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, fedCredModelFromDTO(ctx, &creds[i], &resp.Diagnostics))...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *servicePrincipalFederatedCredentialResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state federatedCredentialModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	claims := readStringMap(ctx, plan.Claims, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{
		"name":     plan.Name.ValueString(),
		"audience": plan.Audience.ValueString(),
		"claims":   claims,
	}
	if !plan.Issuer.IsNull() && !plan.Issuer.IsUnknown() {
		body["issuer"] = plan.Issuer.ValueString()
	}
	if !plan.Enabled.IsNull() && !plan.Enabled.IsUnknown() {
		body["enabled"] = plan.Enabled.ValueBool()
	}
	updated, err := r.client.updateFederatedCredential(ctx, state.ServicePrincipalID.ValueString(), state.ID.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Updating federated credential "+state.ID.ValueString(), err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, fedCredModelFromDTO(ctx, updated, &resp.Diagnostics))...)
}

func (r *servicePrincipalFederatedCredentialResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state federatedCredentialModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	if err := r.client.deleteFederatedCredential(ctx, state.ServicePrincipalID.ValueString(), state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Deleting federated credential "+state.ID.ValueString(), err.Error())
	}
}

func (r *servicePrincipalFederatedCredentialResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected <service_principal_id>/<credential_id>, got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("service_principal_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}

// ============================================================================
// 5. hostport_sso_connection
// ============================================================================

type ssoConnectionResource struct{ client *Client }

var (
	_ resource.ResourceWithConfigure   = (*ssoConnectionResource)(nil)
	_ resource.ResourceWithImportState = (*ssoConnectionResource)(nil)
)

type ssoConnectionModel struct {
	ID              types.String `tfsdk:"id"`
	TenantID        types.String `tfsdk:"tenant_id"`
	DisplayName     types.String `tfsdk:"display_name"`
	Protocol        types.String `tfsdk:"protocol"`
	ProtocolConfig  types.Map    `tfsdk:"protocol_config"`
	AllowedDomains  types.List   `tfsdk:"allowed_domains"`
	VerifiedDomains types.List   `tfsdk:"verified_domains"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	CanonicalID     types.String `tfsdk:"canonical_id"`
}

func (r *ssoConnectionResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "hostport_sso_connection"
}

func (r *ssoConnectionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = rschema.Schema{
		Description: "An Enterprise SAML 2.0, OIDC, or SCIM 2.0 federation connection on a tenant.",
		Attributes: map[string]rschema.Attribute{
			"id":           rschema.StringAttribute{Computed: true, Description: "SSO connection ID.", PlanModifiers: keep},
			"tenant_id":    rschema.StringAttribute{Required: true, Description: "Owning tenant ID.", PlanModifiers: replace},
			"display_name": rschema.StringAttribute{Required: true, Description: "Display name shown on login discovery."},
			"protocol":     rschema.StringAttribute{Required: true, Description: "Federation protocol: oidc, saml, or scim.", PlanModifiers: replace},
			"protocol_config": rschema.MapAttribute{Optional: true, Computed: true, Sensitive: true, ElementType: types.StringType,
				Description: "Protocol-specific configuration key/value pairs (issuer, client_id, client_secret, metadata URL, etc.)."},
			"allowed_domains": rschema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType,
				Description:   "Email domains permitted to authenticate via this connection.",
				PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()}},
			"verified_domains": rschema.ListAttribute{Computed: true, ElementType: types.StringType,
				Description: "Subset of allowed_domains with verified DNS TXT ownership proof."},
			"enabled": rschema.BoolAttribute{Optional: true, Computed: true, Description: "Whether this connection is enabled.",
				PlanModifiers: []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}},
			"canonical_id": rschema.StringAttribute{Computed: true, Description: "Canonical IAM URI (iam://idp/<id>).", PlanModifiers: keep},
		},
	}
}

func (r *ssoConnectionResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*Client); ok {
		r.client = c
	}
}

func ssoModelFromDTO(ctx context.Context, tenantID string, dto *ssoConnectionDTO, diags *diag.Diagnostics) ssoConnectionModel {
	return ssoConnectionModel{
		ID:              types.StringValue(dto.ID),
		TenantID:        types.StringValue(tenantID),
		DisplayName:     types.StringValue(dto.DisplayName),
		Protocol:        types.StringValue(dto.Protocol),
		ProtocolConfig:  stringMapValue(ctx, dto.ProtocolConfig, diags),
		AllowedDomains:  stringListValue(ctx, dto.AllowedDomains, diags),
		VerifiedDomains: stringListValue(ctx, dto.VerifiedDomains, diags),
		Enabled:         types.BoolValue(dto.Enabled),
		CanonicalID:     types.StringValue(dto.CanonicalID),
	}
}

func (r *ssoConnectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ssoConnectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	cfg := readStringMap(ctx, plan.ProtocolConfig, &resp.Diagnostics)
	domains := readStringList(ctx, plan.AllowedDomains, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	body := map[string]any{
		"displayName":    plan.DisplayName.ValueString(),
		"protocol":       plan.Protocol.ValueString(),
		"contextKind":    "tenant",
		"contextId":      plan.TenantID.ValueString(),
		"protocolConfig": cfg,
		"allowedDomains": domains,
	}
	if !plan.Enabled.IsNull() && !plan.Enabled.IsUnknown() {
		body["enabled"] = plan.Enabled.ValueBool()
	}
	created, err := r.client.createSSOConnection(ctx, plan.TenantID.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Creating SSO connection "+plan.DisplayName.ValueString(), err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, ssoModelFromDTO(ctx, plan.TenantID.ValueString(), created, &resp.Diagnostics))...)
}

func (r *ssoConnectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ssoConnectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	conns, err := r.client.listSSOConnections(ctx, state.TenantID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading SSO connection "+state.ID.ValueString(), err.Error())
		return
	}
	for i := range conns {
		if conns[i].ID == state.ID.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, ssoModelFromDTO(ctx, state.TenantID.ValueString(), &conns[i], &resp.Diagnostics))...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *ssoConnectionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ssoConnectionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	cfg := readStringMap(ctx, plan.ProtocolConfig, &resp.Diagnostics)
	domains := readStringList(ctx, plan.AllowedDomains, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	updated, err := r.client.updateSSOConnection(ctx, state.TenantID.ValueString(), state.ID.ValueString(), map[string]any{
		"displayName":    plan.DisplayName.ValueString(),
		"protocol":       plan.Protocol.ValueString(),
		"contextKind":    "tenant",
		"contextId":      state.TenantID.ValueString(),
		"protocolConfig": cfg,
		"allowedDomains": domains,
	})
	if err != nil {
		resp.Diagnostics.AddError("Updating SSO connection "+state.ID.ValueString(), err.Error())
		return
	}
	if !plan.Enabled.IsNull() && !plan.Enabled.IsUnknown() && plan.Enabled.ValueBool() != updated.Enabled {
		updated, err = r.client.setSSOConnectionEnabled(ctx, state.TenantID.ValueString(), state.ID.ValueString(), plan.Enabled.ValueBool())
		if err != nil {
			resp.Diagnostics.AddError("Updating SSO connection enabled state", err.Error())
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, ssoModelFromDTO(ctx, state.TenantID.ValueString(), updated, &resp.Diagnostics))...)
}

func (r *ssoConnectionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ssoConnectionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	if err := r.client.deleteSSOConnection(ctx, state.TenantID.ValueString(), state.ID.ValueString()); err != nil {
		resp.Diagnostics.AddError("Deleting SSO connection "+state.ID.ValueString(), err.Error())
	}
}

func (r *ssoConnectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	parts := strings.SplitN(req.ID, "/", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		resp.Diagnostics.AddError("Invalid import ID",
			fmt.Sprintf("Expected <tenant_id>/<connection_id>, got %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tenant_id"), parts[0])...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), parts[1])...)
}

// ============================================================================
// 6. hostport_tenant_security_policy
// ============================================================================

type tenantSecurityPolicyResource struct{ client *Client }

var (
	_ resource.ResourceWithConfigure   = (*tenantSecurityPolicyResource)(nil)
	_ resource.ResourceWithImportState = (*tenantSecurityPolicyResource)(nil)
)

type tenantSecurityPolicyModel struct {
	ID                           types.String  `tfsdk:"id"`
	TenantID                     types.String  `tfsdk:"tenant_id"`
	EnterpriseID                 types.String  `tfsdk:"enterprise_id"`
	RequireMFA                   types.Bool    `tfsdk:"require_mfa"`
	MFAGracePeriodDays           types.Int64   `tfsdk:"mfa_grace_period_days"`
	MFAStrength                  types.String  `tfsdk:"mfa_strength"`
	SessionIdleTimeoutMinutes    types.Int64   `tfsdk:"session_idle_timeout_minutes"`
	SessionAbsoluteLifetimeHours types.Int64   `tfsdk:"session_absolute_lifetime_hours"`
	AllowedCIDRs                 types.List    `tfsdk:"allowed_cidrs"`
	PATMaxTTLDays                types.Int64   `tfsdk:"pat_max_ttl_days"`
	AllowMCPAIClients            types.Bool    `tfsdk:"allow_mcp_ai_clients"`
	MaxAIMonthlySpendCap         types.Float64 `tfsdk:"max_ai_monthly_spend_cap"`
	ConfirmExcludeCurrentIP      types.Bool    `tfsdk:"confirm_exclude_current_ip"`
	LockedFields                 types.List    `tfsdk:"locked_fields"`
}

func (r *tenantSecurityPolicyResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "hostport_tenant_security_policy"
}

func (r *tenantSecurityPolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keepStr := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	keepBool := []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}
	keepInt := []planmodifier.Int64{int64planmodifier.UseStateForUnknown()}
	resp.Schema = rschema.Schema{
		Description: "Security guardrails for a Hostport tenant (MFA, session timeouts, CIDR allowlist, PAT max TTL, and MCP AI controls).",
		Attributes: map[string]rschema.Attribute{
			"id":            rschema.StringAttribute{Computed: true, Description: "Policy ID (matches tenant_id).", PlanModifiers: keepStr},
			"tenant_id":     rschema.StringAttribute{Required: true, Description: "Target tenant ID.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"enterprise_id": rschema.StringAttribute{Computed: true, Description: "Parent Enterprise ID if inherited.", PlanModifiers: keepStr},
			"require_mfa":   rschema.BoolAttribute{Optional: true, Computed: true, Description: "Require MFA for tenant members.", PlanModifiers: keepBool},
			"mfa_grace_period_days": rschema.Int64Attribute{Optional: true, Computed: true,
				Description: "MFA enrollment grace period in days (0–30).", PlanModifiers: keepInt},
			"mfa_strength": rschema.StringAttribute{Optional: true, Computed: true,
				Description: "MFA strength: any, phishing_resistant_preferred, or phishing_resistant_only.", PlanModifiers: keepStr},
			"session_idle_timeout_minutes": rschema.Int64Attribute{Optional: true, Computed: true,
				Description: "Session idle timeout in minutes (15–10080).", PlanModifiers: keepInt},
			"session_absolute_lifetime_hours": rschema.Int64Attribute{Optional: true, Computed: true,
				Description: "Session absolute lifetime in hours (1–720).", PlanModifiers: keepInt},
			"allowed_cidrs": rschema.ListAttribute{Optional: true, Computed: true, ElementType: types.StringType,
				Description: "Optional IPv4/IPv6 CIDR allowlist.", PlanModifiers: []planmodifier.List{listplanmodifier.UseStateForUnknown()}},
			"pat_max_ttl_days": rschema.Int64Attribute{Optional: true, Computed: true,
				Description: "Maximum personal access token lifetime in days (1–365).", PlanModifiers: keepInt},
			"allow_mcp_ai_clients": rschema.BoolAttribute{Optional: true, Computed: true,
				Description: "Whether hosted MCP AI assistant clients are permitted.", PlanModifiers: keepBool},
			"max_ai_monthly_spend_cap": rschema.Float64Attribute{Optional: true,
				Description: "Optional monthly AI spend cap in tenant billing currency."},
			"confirm_exclude_current_ip": rschema.BoolAttribute{Optional: true,
				Description: "Explicitly confirm saving an allowed_cidrs list that excludes the caller's IP."},
			"locked_fields": rschema.ListAttribute{Computed: true, ElementType: types.StringType,
				Description: "Policy fields locked read-only by the parent Enterprise."},
		},
	}
}

func (r *tenantSecurityPolicyResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*Client); ok {
		r.client = c
	}
}

func policyModelFromDTO(ctx context.Context, dto *tenantSecurityPolicyDTO, confirmExclude types.Bool, diags *diag.Diagnostics) tenantSecurityPolicyModel {
	eff := dto.Effective
	var maxCap types.Float64
	if eff.MaxAIMonthlySpendCap != nil {
		maxCap = types.Float64Value(*eff.MaxAIMonthlySpendCap)
	} else {
		maxCap = types.Float64Null()
	}
	return tenantSecurityPolicyModel{
		ID:                           types.StringValue(dto.TenantID),
		TenantID:                     types.StringValue(dto.TenantID),
		EnterpriseID:                 types.StringPointerValue(dto.EnterpriseID),
		RequireMFA:                   types.BoolValue(eff.RequireMFA),
		MFAGracePeriodDays:           types.Int64Value(eff.MFAGracePeriodDays),
		MFAStrength:                  types.StringValue(eff.MFAStrength),
		SessionIdleTimeoutMinutes:    types.Int64Value(eff.SessionIdleTimeoutMinutes),
		SessionAbsoluteLifetimeHours: types.Int64Value(eff.SessionAbsoluteLifetimeHours),
		AllowedCIDRs:                 stringListValue(ctx, eff.AllowedCIDRs, diags),
		PATMaxTTLDays:                types.Int64Value(eff.PATMaxTTLDays),
		AllowMCPAIClients:            types.BoolValue(eff.AllowMCPAIClients),
		MaxAIMonthlySpendCap:         maxCap,
		ConfirmExcludeCurrentIP:      confirmExclude,
		LockedFields:                 stringListValue(ctx, dto.LockedFields, diags),
	}
}

func (m tenantSecurityPolicyModel) requestBody(ctx context.Context, diags *diag.Diagnostics) map[string]any {
	requireMFA := false
	if !m.RequireMFA.IsNull() && !m.RequireMFA.IsUnknown() {
		requireMFA = m.RequireMFA.ValueBool()
	}
	grace := int64(7)
	if !m.MFAGracePeriodDays.IsNull() && !m.MFAGracePeriodDays.IsUnknown() {
		grace = m.MFAGracePeriodDays.ValueInt64()
	}
	strength := "any"
	if !m.MFAStrength.IsNull() && !m.MFAStrength.IsUnknown() && m.MFAStrength.ValueString() != "" {
		strength = m.MFAStrength.ValueString()
	}
	idle := int64(480)
	if !m.SessionIdleTimeoutMinutes.IsNull() && !m.SessionIdleTimeoutMinutes.IsUnknown() {
		idle = m.SessionIdleTimeoutMinutes.ValueInt64()
	}
	abs := int64(168)
	if !m.SessionAbsoluteLifetimeHours.IsNull() && !m.SessionAbsoluteLifetimeHours.IsUnknown() {
		abs = m.SessionAbsoluteLifetimeHours.ValueInt64()
	}
	patMax := int64(90)
	if !m.PATMaxTTLDays.IsNull() && !m.PATMaxTTLDays.IsUnknown() {
		patMax = m.PATMaxTTLDays.ValueInt64()
	}
	allowMCP := true
	if !m.AllowMCPAIClients.IsNull() && !m.AllowMCPAIClients.IsUnknown() {
		allowMCP = m.AllowMCPAIClients.ValueBool()
	}
	cidrs := readStringList(ctx, m.AllowedCIDRs, diags)
	body := map[string]any{
		"requireMfa":                   requireMFA,
		"mfaGracePeriodDays":           grace,
		"mfaStrength":                  strength,
		"sessionIdleTimeoutMinutes":    idle,
		"sessionAbsoluteLifetimeHours": abs,
		"allowedCidrs":                 cidrs,
		"patMaxTtlDays":                patMax,
		"allowMcpAiClients":            allowMCP,
		"confirmExcludeCurrentIp":      !m.ConfirmExcludeCurrentIP.IsNull() && !m.ConfirmExcludeCurrentIP.IsUnknown() && m.ConfirmExcludeCurrentIP.ValueBool(),
	}
	if !m.MaxAIMonthlySpendCap.IsNull() && !m.MaxAIMonthlySpendCap.IsUnknown() {
		body["maxAiMonthlySpendCap"] = m.MaxAIMonthlySpendCap.ValueFloat64()
	}
	return body
}

func (r *tenantSecurityPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan tenantSecurityPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	body := plan.requestBody(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	saved, err := r.client.updateTenantSecurityPolicy(ctx, plan.TenantID.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Setting tenant security policy", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, policyModelFromDTO(ctx, saved, plan.ConfirmExcludeCurrentIP, &resp.Diagnostics))...)
}

func (r *tenantSecurityPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state tenantSecurityPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	tenantID := state.TenantID.ValueString()
	if tenantID == "" {
		tenantID = state.ID.ValueString()
	}
	policy, err := r.client.getTenantSecurityPolicy(ctx, tenantID)
	if err != nil {
		resp.Diagnostics.AddError("Reading tenant security policy "+tenantID, err.Error())
		return
	}
	if policy == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, policyModelFromDTO(ctx, policy, state.ConfirmExcludeCurrentIP, &resp.Diagnostics))...)
}

func (r *tenantSecurityPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan tenantSecurityPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	body := plan.requestBody(ctx, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	saved, err := r.client.updateTenantSecurityPolicy(ctx, plan.TenantID.ValueString(), body)
	if err != nil {
		resp.Diagnostics.AddError("Updating tenant security policy", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, policyModelFromDTO(ctx, saved, plan.ConfirmExcludeCurrentIP, &resp.Diagnostics))...)
}

func (r *tenantSecurityPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state tenantSecurityPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	defaults := map[string]any{
		"requireMfa":                   false,
		"mfaGracePeriodDays":           7,
		"mfaStrength":                  "any",
		"sessionIdleTimeoutMinutes":    480,
		"sessionAbsoluteLifetimeHours": 168,
		"allowedCidrs":                 []string{},
		"patMaxTtlDays":                90,
		"allowMcpAiClients":            true,
		"maxAiMonthlySpendCap":         nil,
	}
	if _, err := r.client.updateTenantSecurityPolicy(ctx, state.TenantID.ValueString(), defaults); err != nil {
		resp.Diagnostics.AddError("Resetting tenant security policy to defaults", err.Error())
	}
}

func (r *tenantSecurityPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("tenant_id"), req.ID)...)
}

// Keep unused attr import clean if needed by future extensions.
var _ attr.Type = types.StringType
