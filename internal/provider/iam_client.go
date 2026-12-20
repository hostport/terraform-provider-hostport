package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

type iamRoleDTO struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	BuiltIn     bool     `json:"builtIn"`
	Permissions []string `json:"permissions"`
}

type iamPrincipalRefDTO struct {
	Kind         string  `json:"kind"`
	Subject      string  `json:"subject"`
	TenantID     string  `json:"tenantId"`
	EnterpriseID *string `json:"enterpriseId,omitempty"`
}

type iamRoleBindingDTO struct {
	ID          string             `json:"id"`
	Subject     iamPrincipalRefDTO `json:"subject"`
	Role        string             `json:"role"`
	ScopeKind   string             `json:"scopeKind"`
	ScopeID     string             `json:"scopeId"`
	ConditionID *string            `json:"conditionId,omitempty"`
	Source      string             `json:"source,omitempty"`
	Effect      string             `json:"effect"`
	ExpiresAt   *string            `json:"expiresAt,omitempty"`
}

type servicePrincipalDTO struct {
	ID                 string `json:"id"`
	Subject            string `json:"subject"`
	CanonicalID        string `json:"canonicalId"`
	DisplayName        string `json:"displayName"`
	TenantID           string `json:"tenantId"`
	CredentialKind     string `json:"credentialKind"`
	Enabled            bool   `json:"enabled"`
	AllowIamManagement bool   `json:"allowIamManagement"`
	CreatedAt          string `json:"createdAt"`
}

type federatedCredentialDTO struct {
	ID                 string            `json:"id"`
	ServicePrincipalID string            `json:"servicePrincipalId"`
	Name               string            `json:"name"`
	Provider           string            `json:"provider"`
	Issuer             string            `json:"issuer"`
	Audience           string            `json:"audience"`
	Claims             map[string]string `json:"claims"`
	Enabled            bool              `json:"enabled"`
	CreatedAt          string            `json:"createdAt"`
}

type ssoConnectionDTO struct {
	ID              string            `json:"id"`
	CanonicalID     string            `json:"canonicalId"`
	DisplayName     string            `json:"displayName"`
	Protocol        string            `json:"protocol"`
	ContextKind     string            `json:"contextKind"`
	ContextID       string            `json:"contextId"`
	ProtocolConfig  map[string]string `json:"protocolConfig"`
	AllowedDomains  []string          `json:"allowedDomains"`
	VerifiedDomains []string          `json:"verifiedDomains"`
	Enabled         bool              `json:"enabled"`
}

type securityPolicyRuleSetDTO struct {
	RequireMFA                   bool     `json:"requireMfa"`
	MFAGracePeriodDays           int64    `json:"mfaGracePeriodDays"`
	MFAStrength                  string   `json:"mfaStrength"`
	SessionIdleTimeoutMinutes    int64    `json:"sessionIdleTimeoutMinutes"`
	SessionAbsoluteLifetimeHours int64    `json:"sessionAbsoluteLifetimeHours"`
	AllowedCIDRs                 []string `json:"allowedCidrs"`
	PATMaxTTLDays                int64    `json:"patMaxTtlDays"`
	AllowMCPAIClients            bool     `json:"allowMcpAiClients"`
	MaxAIMonthlySpendCap         *float64 `json:"maxAiMonthlySpendCap"`
}

type tenantSecurityPolicyDTO struct {
	TenantID              string                   `json:"tenantId"`
	EnterpriseID          *string                  `json:"enterpriseId"`
	Effective             securityPolicyRuleSetDTO `json:"effective"`
	OrganizationOverrides securityPolicyRuleSetDTO `json:"organizationOverrides"`
	LockedFields          []string                 `json:"lockedFields"`
}

func (c *Client) doJSON(ctx context.Context, method, path string, body any, out any, okStatuses ...int) (bool, error) {
	res, err := c.send(ctx, request{method: method, path: path, body: body, retry: method == http.MethodGet})
	if err != nil {
		return false, err
	}
	if method == http.MethodGet && res.status == http.StatusNotFound {
		return false, nil
	}
	for _, s := range okStatuses {
		if res.status == s {
			if out != nil && len(res.body) > 0 {
				if err := json.Unmarshal(res.body, out); err != nil {
					return false, err
				}
			}
			return true, nil
		}
	}
	return false, refusal(res)
}

func (c *Client) listIAMRoles(ctx context.Context) ([]iamRoleDTO, error) {
	var out []iamRoleDTO
	if _, err := c.doJSON(ctx, http.MethodGet, "/v1/iam/roles", nil, &out, http.StatusOK); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) createIAMRole(ctx context.Context, body map[string]any) (*iamRoleDTO, error) {
	var out iamRoleDTO
	if _, err := c.doJSON(ctx, http.MethodPost, "/v1/iam/roles", body, &out, http.StatusOK, http.StatusCreated); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) updateIAMRole(ctx context.Context, name string, body map[string]any) (*iamRoleDTO, error) {
	var out iamRoleDTO
	if _, err := c.doJSON(ctx, http.MethodPut, "/v1/iam/roles/"+url.PathEscape(name), body, &out, http.StatusOK); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) deleteIAMRole(ctx context.Context, name string) error {
	_, err := c.doJSON(ctx, http.MethodDelete, "/v1/iam/roles/"+url.PathEscape(name), nil, nil, http.StatusNoContent, http.StatusNotFound)
	return err
}

func (c *Client) listIAMRoleBindings(ctx context.Context) ([]iamRoleBindingDTO, error) {
	var out []iamRoleBindingDTO
	if _, err := c.doJSON(ctx, http.MethodGet, "/v1/iam/role-bindings", nil, &out, http.StatusOK); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) createIAMRoleBinding(ctx context.Context, body map[string]any) (*iamRoleBindingDTO, error) {
	var out iamRoleBindingDTO
	if _, err := c.doJSON(ctx, http.MethodPost, "/v1/iam/role-bindings", body, &out, http.StatusOK, http.StatusCreated); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) deleteIAMRoleBinding(ctx context.Context, id string) error {
	_, err := c.doJSON(ctx, http.MethodDelete, "/v1/iam/role-bindings/"+url.PathEscape(id), nil, nil, http.StatusNoContent, http.StatusNotFound)
	return err
}

func (c *Client) getServicePrincipal(ctx context.Context, id string) (*servicePrincipalDTO, error) {
	var out servicePrincipalDTO
	found, err := c.doJSON(ctx, http.MethodGet, "/v1/service-principals/"+url.PathEscape(id), nil, &out, http.StatusOK)
	if err != nil || !found {
		return nil, err
	}
	return &out, nil
}

func (c *Client) createServicePrincipal(ctx context.Context, body map[string]any) (*servicePrincipalDTO, error) {
	var out servicePrincipalDTO
	if _, err := c.doJSON(ctx, http.MethodPost, "/v1/service-principals", body, &out, http.StatusOK, http.StatusCreated); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) setServicePrincipalEnabled(ctx context.Context, id string, enabled bool) error {
	action := "/disable"
	if enabled {
		action = "/enable"
	}
	_, err := c.doJSON(ctx, http.MethodPost, "/v1/service-principals/"+url.PathEscape(id)+action, map[string]any{}, nil, http.StatusOK, http.StatusNoContent)
	return err
}

func (c *Client) setServicePrincipalIAMManagement(ctx context.Context, id string, allow bool) (*servicePrincipalDTO, error) {
	var out servicePrincipalDTO
	if _, err := c.doJSON(ctx, http.MethodPut, "/v1/service-principals/"+url.PathEscape(id)+"/iam-management",
		map[string]any{"allowIamManagement": allow}, &out, http.StatusOK); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) deleteServicePrincipal(ctx context.Context, id string) error {
	_, err := c.doJSON(ctx, http.MethodDelete, "/v1/service-principals/"+url.PathEscape(id), nil, nil, http.StatusNoContent, http.StatusNotFound)
	return err
}

func (c *Client) listFederatedCredentials(ctx context.Context, spID string) ([]federatedCredentialDTO, error) {
	var out []federatedCredentialDTO
	found, err := c.doJSON(ctx, http.MethodGet, "/v1/service-principals/"+url.PathEscape(spID)+"/federated-credentials", nil, &out, http.StatusOK)
	if err != nil || !found {
		return nil, err
	}
	return out, nil
}

func (c *Client) createFederatedCredential(ctx context.Context, spID string, body map[string]any) (*federatedCredentialDTO, error) {
	var out federatedCredentialDTO
	if _, err := c.doJSON(ctx, http.MethodPost, "/v1/service-principals/"+url.PathEscape(spID)+"/federated-credentials", body, &out, http.StatusOK, http.StatusCreated); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) updateFederatedCredential(ctx context.Context, spID, credID string, body map[string]any) (*federatedCredentialDTO, error) {
	var out federatedCredentialDTO
	if _, err := c.doJSON(ctx, http.MethodPut, "/v1/service-principals/"+url.PathEscape(spID)+"/federated-credentials/"+url.PathEscape(credID), body, &out, http.StatusOK); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) deleteFederatedCredential(ctx context.Context, spID, credID string) error {
	_, err := c.doJSON(ctx, http.MethodDelete, "/v1/service-principals/"+url.PathEscape(spID)+"/federated-credentials/"+url.PathEscape(credID), nil, nil, http.StatusNoContent, http.StatusNotFound)
	return err
}

func (c *Client) listSSOConnections(ctx context.Context, tenantID string) ([]ssoConnectionDTO, error) {
	var out []ssoConnectionDTO
	found, err := c.doJSON(ctx, http.MethodGet, "/v1/tenants/"+url.PathEscape(tenantID)+"/federation/connections", nil, &out, http.StatusOK)
	if err != nil || !found {
		return nil, err
	}
	return out, nil
}

func (c *Client) createSSOConnection(ctx context.Context, tenantID string, body map[string]any) (*ssoConnectionDTO, error) {
	var out ssoConnectionDTO
	if _, err := c.doJSON(ctx, http.MethodPost, "/v1/tenants/"+url.PathEscape(tenantID)+"/federation/connections", body, &out, http.StatusOK, http.StatusCreated); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) updateSSOConnection(ctx context.Context, tenantID, id string, body map[string]any) (*ssoConnectionDTO, error) {
	var out ssoConnectionDTO
	if _, err := c.doJSON(ctx, http.MethodPut, "/v1/tenants/"+url.PathEscape(tenantID)+"/federation/connections/"+url.PathEscape(id), body, &out, http.StatusOK); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) setSSOConnectionEnabled(ctx context.Context, tenantID, id string, enabled bool) (*ssoConnectionDTO, error) {
	var out ssoConnectionDTO
	if _, err := c.doJSON(ctx, http.MethodPost, "/v1/tenants/"+url.PathEscape(tenantID)+"/federation/connections/"+url.PathEscape(id)+"/enabled",
		map[string]any{"enabled": enabled}, &out, http.StatusOK); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) deleteSSOConnection(ctx context.Context, tenantID, id string) error {
	_, err := c.doJSON(ctx, http.MethodDelete, "/v1/tenants/"+url.PathEscape(tenantID)+"/federation/connections/"+url.PathEscape(id), nil, nil, http.StatusNoContent, http.StatusNotFound)
	return err
}

func (c *Client) getTenantSecurityPolicy(ctx context.Context, tenantID string) (*tenantSecurityPolicyDTO, error) {
	var out tenantSecurityPolicyDTO
	found, err := c.doJSON(ctx, http.MethodGet, "/v1/tenants/"+url.PathEscape(tenantID)+"/security-policy", nil, &out, http.StatusOK)
	if err != nil || !found {
		return nil, err
	}
	return &out, nil
}

func (c *Client) updateTenantSecurityPolicy(ctx context.Context, tenantID string, body map[string]any) (*tenantSecurityPolicyDTO, error) {
	var out tenantSecurityPolicyDTO
	if _, err := c.doJSON(ctx, http.MethodPut, "/v1/tenants/"+url.PathEscape(tenantID)+"/security-policy", body, &out, http.StatusOK); err != nil {
		return nil, err
	}
	return &out, nil
}
