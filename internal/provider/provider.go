// Package provider is the Hostport provider: one resource per type the desired-state API carries, generated from its
// published schema (types_gen.go), and hostport_project.
package provider

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	pschema "github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// MinimumVersion is the oldest Terraform and OpenTofu that carry write-only attributes, which hold every secret.
const MinimumVersion = "1.11"

const defaultAPIURL = "https://api.hostport.net"

var ownerLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,47}$`)

type hostportProvider struct {
	version string
	// poll is how often a wait reads again; tests shorten it.
	poll time.Duration
}

// New returns the provider for providerserver.
func New(version string) func() fwprovider.Provider {
	return func() fwprovider.Provider { return &hostportProvider{version: version, poll: 5 * time.Second} }
}

func (p *hostportProvider) Metadata(_ context.Context, _ fwprovider.MetadataRequest, resp *fwprovider.MetadataResponse) {
	resp.TypeName = "hostport"
	resp.Version = p.version
}

func (p *hostportProvider) Schema(_ context.Context, _ fwprovider.SchemaRequest, resp *fwprovider.SchemaResponse) {
	resp.Schema = pschema.Schema{
		Description: "Hostport through its desired-state API. Needs Terraform or OpenTofu " + MinimumVersion + " or later.",
		Attributes: map[string]pschema.Attribute{
			"api_url": pschema.StringAttribute{Optional: true,
				Description: "The API's URL. Must be https; http is accepted only for a loopback address. Defaults to " +
					"HOSTPORT_API_URL, then " + defaultAPIURL + "."},
			"owner_label": pschema.StringAttribute{Optional: true,
				Description: "Resources this configuration creates or imports are owned by terraform/<owner_label>, and a " +
					"write to one owned by anything else is refused. Defaults to HOSTPORT_OWNER_LABEL, then default. " +
					"Give each configuration that manages the same project its own label."},
			"client_id": pschema.StringAttribute{Optional: true,
				Description: "The service principal's client id. Defaults to HOSTPORT_CLIENT_ID."},
			"client_secret": pschema.StringAttribute{Optional: true, Sensitive: true,
				Description: "The service principal's client secret (for client_credentials auth). Defaults to HOSTPORT_CLIENT_SECRET; prefer the " +
					"environment or keyless OIDC (use_oidc = true)."},
			"use_oidc": pschema.BoolAttribute{Optional: true,
				Description: "Authenticate via keyless RFC 8693 OIDC Workload Identity Federation instead of a client secret. " +
					"Defaults to HOSTPORT_USE_OIDC."},
			"oidc_token": pschema.StringAttribute{Optional: true, Sensitive: true,
				Description: "External OIDC JWT (subject_token) for RFC 8693 token exchange when use_oidc is true. " +
					"Defaults to HOSTPORT_OIDC_TOKEN, TFC_WORKLOAD_IDENTITY_TOKEN, or CI_JOB_JWT_V2."},
			"oidc_token_file": pschema.StringAttribute{Optional: true,
				Description: "Path to a file holding the external OIDC JWT when use_oidc is true. " +
					"Defaults to HOSTPORT_OIDC_TOKEN_FILE or TFC_WORKLOAD_IDENTITY_TOKEN_FILE."},
			"oidc_request_url": pschema.StringAttribute{Optional: true,
				Description: "OIDC token request URL (such as GitHub Actions ACTIONS_ID_TOKEN_REQUEST_URL) when use_oidc is true. " +
					"Defaults to HOSTPORT_OIDC_REQUEST_URL or ACTIONS_ID_TOKEN_REQUEST_URL."},
			"oidc_request_token": pschema.StringAttribute{Optional: true, Sensitive: true,
				Description: "Bearer token for oidc_request_url. Defaults to HOSTPORT_OIDC_REQUEST_TOKEN or ACTIONS_ID_TOKEN_REQUEST_TOKEN."},
			"oidc_audience": pschema.StringAttribute{Optional: true,
				Description: "Audience requested from oidc_request_url when use_oidc is true. Defaults to HOSTPORT_OIDC_AUDIENCE or api_url."},
		},
	}
}

type providerConfig struct {
	APIURL           types.String `tfsdk:"api_url"`
	OwnerLabel       types.String `tfsdk:"owner_label"`
	ClientID         types.String `tfsdk:"client_id"`
	ClientSecret     types.String `tfsdk:"client_secret"`
	UseOIDC          types.Bool   `tfsdk:"use_oidc"`
	OIDCToken        types.String `tfsdk:"oidc_token"`
	OIDCTokenFile    types.String `tfsdk:"oidc_token_file"`
	OIDCRequestURL   types.String `tfsdk:"oidc_request_url"`
	OIDCRequestToken types.String `tfsdk:"oidc_request_token"`
	OIDCAudience     types.String `tfsdk:"oidc_audience"`
}

func setting(value types.String, env, fallback string) string {
	if !value.IsNull() && !value.IsUnknown() && value.ValueString() != "" {
		return value.ValueString()
	}
	if v := os.Getenv(env); v != "" {
		return v
	}
	return fallback
}

func settingAny(value types.String, envs []string, fallback string) string {
	if !value.IsNull() && !value.IsUnknown() && value.ValueString() != "" {
		return value.ValueString()
	}
	for _, env := range envs {
		if v := os.Getenv(env); v != "" {
			return v
		}
	}
	return fallback
}

func boolSetting(value types.Bool, env string) bool {
	if !value.IsNull() && !value.IsUnknown() {
		return value.ValueBool()
	}
	v := strings.TrimSpace(strings.ToLower(os.Getenv(env)))
	return v == "true" || v == "1" || v == "yes"
}

func (p *hostportProvider) Configure(ctx context.Context, req fwprovider.ConfigureRequest, resp *fwprovider.ConfigureResponse) {
	if old := tooOld(req.TerraformVersion); old != "" {
		resp.Diagnostics.AddError("Terraform or OpenTofu "+MinimumVersion+" or later is needed",
			fmt.Sprintf("This is %s. The Hostport provider holds every secret in a write-only attribute, which "+
				"Terraform and OpenTofu carry from %s.", old, MinimumVersion))
		return
	}
	var config providerConfig
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	label := setting(config.OwnerLabel, "HOSTPORT_OWNER_LABEL", "default")
	if !ownerLabel.MatchString(label) {
		resp.Diagnostics.AddError("The owner label is not valid",
			"owner_label is 1 to 48 letters, digits, dots, dashes or underscores, starting with a letter or digit.")
		return
	}
	base, err := apiBase(setting(config.APIURL, "HOSTPORT_API_URL", defaultAPIURL))
	if err != nil {
		resp.Diagnostics.AddError("The API's URL is not https", err.Error())
		return
	}
	id := setting(config.ClientID, "HOSTPORT_CLIENT_ID", "")
	secret := setting(config.ClientSecret, "HOSTPORT_CLIENT_SECRET", "")
	useOIDC := boolSetting(config.UseOIDC, "HOSTPORT_USE_OIDC")

	var oidcCfg *oidcAuthConfig
	if useOIDC {
		if id == "" {
			resp.Diagnostics.AddError("No service principal client_id",
				"Set client_id or HOSTPORT_CLIENT_ID when use_oidc is true.")
			return
		}
		if secret != "" {
			resp.Diagnostics.AddError("Conflicting credentials",
				"Do not set client_secret / HOSTPORT_CLIENT_SECRET when use_oidc is true.")
			return
		}
		token := settingAny(config.OIDCToken, []string{"HOSTPORT_OIDC_TOKEN", "TFC_WORKLOAD_IDENTITY_TOKEN", "CI_JOB_JWT_V2"}, "")
		tokenFile := settingAny(config.OIDCTokenFile, []string{"HOSTPORT_OIDC_TOKEN_FILE", "TFC_WORKLOAD_IDENTITY_TOKEN_FILE"}, "")
		reqURL := settingAny(config.OIDCRequestURL, []string{"HOSTPORT_OIDC_REQUEST_URL", "ACTIONS_ID_TOKEN_REQUEST_URL"}, "")
		reqToken := settingAny(config.OIDCRequestToken, []string{"HOSTPORT_OIDC_REQUEST_TOKEN", "ACTIONS_ID_TOKEN_REQUEST_TOKEN"}, "")
		aud := setting(config.OIDCAudience, "HOSTPORT_OIDC_AUDIENCE", base)
		if reqURL != "" {
			if _, err := apiBase(reqURL); err != nil {
				resp.Diagnostics.AddError("The OIDC request URL is not https", err.Error())
				return
			}
			if reqToken == "" {
				resp.Diagnostics.AddError("Missing OIDC request token",
					"Set oidc_request_token (or ACTIONS_ID_TOKEN_REQUEST_TOKEN) when oidc_request_url is set.")
				return
			}
		}
		if token == "" && tokenFile == "" && reqURL == "" {
			resp.Diagnostics.AddError("No OIDC token source configured",
				"When use_oidc is true, supply oidc_token (HOSTPORT_OIDC_TOKEN / TFC_WORKLOAD_IDENTITY_TOKEN / CI_JOB_JWT_V2), "+
					"oidc_token_file, or oidc_request_url + oidc_request_token (GitHub Actions).")
			return
		}
		oidcCfg = &oidcAuthConfig{
			token:        token,
			tokenFile:    tokenFile,
			requestURL:   reqURL,
			requestToken: reqToken,
			audience:     aud,
		}
	} else if id == "" || secret == "" {
		resp.Diagnostics.AddError("No service principal credentials",
			"Set HOSTPORT_CLIENT_ID and HOSTPORT_CLIENT_SECRET, or enable use_oidc = true with HOSTPORT_CLIENT_ID.")
		return
	}

	client := &Client{
		base:         base,
		http:         &http.Client{Timeout: 60 * time.Second, CheckRedirect: refuseRedirect},
		owner:        "terraform/" + label,
		clientID:     id,
		clientSecret: secret,
		oidc:         oidcCfg,
		userAgent:    fmt.Sprintf("terraform-provider-hostport/%s (terraform %s)", p.version, req.TerraformVersion),
		poll:         p.poll,
	}
	resp.ResourceData = client
	resp.DataSourceData = client
}

// apiBase is the API's URL without a trailing slash, refused unless it is https. The client secret and every secret a
// write carries go to it, so plain http is taken only where nothing crosses a network: a loopback address.
func apiBase(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("api_url, or HOSTPORT_API_URL, is not a URL such as %s.", defaultAPIURL)
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && loopback(u.Hostname())) {
		return "", fmt.Errorf("api_url, or HOSTPORT_API_URL, is %s: it must be https, since the provider sends the "+
			"service principal's secret and resource secrets to it. http is accepted only for a loopback address.",
			u.Redacted())
	}
	return strings.TrimRight(raw, "/"), nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback())
}

// errRedirect is the answer to every redirect. A 307 or 308 sends the request again with its body, which holds the
// client secret or the secrets a write carries, so following one would hand them to wherever it points.
var errRedirect = errors.New("the API answered with a redirect, which the provider never follows: it sends its " +
	"credentials and secrets only to api_url")

func refuseRedirect(*http.Request, []*http.Request) error { return errRedirect }

// tooOld names the version when it is older than MinimumVersion, and is empty otherwise, or when none is given.
func tooOld(version string) string {
	if version == "" {
		return ""
	}
	parts := strings.SplitN(strings.TrimPrefix(version, "v"), ".", 3)
	if len(parts) < 2 {
		return ""
	}
	major, err1 := strconv.Atoi(parts[0])
	minor, err2 := strconv.Atoi(strings.TrimFunc(parts[1], func(r rune) bool { return r < '0' || r > '9' }))
	if err1 != nil || err2 != nil {
		return ""
	}
	if major > 1 || (major == 1 && minor >= 11) {
		return ""
	}
	return version
}

func (p *hostportProvider) Resources(_ context.Context) []func() resource.Resource {
	out := []func() resource.Resource{
		func() resource.Resource { return &projectResource{} },
		func() resource.Resource { return &iamRoleResource{} },
		func() resource.Resource { return &iamRoleBindingResource{} },
		func() resource.Resource { return &servicePrincipalResource{} },
		func() resource.Resource { return &servicePrincipalFederatedCredentialResource{} },
		func() resource.Resource { return &ssoConnectionResource{} },
		func() resource.Resource { return &tenantSecurityPolicyResource{} },
	}
	for _, t := range Types {
		out = append(out, func() resource.Resource { return &typeResource{t: t} })
	}
	return out
}

func (p *hostportProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{
		func() datasource.DataSource { return &iamRoleDataSource{} },
		func() datasource.DataSource { return &iamRoleBindingDataSource{} },
		func() datasource.DataSource { return &servicePrincipalDataSource{} },
		func() datasource.DataSource { return &servicePrincipalFederatedCredentialDataSource{} },
		func() datasource.DataSource { return &ssoConnectionDataSource{} },
		func() datasource.DataSource { return &tenantSecurityPolicyDataSource{} },
	}
}
