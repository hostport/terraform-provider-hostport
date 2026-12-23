package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

type oidcAuthConfig struct {
	token        string
	tokenFile    string
	requestURL   string
	requestToken string
	audience     string
}

const (
	oidcTokenExchangeGrant = "urn:ietf:params:oauth:grant-type:token-exchange"
	oidcJwtTokenType       = "urn:ietf:params:oauth:token-type:jwt"
)

// Client calls the Hostport API as one service principal, authenticating either via client_credentials or
// keyless RFC 8693 OIDC token exchange (use_oidc = true).
type Client struct {
	base         string
	http         *http.Client
	owner        string
	clientID     string
	clientSecret string
	oidc         *oidcAuthConfig
	userAgent    string
	// poll is how often a wait reads again: a resource still being placed, or a delete's operation.
	poll time.Duration

	mu      sync.Mutex
	token   string
	expires time.Time
}

// APIError is a refusal as the API words it: {error, detail}, a 422's findings, a 409's owner,
// and a 402 spend-envelope hold's approval link and request id.
type APIError struct {
	Status            int
	Code              string    `json:"error"`
	Detail            string    `json:"detail"`
	Owner             string    `json:"owner"`
	ApprovalRequestID string    `json:"approvalRequestId"`
	ApprovalURL       string    `json:"approvalUrl"`
	Findings          []Finding `json:"findings"`
	// Projects refuses as {code, message} where the resource routes refuse as {error, detail}.
	ProjectCode    string `json:"code"`
	ProjectMessage string `json:"message"`
}

// Finding is one thing a check found, at a path such as settings.analytics.enabled or name.
type Finding struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Path    string `json:"path"`
}

func (e *APIError) Error() string {
	var b strings.Builder
	switch {
	case e.Detail != "":
		b.WriteString(e.Detail)
	case e.ProjectMessage != "":
		b.WriteString(e.ProjectMessage)
	case e.Code != "":
		b.WriteString(e.Code)
	case e.ProjectCode != "":
		b.WriteString(e.ProjectCode)
	default:
		fmt.Fprintf(&b, "HTTP %d", e.Status)
	}
	if e.ApprovalURL != "" {
		fmt.Fprintf(&b, "\nApprove in the Hostport portal: %s", e.ApprovalURL)
	}
	if e.ApprovalRequestID != "" {
		fmt.Fprintf(&b, "\nApproval request ID: %s", e.ApprovalRequestID)
	}
	for _, f := range e.Findings {
		if f.Path != "" {
			fmt.Fprintf(&b, "\n- %s: %s", f.Path, f.Message)
		} else {
			fmt.Fprintf(&b, "\n- %s", f.Message)
		}
	}
	return b.String()
}

// IsStatus says whether err is the API's answer with that status.
func IsStatus(err error, status int) bool {
	var refused *APIError
	return errors.As(err, &refused) && refused.Status == status
}

type response struct {
	status int
	header http.Header
	body   []byte
}

type request struct {
	method string
	path   string
	header map[string]string
	body   any
	// retry is set where sending the same request again cannot do a thing twice: a read, or a create under one
	// idempotency key.
	retry bool
}

func (c *Client) send(ctx context.Context, r request) (*response, error) {
	var payload []byte
	if r.body != nil {
		var err error
		if payload, err = json.Marshal(r.body); err != nil {
			return nil, err
		}
	}
	attempts := 1
	if r.retry {
		attempts = 4
	}
	var last error
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			if err := sleep(ctx, time.Duration(attempt)*c.poll); err != nil {
				return nil, err
			}
		}
		res, err := c.once(ctx, r, payload, false)
		if err == nil && res.status != http.StatusBadGateway && res.status != http.StatusServiceUnavailable &&
			res.status != http.StatusGatewayTimeout {
			return res, nil
		}
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, errRedirect) {
				return nil, err
			}
			last = err
		} else {
			last = refusal(res)
		}
	}
	return nil, last
}

func (c *Client) once(ctx context.Context, r request, payload []byte, retried bool) (*response, error) {
	token, err := c.bearer(ctx)
	if err != nil {
		return nil, err
	}
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, c.base+r.path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for name, value := range r.header {
		req.Header.Set(name, value)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	read, err := io.ReadAll(io.LimitReader(res.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode == http.StatusUnauthorized && !retried {
		c.mu.Lock()
		c.token = ""
		c.mu.Unlock()
		return c.once(ctx, r, payload, true)
	}
	return &response{status: res.StatusCode, header: res.Header, body: read}, nil
}

func (c *Client) bearer(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.expires) {
		return c.token, nil
	}
	var form url.Values
	if c.oidc != nil {
		subjectToken, err := c.resolveOIDCSubjectToken(ctx)
		if err != nil {
			return "", fmt.Errorf("resolving OIDC subject token for service principal %s: %w", c.clientID, err)
		}
		form = url.Values{
			"grant_type":         {oidcTokenExchangeGrant},
			"subject_token_type": {oidcJwtTokenType},
			"subject_token":      {subjectToken},
			"client_id":          {c.clientID},
		}
	} else {
		form = url.Values{"grant_type": {"client_credentials"}, "client_id": {c.clientID}, "client_secret": {c.clientSecret}}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/v1/auth/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	res, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("signing in as the service principal: %w", err)
	}
	defer res.Body.Close()
	read, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("signing in as the service principal %s: %w", c.clientID,
			refusal(&response{status: res.StatusCode, body: read}))
	}
	var granted struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(read, &granted); err != nil || granted.AccessToken == "" {
		return "", fmt.Errorf("signing in as the service principal %s: the token endpoint answered without an access_token", c.clientID)
	}
	lifetime := time.Duration(granted.ExpiresIn) * time.Second
	// Taken again a minute early, so a token never expires between this check and the call it signs.
	c.token, c.expires = granted.AccessToken, time.Now().Add(lifetime-time.Minute)
	return c.token, nil
}

func (c *Client) resolveOIDCSubjectToken(ctx context.Context) (string, error) {
	if c.oidc.token != "" {
		return strings.TrimSpace(c.oidc.token), nil
	}
	if c.oidc.tokenFile != "" {
		raw, err := os.ReadFile(c.oidc.tokenFile)
		if err != nil {
			return "", fmt.Errorf("reading oidc_token_file: %w", err)
		}
		tok := strings.TrimSpace(string(raw))
		if tok == "" {
			return "", fmt.Errorf("oidc_token_file is empty")
		}
		return tok, nil
	}
	u, err := url.Parse(c.oidc.requestURL)
	if err != nil {
		return "", err
	}
	if c.oidc.audience != "" {
		q := u.Query()
		q.Set("audience", c.oidc.audience)
		u.RawQuery = q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.oidc.requestToken)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.userAgent)
	res, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("OIDC token endpoint answered HTTP %d", res.StatusCode)
	}
	var parsed struct {
		Value string `json:"value"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("OIDC token endpoint did not answer with JSON: %w", err)
	}
	if tok := strings.TrimSpace(parsed.Value); tok != "" {
		return tok, nil
	}
	if tok := strings.TrimSpace(parsed.Token); tok != "" {
		return tok, nil
	}
	return "", fmt.Errorf("OIDC token endpoint answered without a token value")
}

func refusal(r *response) error {
	refused := &APIError{Status: r.status}
	_ = json.Unmarshal(r.body, refused)
	refused.Status = r.status
	return refused
}

func sleep(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Resource is a desired-state resource as the API answers it: its settings in the canonical shape, kept as the API
// wrote them so a JSON value reads back as the same text.
type Resource struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Owner    string          `json:"owner"`
	State    string          `json:"state"`
	ETag     string          `json:"etag"`
	Settings json.RawMessage `json:"settings"`
}

func (r *Resource) canonical() map[string]any {
	var out map[string]any
	_ = decode(r.Settings, &out)
	return out
}

func decode(raw []byte, into any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return d.Decode(into)
}

// Write is a create's or an update's body.
type Write struct {
	Name     string         `json:"name,omitempty"`
	Settings map[string]any `json:"settings"`
	Secrets  []SecretValue  `json:"secrets,omitempty"`
}

// SecretValue is a secret's value by its key path in the resource: env.STRIPE_KEY, registry.credentials.
type SecretValue struct {
	Address string `json:"address"`
	Value   string `json:"value"`
}

func (c *Client) collection(project, key string) string {
	return "/v1/blueprints/projects/" + url.PathEscape(project) + "/resources/" + url.PathEscape(key)
}

func (c *Client) item(project, key, reference string) string {
	return c.collection(project, key) + "/" + url.PathEscape(reference)
}

func decodeResource(r *response) (*Resource, error) {
	var resource Resource
	if err := json.Unmarshal(r.body, &resource); err != nil {
		return nil, fmt.Errorf("the API answered with a resource that is not JSON: %w", err)
	}
	if tag := r.header.Get("ETag"); tag != "" {
		resource.ETag = tag
	}
	return &resource, nil
}

func (c *Client) answer(r *response, err error, ok ...int) (*Resource, error) {
	if err != nil {
		return nil, err
	}
	for _, status := range ok {
		if r.status == status {
			return decodeResource(r)
		}
	}
	return nil, refusal(r)
}

// Read reads a resource by id or name; nil when there is none.
func (c *Client) Read(ctx context.Context, project, key, reference string) (*Resource, error) {
	r, err := c.send(ctx, request{method: http.MethodGet, path: c.item(project, key, reference), retry: true})
	if err == nil && r.status == http.StatusNotFound {
		return nil, nil
	}
	return c.answer(r, err, http.StatusOK)
}

// Create creates a resource recorded as Terraform's under the configured owner label.
func (c *Client) Create(ctx context.Context, project, key, idempotencyKey string, body Write) (*Resource, error) {
	r, err := c.send(ctx, request{method: http.MethodPost, path: c.collection(project, key), body: body, retry: true,
		header: map[string]string{"Hostport-Owner": c.owner, "Idempotency-Key": idempotencyKey}})
	return c.answer(r, err, http.StatusCreated, http.StatusOK)
}

// Update writes what changed, refused when the resource changed since etag was read or has another owner.
func (c *Client) Update(ctx context.Context, project, key, id, etag string, body Write) (*Resource, error) {
	r, err := c.send(ctx, request{method: http.MethodPut, path: c.item(project, key, id), body: body,
		header: map[string]string{"Hostport-Owner": c.owner, "If-Match": etag}})
	return c.answer(r, err, http.StatusOK)
}

// Import records an unowned resource as Terraform's, refused when it has another owner.
func (c *Client) Import(ctx context.Context, project, key, reference string) (*Resource, error) {
	r, err := c.send(ctx, request{method: http.MethodPost, path: c.item(project, key, reference) + "/import",
		header: map[string]string{"Hostport-Owner": c.owner}})
	return c.answer(r, err, http.StatusOK)
}

// importedAs refuses an import's answer unless it is the resource asked for, now owned by this configuration. The
// state is written from the answer, so one about another resource, or one the API did not record as this owner's,
// would have Terraform manage what it was not given.
func (c *Client) importedAs(imported *Resource, reference string, byName bool) error {
	asked := imported.Name == reference
	if !byName {
		asked = strings.EqualFold(imported.ID, reference)
	}
	if !uuidPattern.MatchString(imported.ID) || !asked {
		return fmt.Errorf("the import of %s answered with another resource (%q, id %q), so it was not taken into the state",
			reference, imported.Name, imported.ID)
	}
	if imported.Owner != c.owner {
		return fmt.Errorf("the import of %s answered with it owned by %q, not %s, so it was not taken into the state", reference,
			imported.Owner, c.owner)
	}
	return nil
}

// Operation is a long-running action, such as a delete, as GET /v1/operations/{id} answers it.
type Operation struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
	Step   struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"step"`
	Error *struct {
		Code   string `json:"code"`
		Detail string `json:"detail"`
	} `json:"error"`
}

// Delete asks for the resource's delete and waits for it to finish.
func (c *Client) Delete(ctx context.Context, project, key, id, etag string) error {
	r, err := c.send(ctx, request{method: http.MethodDelete, path: c.item(project, key, id),
		header: map[string]string{"Hostport-Owner": c.owner, "If-Match": etag}})
	if err != nil {
		return err
	}
	switch r.status {
	case http.StatusNotFound, http.StatusNoContent:
		return nil
	case http.StatusAccepted:
		return c.follow(ctx, r.body)
	}
	return refusal(r)
}

// follow waits for the operation a 202 answered with.
func (c *Client) follow(ctx context.Context, body []byte) error {
	var operation Operation
	if err := json.Unmarshal(body, &operation); err != nil || operation.ID == "" {
		return fmt.Errorf("the delete was accepted without an operation to follow")
	}
	return c.WaitOperation(ctx, operation.ID)
}

// WaitOperation waits until the operation finishes (or a delete enters backup retention), and fails when it fails,
// is canceled or waits on someone.
func (c *Client) WaitOperation(ctx context.Context, id string) error {
	for {
		r, err := c.send(ctx, request{method: http.MethodGet, path: "/v1/operations/" + url.PathEscape(id), retry: true})
		if err != nil {
			return err
		}
		if r.status != http.StatusOK {
			return refusal(r)
		}
		var operation Operation
		if err := json.Unmarshal(r.body, &operation); err != nil {
			return fmt.Errorf("operation %s: %w", id, err)
		}
		switch operation.Status {
		case "succeeded":
			return nil
		case "running":
			// A database delete with backups stays running at step "retained" until the 7-day retention window purges;
			// teardown, billing stop, detach and release have already committed.
			if operation.Step.Code == "retained" && (operation.Kind == "" || operation.Kind == "delete") {
				return nil
			}
		case "failed", "canceled":
			detail := operation.Step.Message
			if operation.Error != nil && operation.Error.Detail != "" {
				detail = operation.Error.Detail
			}
			return fmt.Errorf("operation %s %s: %s", id, operation.Status, detail)
		case "action_required":
			return fmt.Errorf("operation %s waits on an action in the portal: %s", id, operation.Step.Message)
		}
		if err := sleep(ctx, c.poll); err != nil {
			return err
		}
	}
}

var settling = map[string]bool{"Requested": true, "Placing": true, "Provisioning": true, "Executing": true, "Verifying": true}

// Settle reads the resource until it is no longer being placed or changed, and fails when it ends Failed.
func (c *Client) Settle(ctx context.Context, project, key string, resource *Resource) (*Resource, error) {
	for settling[resource.State] {
		if err := sleep(ctx, c.poll); err != nil {
			return resource, err
		}
		read, err := c.Read(ctx, project, key, resource.ID)
		if err != nil {
			return resource, err
		}
		if read == nil {
			return resource, fmt.Errorf("%s was deleted while it was being placed", resource.Name)
		}
		resource = read
	}
	if resource.State == "Failed" {
		return resource, fmt.Errorf("%s failed; the portal's activity for it says why", resource.Name)
	}
	return resource, nil
}

// Located is a resource's project and type, found from its id alone.
type Located struct {
	ProjectID string `json:"projectId"`
	Type      string `json:"type"`
	Name      string `json:"name"`
}

// Locate finds the project and type of a resource by its id; nil when there is none.
func (c *Client) Locate(ctx context.Context, id string) (*Located, error) {
	r, err := c.send(ctx, request{method: http.MethodGet, path: "/v1/resources/" + url.PathEscape(id), retry: true})
	if err != nil {
		return nil, err
	}
	if r.status == http.StatusNotFound {
		return nil, nil
	}
	if r.status != http.StatusOK {
		return nil, refusal(r)
	}
	var located Located
	return &located, json.Unmarshal(r.body, &located)
}

// Project is a project as /v1/projects answers it.
type Project struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	Description       *string `json:"description"`
	DefaultRegionCode *string `json:"defaultRegionCode"`
}

func (c *Client) project(ctx context.Context, method, path string, body any, ok ...int) (*Project, error) {
	r, err := c.send(ctx, request{method: method, path: path, body: body, retry: method == http.MethodGet})
	if err != nil {
		return nil, err
	}
	if method == http.MethodGet && r.status == http.StatusNotFound {
		return nil, nil
	}
	for _, status := range ok {
		if r.status == status {
			var project Project
			return &project, json.Unmarshal(r.body, &project)
		}
	}
	return nil, refusal(r)
}
