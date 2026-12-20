package provider

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ============================================================================
// 1. data "hostport_iam_role"
// ============================================================================

type iamRoleDataSource struct{ client *Client }

var _ datasource.DataSourceWithConfigure = (*iamRoleDataSource)(nil)

func (d *iamRoleDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "hostport_iam_role"
}

func (d *iamRoleDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		Description: "Reads an existing built-in or custom Hostport IAM role by name.",
		Attributes: map[string]dschema.Attribute{
			"id":          dschema.StringAttribute{Computed: true, Description: "Role name."},
			"name":        dschema.StringAttribute{Required: true, Description: "Role name to look up."},
			"description": dschema.StringAttribute{Computed: true, Description: "Role description."},
			"permissions": dschema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Permission verbs granted by this role."},
			"built_in":    dschema.BoolAttribute{Computed: true, Description: "Whether this role is platform built-in."},
		},
	}
}

func (d *iamRoleDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*Client); ok {
		d.client = c
	}
}

func (d *iamRoleDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg iamRoleModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || d.client == nil {
		return
	}
	roles, err := d.client.listIAMRoles(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading IAM roles", err.Error())
		return
	}
	for i := range roles {
		if roles[i].Name == cfg.Name.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, roleModelFromDTO(ctx, &roles[i], &resp.Diagnostics))...)
			return
		}
	}
	resp.Diagnostics.AddError("IAM role not found", "No IAM role named "+cfg.Name.ValueString()+" exists in the active tenant.")
}

// ============================================================================
// 2. data "hostport_iam_role_binding"
// ============================================================================

type iamRoleBindingDataSource struct{ client *Client }

var _ datasource.DataSourceWithConfigure = (*iamRoleBindingDataSource)(nil)

func (d *iamRoleBindingDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "hostport_iam_role_binding"
}

func (d *iamRoleBindingDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		Description: "Reads an existing Hostport IAM role binding by ID.",
		Attributes: map[string]dschema.Attribute{
			"id":           dschema.StringAttribute{Required: true, Description: "Role binding ID."},
			"subject":      dschema.StringAttribute{Computed: true, Description: "Principal subject."},
			"subject_kind": dschema.StringAttribute{Computed: true, Description: "Principal kind."},
			"tenant_id":    dschema.StringAttribute{Computed: true, Description: "Owning tenant ID."},
			"role":         dschema.StringAttribute{Computed: true, Description: "Bound role name."},
			"scope_kind":   dschema.StringAttribute{Computed: true, Description: "Scope kind."},
			"scope_id":     dschema.StringAttribute{Computed: true, Description: "Target scope node ID."},
			"condition_id": dschema.StringAttribute{Computed: true, Description: "Optional ABAC condition ID."},
			"effect":       dschema.StringAttribute{Computed: true, Description: "Binding effect (allow or deny)."},
			"expires_at":   dschema.StringAttribute{Computed: true, Description: "Optional UTC expiration timestamp."},
			"source":       dschema.StringAttribute{Computed: true, Description: "Binding provenance."},
		},
	}
}

func (d *iamRoleBindingDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*Client); ok {
		d.client = c
	}
}

func (d *iamRoleBindingDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg iamRoleBindingModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || d.client == nil {
		return
	}
	bindings, err := d.client.listIAMRoleBindings(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Reading IAM role bindings", err.Error())
		return
	}
	for i := range bindings {
		if bindings[i].ID == cfg.ID.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, bindingModelFromDTO(&bindings[i]))...)
			return
		}
	}
	resp.Diagnostics.AddError("IAM role binding not found", "No role binding with ID "+cfg.ID.ValueString()+" was found.")
}

// ============================================================================
// 3. data "hostport_service_principal"
// ============================================================================

type servicePrincipalDataSource struct{ client *Client }

var _ datasource.DataSourceWithConfigure = (*servicePrincipalDataSource)(nil)

func (d *servicePrincipalDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "hostport_service_principal"
}

func (d *servicePrincipalDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		Description: "Reads an existing Hostport Service Principal by ID.",
		Attributes: map[string]dschema.Attribute{
			"id":                   dschema.StringAttribute{Required: true, Description: "Service principal ID."},
			"tenant_id":            dschema.StringAttribute{Computed: true, Description: "Owning tenant ID."},
			"display_name":         dschema.StringAttribute{Computed: true, Description: "Display name."},
			"credential_kind":      dschema.StringAttribute{Computed: true, Description: "Credential kind."},
			"enabled":              dschema.BoolAttribute{Computed: true, Description: "Whether enabled."},
			"allow_iam_management": dschema.BoolAttribute{Computed: true, Description: "Whether /v1/iam/* management is enabled."},
			"subject":              dschema.StringAttribute{Computed: true, Description: "JWT subject (spn_<id>)."},
			"canonical_id":         dschema.StringAttribute{Computed: true, Description: "Canonical IAM URI."},
			"created_at":           dschema.StringAttribute{Computed: true, Description: "Creation timestamp."},
		},
	}
}

func (d *servicePrincipalDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*Client); ok {
		d.client = c
	}
}

func (d *servicePrincipalDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg servicePrincipalModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || d.client == nil {
		return
	}
	sp, err := d.client.getServicePrincipal(ctx, cfg.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading service principal "+cfg.ID.ValueString(), err.Error())
		return
	}
	if sp == nil {
		resp.Diagnostics.AddError("Service principal not found", "No service principal with ID "+cfg.ID.ValueString()+" was found.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, spModelFromDTO(sp))...)
}

// ============================================================================
// 4. data "hostport_service_principal_federated_credential"
// ============================================================================

type servicePrincipalFederatedCredentialDataSource struct{ client *Client }

var _ datasource.DataSourceWithConfigure = (*servicePrincipalFederatedCredentialDataSource)(nil)

func (d *servicePrincipalFederatedCredentialDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "hostport_service_principal_federated_credential"
}

func (d *servicePrincipalFederatedCredentialDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		Description: "Reads an existing OIDC federated credential rule on a Hostport Service Principal.",
		Attributes: map[string]dschema.Attribute{
			"id":                   dschema.StringAttribute{Required: true, Description: "Federated credential ID."},
			"service_principal_id": dschema.StringAttribute{Required: true, Description: "Parent service principal ID."},
			"name":                 dschema.StringAttribute{Computed: true, Description: "Rule name."},
			"provider_type":        dschema.StringAttribute{Computed: true, Description: "OIDC provider preset."},
			"issuer":               dschema.StringAttribute{Computed: true, Description: "OIDC issuer URL."},
			"audience":             dschema.StringAttribute{Computed: true, Description: "Expected JWT audience."},
			"claims":               dschema.MapAttribute{Computed: true, ElementType: types.StringType, Description: "Required OIDC claim matchers."},
			"enabled":              dschema.BoolAttribute{Computed: true, Description: "Whether enabled."},
			"created_at":           dschema.StringAttribute{Computed: true, Description: "Creation timestamp."},
		},
	}
}

func (d *servicePrincipalFederatedCredentialDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*Client); ok {
		d.client = c
	}
}

func (d *servicePrincipalFederatedCredentialDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg federatedCredentialModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || d.client == nil {
		return
	}
	creds, err := d.client.listFederatedCredentials(ctx, cfg.ServicePrincipalID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading federated credentials", err.Error())
		return
	}
	for i := range creds {
		if creds[i].ID == cfg.ID.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, fedCredModelFromDTO(ctx, &creds[i], &resp.Diagnostics))...)
			return
		}
	}
	resp.Diagnostics.AddError("Federated credential not found", "No federated credential with ID "+cfg.ID.ValueString()+" was found.")
}

// ============================================================================
// 5. data "hostport_sso_connection"
// ============================================================================

type ssoConnectionDataSource struct{ client *Client }

var _ datasource.DataSourceWithConfigure = (*ssoConnectionDataSource)(nil)

func (d *ssoConnectionDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "hostport_sso_connection"
}

func (d *ssoConnectionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		Description: "Reads an existing tenant SSO/SCIM federation connection.",
		Attributes: map[string]dschema.Attribute{
			"id":               dschema.StringAttribute{Required: true, Description: "SSO connection ID."},
			"tenant_id":        dschema.StringAttribute{Required: true, Description: "Owning tenant ID."},
			"display_name":     dschema.StringAttribute{Computed: true, Description: "Display name."},
			"protocol":         dschema.StringAttribute{Computed: true, Description: "Protocol (oidc, saml, scim)."},
			"protocol_config":  dschema.MapAttribute{Computed: true, Sensitive: true, ElementType: types.StringType, Description: "Protocol configuration."},
			"allowed_domains":  dschema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Allowed email domains."},
			"verified_domains": dschema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Verified email domains."},
			"enabled":          dschema.BoolAttribute{Computed: true, Description: "Whether enabled."},
			"canonical_id":     dschema.StringAttribute{Computed: true, Description: "Canonical IAM URI."},
		},
	}
}

func (d *ssoConnectionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*Client); ok {
		d.client = c
	}
}

func (d *ssoConnectionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg ssoConnectionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || d.client == nil {
		return
	}
	conns, err := d.client.listSSOConnections(ctx, cfg.TenantID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading SSO connections", err.Error())
		return
	}
	for i := range conns {
		if conns[i].ID == cfg.ID.ValueString() {
			resp.Diagnostics.Append(resp.State.Set(ctx, ssoModelFromDTO(ctx, cfg.TenantID.ValueString(), &conns[i], &resp.Diagnostics))...)
			return
		}
	}
	resp.Diagnostics.AddError("SSO connection not found", "No SSO connection with ID "+cfg.ID.ValueString()+" was found.")
}

// ============================================================================
// 6. data "hostport_tenant_security_policy"
// ============================================================================

type tenantSecurityPolicyDataSource struct{ client *Client }

var _ datasource.DataSourceWithConfigure = (*tenantSecurityPolicyDataSource)(nil)

type tenantSecurityPolicyDataModel struct {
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
	LockedFields                 types.List    `tfsdk:"locked_fields"`
}

func (d *tenantSecurityPolicyDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "hostport_tenant_security_policy"
}

func (d *tenantSecurityPolicyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		Description: "Reads the effective security policy for a Hostport tenant.",
		Attributes: map[string]dschema.Attribute{
			"id":                              dschema.StringAttribute{Computed: true, Description: "Policy ID (tenant_id)."},
			"tenant_id":                       dschema.StringAttribute{Required: true, Description: "Target tenant ID."},
			"enterprise_id":                   dschema.StringAttribute{Computed: true, Description: "Parent Enterprise ID if linked."},
			"require_mfa":                     dschema.BoolAttribute{Computed: true, Description: "Whether MFA is required."},
			"mfa_grace_period_days":           dschema.Int64Attribute{Computed: true, Description: "MFA grace period in days."},
			"mfa_strength":                    dschema.StringAttribute{Computed: true, Description: "Required MFA strength."},
			"session_idle_timeout_minutes":    dschema.Int64Attribute{Computed: true, Description: "Session idle timeout in minutes."},
			"session_absolute_lifetime_hours": dschema.Int64Attribute{Computed: true, Description: "Session absolute lifetime in hours."},
			"allowed_cidrs":                   dschema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Allowed CIDR ranges."},
			"pat_max_ttl_days":                dschema.Int64Attribute{Computed: true, Description: "Maximum PAT TTL in days."},
			"allow_mcp_ai_clients":            dschema.BoolAttribute{Computed: true, Description: "Whether MCP AI clients are permitted."},
			"max_ai_monthly_spend_cap":        dschema.Float64Attribute{Computed: true, Description: "Monthly AI spend cap."},
			"locked_fields":                   dschema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "Fields locked by parent Enterprise."},
		},
	}
}

func (d *tenantSecurityPolicyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, _ *datasource.ConfigureResponse) {
	if c, ok := req.ProviderData.(*Client); ok {
		d.client = c
	}
}

func (d *tenantSecurityPolicyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var cfg tenantSecurityPolicyDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() || d.client == nil {
		return
	}
	policy, err := d.client.getTenantSecurityPolicy(ctx, cfg.TenantID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Reading tenant security policy "+cfg.TenantID.ValueString(), err.Error())
		return
	}
	if policy == nil {
		resp.Diagnostics.AddError("Tenant security policy not found", "No security policy for tenant "+cfg.TenantID.ValueString()+" was found.")
		return
	}
	full := policyModelFromDTO(ctx, policy, types.BoolNull(), &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, tenantSecurityPolicyDataModel{
		ID:                           full.ID,
		TenantID:                     full.TenantID,
		EnterpriseID:                 full.EnterpriseID,
		RequireMFA:                   full.RequireMFA,
		MFAGracePeriodDays:           full.MFAGracePeriodDays,
		MFAStrength:                  full.MFAStrength,
		SessionIdleTimeoutMinutes:    full.SessionIdleTimeoutMinutes,
		SessionAbsoluteLifetimeHours: full.SessionAbsoluteLifetimeHours,
		AllowedCIDRs:                 full.AllowedCIDRs,
		PATMaxTTLDays:                full.PATMaxTTLDays,
		AllowMCPAIClients:            full.AllowMCPAIClients,
		MaxAIMonthlySpendCap:         full.MaxAIMonthlySpendCap,
		LockedFields:                 full.LockedFields,
	})...)
}
