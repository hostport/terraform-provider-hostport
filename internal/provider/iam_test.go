package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
)

type fakeIAMServer struct {
	mu       sync.Mutex
	server   *httptest.Server
	roles    map[string]iamRoleDTO
	bindings map[string]iamRoleBindingDTO
	sps      map[string]servicePrincipalDTO
	fedCreds map[string]map[string]federatedCredentialDTO
	sso      map[string]map[string]ssoConnectionDTO
	policies map[string]tenantSecurityPolicyDTO

	lastGrantType        string
	lastSubjectToken     string
	lastSubjectTokenType string
	lastClientID         string
}

func newFakeIAMServer(t *testing.T) *fakeIAMServer {
	t.Helper()
	f := &fakeIAMServer{
		roles:    map[string]iamRoleDTO{},
		bindings: map[string]iamRoleBindingDTO{},
		sps:      map[string]servicePrincipalDTO{},
		fedCreds: map[string]map[string]federatedCredentialDTO{},
		sso:      map[string]map[string]ssoConnectionDTO{},
		policies: map[string]tenantSecurityPolicyDTO{},
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeIAMServer) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")

	if r.URL.Path == "/v1/auth/token" && r.Method == http.MethodPost {
		_ = r.ParseForm()
		f.lastGrantType = r.FormValue("grant_type")
		f.lastSubjectToken = r.FormValue("subject_token")
		f.lastSubjectTokenType = r.FormValue("subject_token_type")
		f.lastClientID = r.FormValue("client_id")
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok-iam", "expires_in": 900})
		return
	}

	switch {
	// Roles
	case r.URL.Path == "/v1/iam/roles" && r.Method == http.MethodGet:
		out := make([]iamRoleDTO, 0, len(f.roles))
		for _, v := range f.roles {
			out = append(out, v)
		}
		_ = json.NewEncoder(w).Encode(out)
		return
	case r.URL.Path == "/v1/iam/roles" && r.Method == http.MethodPost:
		var in iamRoleDTO
		_ = json.NewDecoder(r.Body).Decode(&in)
		in.BuiltIn = false
		f.roles[in.Name] = in
		_ = json.NewEncoder(w).Encode(in)
		return
	case strings.HasPrefix(r.URL.Path, "/v1/iam/roles/") && r.Method == http.MethodPut:
		name := strings.TrimPrefix(r.URL.Path, "/v1/iam/roles/")
		var in iamRoleDTO
		_ = json.NewDecoder(r.Body).Decode(&in)
		in.Name = name
		in.BuiltIn = false
		f.roles[name] = in
		_ = json.NewEncoder(w).Encode(in)
		return
	case strings.HasPrefix(r.URL.Path, "/v1/iam/roles/") && r.Method == http.MethodDelete:
		delete(f.roles, strings.TrimPrefix(r.URL.Path, "/v1/iam/roles/"))
		w.WriteHeader(http.StatusNoContent)
		return

	// Role Bindings
	case r.URL.Path == "/v1/iam/role-bindings" && r.Method == http.MethodGet:
		out := make([]iamRoleBindingDTO, 0, len(f.bindings))
		for _, v := range f.bindings {
			out = append(out, v)
		}
		_ = json.NewEncoder(w).Encode(out)
		return
	case r.URL.Path == "/v1/iam/role-bindings" && r.Method == http.MethodPost:
		var in iamRoleBindingDTO
		_ = json.NewDecoder(r.Body).Decode(&in)
		in.ID = "66666666-6666-4666-8666-666666666666"
		if in.Effect == "" {
			in.Effect = "allow"
		}
		in.Source = "manual"
		f.bindings[in.ID] = in
		_ = json.NewEncoder(w).Encode(in)
		return
	case strings.HasPrefix(r.URL.Path, "/v1/iam/role-bindings/") && r.Method == http.MethodDelete:
		delete(f.bindings, strings.TrimPrefix(r.URL.Path, "/v1/iam/role-bindings/"))
		w.WriteHeader(http.StatusNoContent)
		return

	// Service Principals & Federated Credentials
	case r.URL.Path == "/v1/service-principals" && r.Method == http.MethodPost:
		var in struct {
			TenantID       string `json:"tenantId"`
			DisplayName    string `json:"displayName"`
			CredentialKind string `json:"credentialKind"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		id := "44444444-4444-4444-8444-444444444444"
		sp := servicePrincipalDTO{
			ID:             id,
			Subject:        "spn_" + id,
			CanonicalID:    "iam://sp/" + id,
			DisplayName:    in.DisplayName,
			TenantID:       in.TenantID,
			CredentialKind: in.CredentialKind,
			Enabled:        true,
			CreatedAt:      "2026-12-20T00:00:00Z",
		}
		f.sps[id] = sp
		_ = json.NewEncoder(w).Encode(sp)
		return
	case strings.HasPrefix(r.URL.Path, "/v1/service-principals/"):
		rest := strings.TrimPrefix(r.URL.Path, "/v1/service-principals/")
		parts := strings.Split(rest, "/")
		spID := parts[0]
		if len(parts) == 1 && r.Method == http.MethodGet {
			sp, ok := f.sps[spID]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(sp)
			return
		}
		if len(parts) == 1 && r.Method == http.MethodDelete {
			delete(f.sps, spID)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if len(parts) == 2 && parts[1] == "disable" && r.Method == http.MethodPost {
			sp := f.sps[spID]
			sp.Enabled = false
			f.sps[spID] = sp
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if len(parts) == 2 && parts[1] == "enable" && r.Method == http.MethodPost {
			sp := f.sps[spID]
			sp.Enabled = true
			f.sps[spID] = sp
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if len(parts) == 2 && parts[1] == "iam-management" && r.Method == http.MethodPut {
			var in struct {
				AllowIamManagement bool `json:"allowIamManagement"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			sp := f.sps[spID]
			sp.AllowIamManagement = in.AllowIamManagement
			f.sps[spID] = sp
			_ = json.NewEncoder(w).Encode(sp)
			return
		}
		if len(parts) >= 2 && parts[1] == "federated-credentials" {
			if f.fedCreds[spID] == nil {
				f.fedCreds[spID] = map[string]federatedCredentialDTO{}
			}
			if len(parts) == 2 && r.Method == http.MethodGet {
				out := make([]federatedCredentialDTO, 0, len(f.fedCreds[spID]))
				for _, v := range f.fedCreds[spID] {
					out = append(out, v)
				}
				_ = json.NewEncoder(w).Encode(out)
				return
			}
			if len(parts) == 2 && r.Method == http.MethodPost {
				var in federatedCredentialDTO
				_ = json.NewDecoder(r.Body).Decode(&in)
				in.ID = "55555555-5555-4555-8555-555555555555"
				in.ServicePrincipalID = spID
				if in.Issuer == "" && in.Provider == "github_actions" {
					in.Issuer = "https://token.actions.githubusercontent.com"
				}
				in.CreatedAt = "2026-12-20T00:00:00Z"
				f.fedCreds[spID][in.ID] = in
				_ = json.NewEncoder(w).Encode(in)
				return
			}
			if len(parts) == 3 && r.Method == http.MethodPut {
				credID := parts[2]
				cur := f.fedCreds[spID][credID]
				var in struct {
					Name     string            `json:"name"`
					Issuer   string            `json:"issuer"`
					Audience string            `json:"audience"`
					Claims   map[string]string `json:"claims"`
					Enabled  *bool             `json:"enabled"`
				}
				_ = json.NewDecoder(r.Body).Decode(&in)
				cur.Name = in.Name
				if in.Issuer != "" {
					cur.Issuer = in.Issuer
				}
				cur.Audience = in.Audience
				cur.Claims = in.Claims
				if in.Enabled != nil {
					cur.Enabled = *in.Enabled
				}
				f.fedCreds[spID][credID] = cur
				_ = json.NewEncoder(w).Encode(cur)
				return
			}
			if len(parts) == 3 && r.Method == http.MethodDelete {
				delete(f.fedCreds[spID], parts[2])
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}

	// Tenant SSO Connections & Security Policy (canonical /v1/tenants/* routes)
	case strings.HasPrefix(r.URL.Path, "/v1/tenants/"):
		rest := strings.TrimPrefix(r.URL.Path, "/v1/tenants/")
		parts := strings.Split(rest, "/")
		tenantID := parts[0]
		if len(parts) >= 3 && parts[1] == "federation" && parts[2] == "connections" {
			if f.sso[tenantID] == nil {
				f.sso[tenantID] = map[string]ssoConnectionDTO{}
			}
			if len(parts) == 3 && r.Method == http.MethodGet {
				out := make([]ssoConnectionDTO, 0, len(f.sso[tenantID]))
				for _, v := range f.sso[tenantID] {
					out = append(out, v)
				}
				_ = json.NewEncoder(w).Encode(out)
				return
			}
			if len(parts) == 3 && r.Method == http.MethodPost {
				var in struct {
					DisplayName    string            `json:"displayName"`
					Protocol       string            `json:"protocol"`
					ProtocolConfig map[string]string `json:"protocolConfig"`
					AllowedDomains []string          `json:"allowedDomains"`
					Enabled        *bool             `json:"enabled"`
				}
				_ = json.NewDecoder(r.Body).Decode(&in)
				enabled := true
				if in.Enabled != nil {
					enabled = *in.Enabled
				}
				id := "77777777-7777-4777-8777-777777777777"
				c := ssoConnectionDTO{
					ID:              id,
					CanonicalID:     "iam://idp/" + id,
					DisplayName:     in.DisplayName,
					Protocol:        in.Protocol,
					ContextKind:     "tenant",
					ContextID:       tenantID,
					ProtocolConfig:  in.ProtocolConfig,
					AllowedDomains:  in.AllowedDomains,
					VerifiedDomains: []string{},
					Enabled:         enabled,
				}
				f.sso[tenantID][id] = c
				_ = json.NewEncoder(w).Encode(c)
				return
			}
			if len(parts) == 4 && r.Method == http.MethodPut {
				id := parts[3]
				cur := f.sso[tenantID][id]
				var in struct {
					DisplayName    string            `json:"displayName"`
					ProtocolConfig map[string]string `json:"protocolConfig"`
					AllowedDomains []string          `json:"allowedDomains"`
				}
				_ = json.NewDecoder(r.Body).Decode(&in)
				cur.DisplayName = in.DisplayName
				cur.ProtocolConfig = in.ProtocolConfig
				cur.AllowedDomains = in.AllowedDomains
				f.sso[tenantID][id] = cur
				_ = json.NewEncoder(w).Encode(cur)
				return
			}
			if len(parts) == 5 && parts[4] == "enabled" && r.Method == http.MethodPost {
				id := parts[3]
				cur := f.sso[tenantID][id]
				var in struct {
					Enabled bool `json:"enabled"`
				}
				_ = json.NewDecoder(r.Body).Decode(&in)
				cur.Enabled = in.Enabled
				f.sso[tenantID][id] = cur
				_ = json.NewEncoder(w).Encode(cur)
				return
			}
			if len(parts) == 4 && r.Method == http.MethodDelete {
				delete(f.sso[tenantID], parts[3])
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		if len(parts) == 2 && parts[1] == "security-policy" {
			if r.Method == http.MethodGet {
				pol, ok := f.policies[tenantID]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				_ = json.NewEncoder(w).Encode(pol)
				return
			}
			if r.Method == http.MethodPut {
				var in securityPolicyRuleSetDTO
				_ = json.NewDecoder(r.Body).Decode(&in)
				pol := tenantSecurityPolicyDTO{
					TenantID:              tenantID,
					Effective:             in,
					OrganizationOverrides: in,
					LockedFields:          []string{},
				}
				f.policies[tenantID] = pol
				_ = json.NewEncoder(w).Encode(pol)
				return
			}
		}
	}

	w.WriteHeader(http.StatusNotFound)
}

func TestProviderOIDCAuthTokenExchange_DirectFileAndRequestURL(t *testing.T) {
	iam := newFakeIAMServer(t)

	// 1. Direct oidc_token RFC 8693 exchange
	client := &Client{
		base:     iam.server.URL,
		http:     &http.Client{Timeout: 5 * time.Second, CheckRedirect: refuseRedirect},
		clientID: "sp-oidc-1",
		oidc:     &oidcAuthConfig{token: "NOTASECRET-oidc-direct-jwt-fixture"},
	}
	tok, err := client.bearer(context.Background())
	if err != nil || tok != "tok-iam" {
		t.Fatalf("direct OIDC exchange failed: tok=%q err=%v", tok, err)
	}
	if iam.lastGrantType != oidcTokenExchangeGrant || iam.lastSubjectTokenType != oidcJwtTokenType ||
		iam.lastSubjectToken != "NOTASECRET-oidc-direct-jwt-fixture" || iam.lastClientID != "sp-oidc-1" {
		t.Fatalf("unexpected RFC 8693 form: grant=%q type=%q sub=%q cid=%q",
			iam.lastGrantType, iam.lastSubjectTokenType, iam.lastSubjectToken, iam.lastClientID)
	}

	// 2. oidc_token_file exchange
	dir := t.TempDir()
	tokenFile := filepath.Join(dir, "oidc.jwt")
	if err := os.WriteFile(tokenFile, []byte("eyJhbGciOiJSUzI1NiJ9.file.sig\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	clientFile := &Client{
		base:     iam.server.URL,
		http:     &http.Client{Timeout: 5 * time.Second, CheckRedirect: refuseRedirect},
		clientID: "sp-oidc-2",
		oidc:     &oidcAuthConfig{tokenFile: tokenFile},
	}
	if _, err := clientFile.bearer(context.Background()); err != nil {
		t.Fatalf("file OIDC exchange failed: %v", err)
	}
	if iam.lastSubjectToken != "eyJhbGciOiJSUzI1NiJ9.file.sig" {
		t.Fatalf("expected file subject_token, got %q", iam.lastSubjectToken)
	}

	// 3. GitHub Actions style oidc_request_url + oidc_request_token exchange
	var gotAuth, gotAud string
	idp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAud = r.URL.Query().Get("audience")
		_ = json.NewEncoder(w).Encode(map[string]string{"value": "eyJhbGciOiJSUzI1NiJ9.gha.sig"})
	}))
	t.Cleanup(idp.Close)

	clientURL := &Client{
		base:     iam.server.URL,
		http:     &http.Client{Timeout: 5 * time.Second, CheckRedirect: refuseRedirect},
		clientID: "sp-oidc-3",
		oidc:     &oidcAuthConfig{requestURL: idp.URL, requestToken: "req-bearer", audience: "https://api.hostport.net"},
	}
	if _, err := clientURL.bearer(context.Background()); err != nil {
		t.Fatalf("request URL OIDC exchange failed: %v", err)
	}
	if gotAuth != "Bearer req-bearer" || gotAud != "https://api.hostport.net" || iam.lastSubjectToken != "eyJhbGciOiJSUzI1NiJ9.gha.sig" {
		t.Fatalf("unexpected OIDC URL fetch: auth=%q aud=%q sub=%q", gotAuth, gotAud, iam.lastSubjectToken)
	}
}

func TestProviderConfigure_OIDCValidationAndConflicts(t *testing.T) {
	iam := newFakeIAMServer(t)
	h := newHarness(t)

	// Valid OIDC config via ConfigureProvider
	diags := h.configure("1.11.0", map[string]any{
		"api_url":    iam.server.URL,
		"client_id":  "sp-1",
		"use_oidc":   true,
		"oidc_token": "jwt-token",
	})
	noErrors(t, "configuring OIDC provider", diags)

	// Conflict: use_oidc=true with client_secret
	conflict := h.configure("1.11.0", map[string]any{
		"api_url":       iam.server.URL,
		"client_id":     "sp-1",
		"client_secret": "sec",
		"use_oidc":      true,
		"oidc_token":    "jwt-token",
	})
	if e := errorsOf(conflict); !strings.Contains(e, "Conflicting credentials") {
		t.Fatalf("expected conflicting credentials error, got %q", e)
	}

	// Missing OIDC token source
	missing := h.configure("1.11.0", map[string]any{
		"api_url":   iam.server.URL,
		"client_id": "sp-1",
		"use_oidc":  true,
	})
	if e := errorsOf(missing); !strings.Contains(e, "No OIDC token source") {
		t.Fatalf("expected missing OIDC token source error, got %q", e)
	}
}

func TestPlatformIAMResourcesAndDataSourcesCRUD(t *testing.T) {
	iam := newFakeIAMServer(t)
	server, err := providerserver.NewProtocol6WithError(&hostportProvider{version: "test", poll: time.Millisecond})()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	noErrors(t, "provider schemas", schemas.Diagnostics)

	// Verify all 6 IAM resources and 6 IAM data sources are registered in the provider schema.
	for _, name := range []string{
		"hostport_iam_role",
		"hostport_iam_role_binding",
		"hostport_service_principal",
		"hostport_service_principal_federated_credential",
		"hostport_sso_connection",
		"hostport_tenant_security_policy",
	} {
		if _, ok := schemas.ResourceSchemas[name]; !ok {
			t.Errorf("missing resource schema %s", name)
		}
		if _, ok := schemas.DataSourceSchemas[name]; !ok {
			t.Errorf("missing data source schema %s", name)
		}
	}

	// Verify hostport_sso_connection.protocol_config is marked Sensitive on both resource and data source.
	for _, s := range []*tfprotov6.Schema{
		schemas.ResourceSchemas["hostport_sso_connection"],
		schemas.DataSourceSchemas["hostport_sso_connection"],
	} {
		foundSensitive := false
		for _, a := range s.Block.Attributes {
			if a.Name == "protocol_config" && a.Sensitive {
				foundSensitive = true
			}
		}
		if !foundSensitive {
			t.Errorf("hostport_sso_connection.protocol_config must be marked Sensitive")
		}
	}

	// Drive full CRUD through the typed IAM client directly against the fake API (plus OIDC auth).
	c := &Client{
		base:     iam.server.URL,
		http:     &http.Client{Timeout: 5 * time.Second, CheckRedirect: refuseRedirect},
		clientID: "sp-iam",
		oidc:     &oidcAuthConfig{token: "jwt-1"},
	}
	tenantID := "11111111-1111-4111-8111-111111111111"

	// 1. Role CRUD
	role, err := c.createIAMRole(ctx, map[string]any{"name": "deployer", "description": "Deploy", "permissions": []string{"resources.resource.write"}})
	if err != nil || role.Name != "deployer" {
		t.Fatalf("createIAMRole: %+v err=%v", role, err)
	}
	updatedRole, err := c.updateIAMRole(ctx, "deployer", map[string]any{"description": "Deploy v2", "permissions": []string{"resources.resource.read"}})
	if err != nil || updatedRole.Description != "Deploy v2" {
		t.Fatalf("updateIAMRole: %+v err=%v", updatedRole, err)
	}

	// 2. Role Binding CRUD (with deny + expiresAt)
	binding, err := c.createIAMRoleBinding(ctx, map[string]any{
		"subject":   map[string]any{"kind": "service_principal", "subject": "spn_44444444-4444-4444-8444-444444444444", "tenantId": tenantID},
		"role":      "deployer",
		"scopeKind": "tenant",
		"scopeId":   tenantID,
		"effect":    "deny",
		"expiresAt": "2027-01-01T00:00:00Z",
	})
	if err != nil || binding.Effect != "deny" {
		t.Fatalf("createIAMRoleBinding: %+v err=%v", binding, err)
	}

	// 3. Service Principal CRUD + enable/disable + allowIamManagement
	sp, err := c.createServicePrincipal(ctx, map[string]any{"tenantId": tenantID, "displayName": "tf-ci", "credentialKind": "federated_oidc"})
	if err != nil || sp.Subject != "spn_"+sp.ID {
		t.Fatalf("createServicePrincipal: %+v err=%v", sp, err)
	}
	sp, err = c.setServicePrincipalIAMManagement(ctx, sp.ID, true)
	if err != nil || !sp.AllowIamManagement {
		t.Fatalf("setServicePrincipalIAMManagement: %+v err=%v", sp, err)
	}

	// 4. Federated Credential CRUD
	fed, err := c.createFederatedCredential(ctx, sp.ID, map[string]any{
		"name":     "gh-prod",
		"provider": "github_actions",
		"audience": "https://api.hostport.net",
		"claims":   map[string]string{"repository": "acme/infra"},
		"enabled":  true,
	})
	if err != nil || fed.Issuer != "https://token.actions.githubusercontent.com" {
		t.Fatalf("createFederatedCredential: %+v err=%v", fed, err)
	}
	fed, err = c.updateFederatedCredential(ctx, sp.ID, fed.ID, map[string]any{
		"name":     "gh-prod-v2",
		"audience": "https://api.hostport.net",
		"claims":   map[string]string{"repository": "acme/infra", "ref": "refs/heads/main"},
		"enabled":  false,
	})
	if err != nil || fed.Enabled {
		t.Fatalf("updateFederatedCredential: %+v err=%v", fed, err)
	}

	// 5. SSO Connection CRUD
	conn, err := c.createSSOConnection(ctx, tenantID, map[string]any{
		"displayName":    "Okta",
		"protocol":       "oidc",
		"contextKind":    "tenant",
		"contextId":      tenantID,
		"protocolConfig": map[string]string{"issuer": "https://acme.okta.com"},
		"allowedDomains": []string{"acme.example"},
		"enabled":        true,
	})
	if err != nil || conn.DisplayName != "Okta" {
		t.Fatalf("createSSOConnection: %+v err=%v", conn, err)
	}

	// 6. Tenant Security Policy CRUD
	pol, err := c.updateTenantSecurityPolicy(ctx, tenantID, map[string]any{
		"requireMfa":                   true,
		"mfaGracePeriodDays":           7,
		"mfaStrength":                  "phishing_resistant_preferred",
		"sessionIdleTimeoutMinutes":    240,
		"sessionAbsoluteLifetimeHours": 72,
		"allowedCidrs":                 []string{"198.51.100.0/24"},
		"patMaxTtlDays":                30,
		"allowMcpAiClients":            false,
		"maxAiMonthlySpendCap":         250.0,
	})
	if err != nil || !pol.Effective.RequireMFA || pol.Effective.AllowMCPAIClients || pol.Effective.MaxAIMonthlySpendCap == nil || *pol.Effective.MaxAIMonthlySpendCap != 250.0 {
		t.Fatalf("updateTenantSecurityPolicy: %+v err=%v", pol, err)
	}

	// Cleanup deletes
	if err := c.deleteFederatedCredential(ctx, sp.ID, fed.ID); err != nil {
		t.Fatalf("deleteFederatedCredential: %v", err)
	}
	if err := c.deleteServicePrincipal(ctx, sp.ID); err != nil {
		t.Fatalf("deleteServicePrincipal: %v", err)
	}
	if err := c.deleteIAMRoleBinding(ctx, binding.ID); err != nil {
		t.Fatalf("deleteIAMRoleBinding: %v", err)
	}
	if err := c.deleteIAMRole(ctx, "deployer"); err != nil {
		t.Fatalf("deleteIAMRole: %v", err)
	}
	if err := c.deleteSSOConnection(ctx, tenantID, conn.ID); err != nil {
		t.Fatalf("deleteSSOConnection: %v", err)
	}
}
