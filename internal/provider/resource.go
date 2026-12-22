package provider

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/hostport/terraform-provider-hostport/internal/schema"
)

// typeResource is the shared implementation for every generated resource type: its attributes and API routes come from
// the schema type definition.
type typeResource struct {
	t      schema.Type
	client *Client
}

var (
	_ resource.ResourceWithConfigure   = (*typeResource)(nil)
	_ resource.ResourceWithImportState = (*typeResource)(nil)
)

func (r *typeResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = r.t.Name()
}

func (r *typeResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attrs := attributes(r.t.Fields, false)
	attrs["id"] = rschema.StringAttribute{Computed: true, Description: "The resource's id.",
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
	attrs["project_id"] = rschema.StringAttribute{Required: true, Description: "The project the resource is in.",
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}
	attrs["name"] = rschema.StringAttribute{Required: true, Description: "Unique in the project and set at create.",
		PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}
	if r.t.Singleton != "" {
		attrs["name"] = rschema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(r.t.Singleton),
			Description:   fmt.Sprintf("A project holds one %s, and it is named %s.", r.t.Display, r.t.Singleton),
			Validators:    []validator.String{oneName{display: r.t.Display, name: r.t.Singleton}},
			PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}
	}
	attrs["owner"] = rschema.StringAttribute{Computed: true,
		Description:   "What manages the resource: terraform/<owner_label> once this provider creates or imports it.",
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
	attrs["state"] = rschema.StringAttribute{Computed: true, Description: "The resource's state, such as Active or Degraded."}
	resp.Schema = rschema.Schema{
		Description: fmt.Sprintf("A Hostport %s, managed through the desired-state API.", r.t.Display),
		Attributes:  attrs,
	}
}

func (r *typeResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if client, ok := req.ProviderData.(*Client); ok {
		r.client = client
	}
}

const privateKey = "hostport"

// private is what the provider keeps beside the state, never shown in a plan: the ETag a write must match,
// which secrets the resource holds a value for, and whether the next read follows an import.
type private struct {
	ETag     string   `json:"etag"`
	Held     []string `json:"held,omitempty"`
	Imported bool     `json:"imported,omitempty"`
}

type privateGetter interface {
	GetKey(context.Context, string) ([]byte, diag.Diagnostics)
}

type privateSetter interface {
	SetKey(context.Context, string, []byte) diag.Diagnostics
}

func readPrivate(ctx context.Context, from privateGetter, diags *diag.Diagnostics) private {
	var p private
	raw, d := from.GetKey(ctx, privateKey)
	diags.Append(d...)
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &p)
	}
	return p
}

func writePrivate(ctx context.Context, to privateSetter, p private, diags *diag.Diagnostics) {
	raw, _ := json.Marshal(p)
	diags.Append(to.SetKey(ctx, privateKey, raw)...)
}

func (p private) held() map[string]bool {
	out := map[string]bool{}
	for _, address := range p.Held {
		out[address] = true
	}
	return out
}

func (r *typeResource) privateOf(live *Resource, imported bool) private {
	addresses := map[string]bool{}
	held(r.t.Fields, live.canonical(), "", addresses)
	return private{ETag: live.ETag, Held: sortedKeys(toAny(addresses)), Imported: imported}
}

func toAny(m map[string]bool) map[string]any {
	out := make(map[string]any, len(m))
	for key, value := range m {
		out[key] = value
	}
	return out
}

func values(ctx context.Context, diags *diag.Diagnostics, raws ...tftypes.Value) []map[string]any {
	out := make([]map[string]any, len(raws))
	for i, raw := range raws {
		value, err := goValue(raw)
		if err != nil {
			diags.AddError("Reading the configuration", err.Error())
			return nil
		}
		out[i] = object(value)
	}
	return out
}

// shaped is the live resource as Terraform holds it, before a plan or a prior state decides which of it to keep.
func (r *typeResource) shaped(project string, live *Resource) map[string]any {
	out := terraformShape(r.t.Fields, live.Settings)
	out["id"], out["project_id"], out["name"], out["owner"], out["state"] = live.ID, project, live.Name, live.Owner, live.State
	return out
}

func setState(ctx context.Context, state *tfsdk.State, value map[string]any, diags *diag.Diagnostics) {
	raw, err := tfValue(state.Schema.Type().TerraformType(ctx), value)
	if err != nil {
		diags.AddError("Writing the state", err.Error())
		return
	}
	state.Raw = raw
}

func (r *typeResource) where(name string) string {
	return fmt.Sprintf("%s %s", r.t.Display, name)
}

func (r *typeResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !r.configured(&resp.Diagnostics) {
		return
	}
	v := values(ctx, &resp.Diagnostics, req.Config.Raw, req.Plan.Raw)
	if v == nil {
		return
	}
	config, plan := v[0], v[1]
	project, name := plan["project_id"].(string), plan["name"].(string)
	settings := canonicalShape(r.t.Fields, config)
	secrets := secretWrite{create: true}.collect(r.t.Fields, config, nil, plan, "", false)

	created, err := r.client.Create(ctx, project, r.t.Key, idempotencyKey(), Write{Name: name, Settings: settings, Secrets: secrets})
	var deferred map[string]bool
	if afterCreate := writtenAfterCreate(err); afterCreate != nil {
		// What the API writes only once the resource exists is left out of the create and written by an update after.
		deferred = afterCreate
		first, firstSecrets := map[string]any{}, []SecretValue(nil)
		for key, value := range settings {
			if !deferred[key] {
				first[key] = value
			}
		}
		for _, secret := range secrets {
			if !deferred[topKey(secret.Address)] {
				firstSecrets = append(firstSecrets, secret)
			}
		}
		created, err = r.client.Create(ctx, project, r.t.Key, idempotencyKey(), Write{Name: name, Settings: first, Secrets: firstSecrets})
	}
	if err != nil {
		resp.Diagnostics.AddError("Creating "+r.where(name), err.Error())
		return
	}

	live, err := r.client.Settle(ctx, project, r.t.Key, created)
	if err == nil && deferred != nil {
		var rest []SecretValue
		for _, secret := range secrets {
			if deferred[topKey(secret.Address)] {
				rest = append(rest, secret)
			}
		}
		live, err = r.writeDeferred(ctx, project, live, deferred, settings, rest)
	}
	// Once the resource exists it goes into the state even when what follows failed, so Terraform replaces it
	// rather than losing track of it.
	r.applied(ctx, &resp.State, resp.Private, project, plan, live, err, &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Creating "+r.where(name), err.Error())
	}
}

// writeDeferred applies settings that can only be written once the resource exists, retrying transient post-create
// convergence refusals (such as an app's HTTP edge serving state not yet mirrored to core for analytics, a server-side
// ETag bump while side state initializes, or a 502/503/504 from an initializing dependency).
func (r *typeResource) writeDeferred(ctx context.Context, project string, live *Resource, deferred map[string]bool,
	settings map[string]any, secrets []SecretValue) (*Resource, error) {
	// Up to 15 retries (~72.5s at the 5s production poll) covers regional HTTP edge mirror and directory sync cycles.
	const maxRetries = 15
	for attempt := 0; ; attempt++ {
		updated, err := r.client.Update(ctx, project, r.t.Key, live.ID, live.ETag, Write{Settings: settings, Secrets: secrets})
		if err == nil {
			return r.client.Settle(ctx, project, r.t.Key, updated)
		}
		if !shouldRetryDeferred(err, deferred, live, settings) || attempt >= maxRetries {
			return live, err
		}
		delay := r.client.poll
		if attempt == 0 && delay > time.Millisecond {
			delay /= 2
		}
		if err := sleep(ctx, delay); err != nil {
			return live, err
		}
		refreshed, readErr := r.client.Read(ctx, project, r.t.Key, live.ID)
		if readErr != nil {
			return live, readErr
		}
		if refreshed == nil {
			return live, fmt.Errorf("%s was deleted while its post-create settings were being applied", live.Name)
		}
		live = refreshed
	}
}

func shouldRetryDeferred(err error, deferred map[string]bool, live *Resource, settings map[string]any) bool {
	if IsStatus(err, http.StatusPreconditionFailed) || IsStatus(err, http.StatusBadGateway) ||
		IsStatus(err, http.StatusServiceUnavailable) || IsStatus(err, http.StatusGatewayTimeout) {
		return true
	}
	if !deferred["analytics"] || !isAnalyticsGateClosed(err) {
		return false
	}
	// A private app is never served through the HTTP edge, so retrying gate_closed cannot converge.
	if pub, ok := live.canonical()["public"].(bool); ok && !pub {
		return false
	}
	if pub, ok := settings["public"].(bool); ok && !pub {
		return false
	}
	return true
}

func isAnalyticsGateClosed(err error) bool {
	var refused *APIError
	if !errors.As(err, &refused) {
		return false
	}
	if refused.Status != http.StatusUnprocessableEntity && refused.Status != http.StatusConflict {
		return false
	}
	return refused.Code == "gate_closed" ||
		strings.Contains(strings.ToLower(refused.Detail), "not yet served through the http edge")
}

// applied writes the state an apply leaves: the plan, with what it knew only after apply taken from the resource; or,
// when the apply failed after a write, the resource as it is.
func (r *typeResource) applied(ctx context.Context, state *tfsdk.State, to privateSetter, project string, plan map[string]any,
	live *Resource, failed error, diags *diag.Diagnostics) {
	shaped := r.shaped(project, live)
	if failed != nil {
		setState(ctx, state, projectState(r.t.Fields, shaped, plan, false), diags)
	} else {
		setState(ctx, state, object(fill(plan, shaped)), diags)
	}
	writePrivate(ctx, to, r.privateOf(live, false), diags)
}

// writtenAfterCreate names the top-level keys of a create's refusal when each of its findings is one the API writes
// only once the resource exists; nil for any other answer.
func writtenAfterCreate(err error) map[string]bool {
	var refused *APIError
	if !errors.As(err, &refused) || refused.Status != http.StatusUnprocessableEntity || len(refused.Findings) == 0 {
		return nil
	}
	keys := map[string]bool{}
	for _, f := range refused.Findings {
		rest, ok := strings.CutPrefix(f.Path, "settings.")
		if f.Code != "written_after_create" || !ok {
			return nil
		}
		keys[topKey(rest)] = true
	}
	return keys
}

func topKey(path string) string {
	key, _, _ := strings.Cut(path, ".")
	return key
}

func idempotencyKey() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "terraform-" + hex.EncodeToString(b)
}

func (r *typeResource) configured(diags *diag.Diagnostics) bool {
	if r.client == nil {
		diags.AddError("The provider is not configured", "Configure the hostport provider before managing resources.")
		return false
	}
	return true
}

func (r *typeResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	if !r.configured(&resp.Diagnostics) {
		return
	}
	v := values(ctx, &resp.Diagnostics, req.State.Raw)
	if v == nil {
		return
	}
	prior := v[0]
	p := readPrivate(ctx, req.Private, &resp.Diagnostics)
	project, id := prior["project_id"].(string), prior["id"].(string)
	live, err := r.client.Read(ctx, project, r.t.Key, id)
	if err != nil {
		resp.Diagnostics.AddError("Reading "+r.where(fmt.Sprint(prior["name"])), err.Error())
		return
	}
	if live == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	setState(ctx, &resp.State, projectState(r.t.Fields, r.shaped(project, live), prior, p.Imported), &resp.Diagnostics)
	writePrivate(ctx, resp.Private, r.privateOf(live, false), &resp.Diagnostics)
}

func projectState(fields []schema.Field, shaped, prior map[string]any, all bool) map[string]any {
	out := project(fields, shaped, prior, all)
	sameText(fields, out, prior)
	for _, key := range []string{"id", "project_id", "name", "owner", "state"} {
		out[key] = shaped[key]
	}
	return out
}

func (r *typeResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !r.configured(&resp.Diagnostics) {
		return
	}
	v := values(ctx, &resp.Diagnostics, req.Config.Raw, req.Plan.Raw, req.State.Raw)
	if v == nil {
		return
	}
	config, plan, prior := v[0], v[1], v[2]
	p := readPrivate(ctx, req.Private, &resp.Diagnostics)
	project, id, name := prior["project_id"].(string), prior["id"].(string), prior["name"].(string)
	settings := canonicalShape(r.t.Fields, config)
	secrets := secretWrite{held: p.held()}.collect(r.t.Fields, config, prior, plan, "", false)

	updated, err := r.client.Update(ctx, project, r.t.Key, id, p.ETag, Write{Settings: settings, Secrets: secrets})
	if IsStatus(err, http.StatusPreconditionFailed) {
		resp.Diagnostics.AddError("Updating "+r.where(name), name+" changed since Terraform read it, so nothing was "+
			"changed. Run terraform plan again to see what changed.")
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Updating "+r.where(name), err.Error())
		return
	}
	live, err := r.client.Settle(ctx, project, r.t.Key, updated)
	r.applied(ctx, &resp.State, resp.Private, project, plan, live, err, &resp.Diagnostics)
	if err != nil {
		resp.Diagnostics.AddError("Updating "+r.where(name), err.Error())
	}
}

func (r *typeResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if !r.configured(&resp.Diagnostics) {
		return
	}
	v := values(ctx, &resp.Diagnostics, req.State.Raw)
	if v == nil {
		return
	}
	prior := v[0]
	p := readPrivate(ctx, req.Private, &resp.Diagnostics)
	project, _ := prior["project_id"].(string)
	id, _ := prior["id"].(string)
	name := fmt.Sprint(prior["name"])
	if id == "" {
		return
	}
	etag := strings.TrimSpace(p.ETag)
	if etag == "" {
		// Terraform and OpenTofu pass empty PlannedPrivate when destroying a tainted resource; read the current
		// ETag so the server's If-Match and owner checks still run.
		live, err := r.client.Read(ctx, project, r.t.Key, id)
		if err != nil {
			resp.Diagnostics.AddError("Deleting "+r.where(name), err.Error())
			return
		}
		if live == nil {
			return
		}
		etag = live.ETag
	}
	err := r.client.Delete(ctx, project, r.t.Key, id, etag)
	if IsStatus(err, http.StatusPreconditionFailed) {
		resp.Diagnostics.AddError("Deleting "+r.where(name), name+" changed since Terraform read it, so it was not "+
			"deleted. Run terraform plan again to see what changed.")
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Deleting "+r.where(name), err.Error())
	}
}

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// ImportState imports by the resource's id, or by <project_id>/<name>, and records Terraform ownership.
func (r *typeResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !r.configured(&resp.Diagnostics) {
		return
	}
	summary := "Importing " + r.where(req.ID)
	var project, reference string
	byName := false
	if before, after, ok := strings.Cut(req.ID, "/"); ok && uuidPattern.MatchString(before) && after != "" {
		project, reference, byName = before, after, true
	} else if uuidPattern.MatchString(req.ID) {
		located, err := r.client.Locate(ctx, req.ID)
		switch {
		case err != nil:
			resp.Diagnostics.AddError(summary, err.Error())
			return
		case located == nil:
			resp.Diagnostics.AddError(summary, "No resource has the id "+req.ID+", or it is in a project you cannot read.")
			return
		case located.Type != r.t.ResourceType:
			resp.Diagnostics.AddError(summary, fmt.Sprintf("%s is a %s, not a %s. Import it as hostport_%s.", req.ID,
				located.Type, r.t.ResourceType, schema.Snake(located.Type)))
			return
		}
		project, reference = located.ProjectID, req.ID
	} else {
		resp.Diagnostics.AddError(summary, "Import by the resource's id, or by <project_id>/<name>.")
		return
	}

	imported, err := r.client.Import(ctx, project, r.t.Key, reference)
	if err == nil && imported == nil {
		err = fmt.Errorf("the import answered without the resource")
	}
	if err == nil {
		err = r.client.importedAs(imported, reference, byName)
	}
	if err != nil {
		resp.Diagnostics.AddError(summary, err.Error())
		return
	}
	setState(ctx, &resp.State, projectState(r.t.Fields, r.shaped(project, imported), nil, true), &resp.Diagnostics)
	writePrivate(ctx, resp.Private, r.privateOf(imported, true), &resp.Diagnostics)
}
