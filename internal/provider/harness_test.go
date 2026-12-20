package provider

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// harness drives the provider as Terraform does, over protocol 6, against a fake API. Proposed new states are made
// as Terraform core makes them, so the plans are the provider's own.
type harness struct {
	t       *testing.T
	ctx     context.Context
	server  tfprotov6.ProviderServer
	api     *fakeAPI
	schemas map[string]*tfprotov6.Schema
}

// instance is one resource as Terraform holds it between commands: its state and the provider's private data.
type instance struct {
	typeName string
	state    map[string]any
	private  []byte
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	h := &harness{t: t, ctx: context.Background(), api: newFakeAPI(t)}
	server, err := providerserver.NewProtocol6WithError(&hostportProvider{version: "test", poll: time.Millisecond})()
	if err != nil {
		t.Fatal(err)
	}
	h.server = server
	schemas, err := server.GetProviderSchema(h.ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	noErrors(t, "the provider's schema", schemas.Diagnostics)
	h.schemas = schemas.ResourceSchemas
	diags := h.configure("1.11.0", map[string]any{"api_url": h.api.server.URL, "owner_label": "ci", "client_id": "sp-1",
		"client_secret": "sp-secret"})
	noErrors(t, "configuring the provider", diags)
	return h
}

func (h *harness) configure(version string, config map[string]any) []*tfprotov6.Diagnostic {
	schemas, _ := h.server.GetProviderSchema(h.ctx, &tfprotov6.GetProviderSchemaRequest{})
	resp, err := h.server.ConfigureProvider(h.ctx, &tfprotov6.ConfigureProviderRequest{
		TerraformVersion: version, Config: h.dynamic(schemas.Provider.ValueType(), config)})
	if err != nil {
		h.t.Fatal(err)
	}
	return resp.Diagnostics
}

func noErrors(t *testing.T, doing string, diags []*tfprotov6.Diagnostic) {
	t.Helper()
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			t.Fatalf("%s: %s: %s", doing, d.Summary, d.Detail)
		}
	}
}

func errorsOf(diags []*tfprotov6.Diagnostic) string {
	var b strings.Builder
	for _, d := range diags {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			b.WriteString(d.Summary + ": " + d.Detail + "\n")
		}
	}
	return b.String()
}

func (h *harness) dynamic(t tftypes.Type, v map[string]any) *tfprotov6.DynamicValue {
	h.t.Helper()
	var value any
	if v != nil {
		value = v
	}
	raw, err := tfValue(t, value)
	if err != nil {
		h.t.Fatal(err)
	}
	dv, err := tfprotov6.NewDynamicValue(t, raw)
	if err != nil {
		h.t.Fatal(err)
	}
	return &dv
}

func (h *harness) decode(typeName string, dv *tfprotov6.DynamicValue) map[string]any {
	h.t.Helper()
	if dv == nil {
		return nil
	}
	raw, err := dv.Unmarshal(h.schemas[typeName].ValueType())
	if err != nil {
		h.t.Fatal(err)
	}
	v, err := goValue(raw)
	if err != nil {
		h.t.Fatal(err)
	}
	return object(v)
}

// proposed is Terraform core's proposed new state: the configuration, with a computed attribute it leaves null taken
// from the prior state, and each write-only attribute null. An optional nested attribute it leaves null whose prior
// value holds a child that is not computed stays null: core takes such a value to have come from configuration
// (objchange's optionalValueNotComputable).
func proposed(attributes []*tfprotov6.SchemaAttribute, config, prior map[string]any) map[string]any {
	if config == nil {
		return nil
	}
	out := map[string]any{}
	for _, a := range attributes {
		c, p := config[a.Name], prior[a.Name]
		switch {
		case a.WriteOnly:
			out[a.Name] = nil
		case a.NestedType != nil && c != nil && a.NestedType.Nesting == tfprotov6.SchemaObjectNestingModeSingle:
			out[a.Name] = proposed(a.NestedType.Attributes, object(c), object(p))
		case a.NestedType != nil && c != nil:
			items := []any{}
			for i, item := range list(c) {
				var before map[string]any
				if i < len(list(p)) {
					before = object(list(p)[i])
				}
				items = append(items, proposed(a.NestedType.Attributes, object(item), before))
			}
			out[a.Name] = items
		case c == nil && a.Computed && a.Optional && a.NestedType != nil && holdsNotComputed(a.NestedType.Attributes, p):
			out[a.Name] = nil
		case c == nil && a.Computed:
			out[a.Name] = p
		default:
			out[a.Name] = c
		}
	}
	return out
}

func holdsNotComputed(attributes []*tfprotov6.SchemaAttribute, value any) bool {
	if items, ok := value.([]any); ok {
		for _, item := range items {
			if holdsNotComputed(attributes, item) {
				return true
			}
		}
		return false
	}
	o := object(value)
	for _, a := range attributes {
		v, ok := o[a.Name]
		if !ok || v == nil {
			continue
		}
		if !a.Computed || a.NestedType != nil && holdsNotComputed(a.NestedType.Attributes, v) {
			return true
		}
	}
	return false
}

// plan is terraform plan for one resource: nil prior to create one.
func (h *harness) plan(typeName string, prior *instance, config map[string]any) (*tfprotov6.PlanResourceChangeResponse, map[string]any) {
	h.t.Helper()
	schema := h.schemas[typeName]
	var priorState map[string]any
	var priorPrivate []byte
	if prior != nil {
		priorState, priorPrivate = prior.state, prior.private
	}
	resp, err := h.server.PlanResourceChange(h.ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         typeName,
		PriorState:       h.dynamic(schema.ValueType(), priorState),
		ProposedNewState: h.dynamic(schema.ValueType(), proposed(schema.Block.Attributes, config, priorState)),
		Config:           h.dynamic(schema.ValueType(), config),
		PriorPrivate:     priorPrivate,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return resp, h.decode(typeName, resp.PlannedState)
}

// apply is terraform apply for one resource: plan, then apply what was planned. A nil config destroys it.
func (h *harness) apply(typeName string, prior *instance, config map[string]any) (*instance, []*tfprotov6.Diagnostic) {
	h.t.Helper()
	schema := h.schemas[typeName]
	planned, plannedState := h.plan(typeName, prior, config)
	if errorsOf(planned.Diagnostics) != "" {
		return prior, planned.Diagnostics
	}
	var priorState map[string]any
	if prior != nil {
		priorState = prior.state
	}
	resp, err := h.server.ApplyResourceChange(h.ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName:       typeName,
		PriorState:     h.dynamic(schema.ValueType(), priorState),
		PlannedState:   h.dynamic(schema.ValueType(), plannedState),
		Config:         h.dynamic(schema.ValueType(), config),
		PlannedPrivate: planned.PlannedPrivate,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return &instance{typeName: typeName, state: h.decode(typeName, resp.NewState), private: resp.Private}, resp.Diagnostics
}

func (h *harness) mustApply(typeName string, prior *instance, config map[string]any) *instance {
	h.t.Helper()
	applied, diags := h.apply(typeName, prior, config)
	noErrors(h.t, "applying "+typeName, diags)
	return applied
}

// refresh is the read before a plan.
func (h *harness) refresh(i *instance) (*instance, []*tfprotov6.Diagnostic) {
	h.t.Helper()
	resp, err := h.server.ReadResource(h.ctx, &tfprotov6.ReadResourceRequest{
		TypeName: i.typeName, CurrentState: h.dynamic(h.schemas[i.typeName].ValueType(), i.state), Private: i.private})
	if err != nil {
		h.t.Fatal(err)
	}
	return &instance{typeName: i.typeName, state: h.decode(i.typeName, resp.NewState), private: resp.Private}, resp.Diagnostics
}

func (h *harness) mustRefresh(i *instance) *instance {
	h.t.Helper()
	read, diags := h.refresh(i)
	noErrors(h.t, "reading "+i.typeName, diags)
	return read
}

// validate is terraform validate for one resource's config.
func (h *harness) validate(typeName string, config map[string]any) []*tfprotov6.Diagnostic {
	h.t.Helper()
	resp, err := h.server.ValidateResourceConfig(h.ctx, &tfprotov6.ValidateResourceConfigRequest{
		TypeName: typeName, Config: h.dynamic(h.schemas[typeName].ValueType(), config)})
	if err != nil {
		h.t.Fatal(err)
	}
	return resp.Diagnostics
}

// importID is an import {} block's import followed by its read.
func (h *harness) importID(typeName, id string) (*instance, []*tfprotov6.Diagnostic) {
	h.t.Helper()
	resp, err := h.server.ImportResourceState(h.ctx, &tfprotov6.ImportResourceStateRequest{TypeName: typeName, ID: id})
	if err != nil {
		h.t.Fatal(err)
	}
	if errorsOf(resp.Diagnostics) != "" {
		return nil, resp.Diagnostics
	}
	imported := resp.ImportedResources[0]
	return h.refresh(&instance{typeName: typeName, state: h.decode(typeName, imported.State), private: imported.Private})
}

// unchanged says whether a plan from i with config changes nothing.
func (h *harness) unchanged(i *instance, config map[string]any) (bool, string) {
	h.t.Helper()
	resp, planned := h.plan(i.typeName, i, config)
	if e := errorsOf(resp.Diagnostics); e != "" {
		return false, e
	}
	before, _ := json.Marshal(i.state)
	after, _ := json.Marshal(planned)
	if string(before) != string(after) || len(resp.RequiresReplace) > 0 {
		return false, "prior:   " + string(before) + "\nplanned: " + string(after)
	}
	return true, ""
}

func (h *harness) destroy(i *instance) []*tfprotov6.Diagnostic {
	h.t.Helper()
	schema := h.schemas[i.typeName]
	resp, err := h.server.ApplyResourceChange(h.ctx, &tfprotov6.ApplyResourceChangeRequest{
		TypeName:       i.typeName,
		PriorState:     h.dynamic(schema.ValueType(), i.state),
		PlannedState:   h.dynamic(schema.ValueType(), nil),
		Config:         h.dynamic(schema.ValueType(), nil),
		PlannedPrivate: i.private,
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return resp.Diagnostics
}
