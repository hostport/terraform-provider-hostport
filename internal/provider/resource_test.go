package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func containerConfig(edit func(map[string]any)) map[string]any {
	config := map[string]any{
		"project_id": testProject, "name": "api", "image": "ghcr.io/acme/api:1", "port": 8080,
		"env":           map[string]any{"LOG_LEVEL": "info"},
		"secret_env_wo": map[string]any{"TOKEN": "tok_1"},
		"registry":      map[string]any{"host": "ghcr.io", "credentials_wo": "robot:pat_1"},
	}
	if edit != nil {
		edit(config)
	}
	return config
}

func mustJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func secretsOf(r recorded) map[string]string {
	out := map[string]string{}
	for _, s := range list(r.body["secrets"]) {
		out[object(s)["address"].(string)] = object(s)["value"].(string)
	}
	return out
}

func TestEveryTypeIsAResourceWithItsSecretsWriteOnly(t *testing.T) {
	h := newHarness(t)
	for _, typ := range Types {
		if h.schemas[typ.Name()] == nil {
			t.Errorf("%s has no resource %s", typ.Key, typ.Name())
		}
	}
	if h.schemas["hostport_project"] == nil {
		t.Error("hostport_project is missing")
	}

	attrs := func(typeName string) map[string]*tfprotov6.SchemaAttribute {
		out := map[string]*tfprotov6.SchemaAttribute{}
		var walk func(prefix string, list []*tfprotov6.SchemaAttribute)
		walk = func(prefix string, list []*tfprotov6.SchemaAttribute) {
			for _, a := range list {
				out[prefix+a.Name] = a
				if a.NestedType != nil {
					walk(prefix+a.Name+".", a.NestedType.Attributes)
				}
			}
		}
		walk("", h.schemas[typeName].Block.Attributes)
		return out
	}
	app, container, fn, worker, bus := attrs("hostport_app"), attrs("hostport_container"), attrs("hostport_function"),
		attrs("hostport_worker"), attrs("hostport_events_bus")
	for _, field := range []string{"plan", "idle_timeout_seconds", "requests_per_instance"} {
		for _, res := range []struct {
			name  string
			attrs map[string]*tfprotov6.SchemaAttribute
		}{{"hostport_app", app}, {"hostport_container", container}} {
			if a := res.attrs[field]; a == nil || !a.Optional || !a.Computed {
				t.Errorf("%s.%s is not optional and computed: %+v", res.name, field, a)
			}
		}
	}
	for _, res := range []struct {
		name  string
		attrs map[string]*tfprotov6.SchemaAttribute
		has   []string
		lacks []string
	}{
		{"hostport_container", container, []string{"plan", "telemetry.logs.enabled", "telemetry.logs.retention_days", "telemetry.traces.enabled", "telemetry.metrics.enabled"}, nil},
		{"hostport_function", fn, []string{"plan", "telemetry.logs.enabled", "telemetry.logs.retention_days", "telemetry.traces.enabled"}, []string{"telemetry.metrics.enabled"}},
		{"hostport_worker", worker, []string{"telemetry.logs.enabled", "telemetry.logs.retention_days", "telemetry.traces.enabled", "telemetry.metrics.enabled"}, nil},
	} {
		for _, field := range res.has {
			if a := res.attrs[field]; a == nil || !a.Optional || !a.Computed {
				t.Errorf("%s.%s is not optional and computed: %+v", res.name, field, a)
			}
		}
		for _, field := range res.lacks {
			if a := res.attrs[field]; a != nil {
				t.Errorf("%s should not expose %s: %+v", res.name, field, a)
			}
		}
	}
	for _, wo := range []*tfprotov6.SchemaAttribute{container["secret_env_wo"], container["registry.credentials_wo"],
		bus["sources.signing_secret_wo"]} {
		if wo == nil || !wo.WriteOnly || wo.Computed {
			t.Errorf("a secret is not a write-only attribute: %+v", wo)
		}
	}
	for _, version := range []string{"secret_env_wo_version", "registry.credentials_wo_version"} {
		if container[version] == nil || container[version].WriteOnly {
			t.Errorf("%s is not a version attribute kept in state", version)
		}
	}
	if bus["sources.signing_secret_wo_version"] == nil {
		t.Error("a child's secret has no version attribute")
	}
	if a := container["port"]; !a.Optional || !a.Computed {
		t.Errorf("an optional field with a server default is not optional and computed: %+v", a)
	}
	for _, name := range []string{"id", "owner", "state"} {
		if a := container[name]; !a.Computed || a.Optional {
			t.Errorf("%s is not read-only: %+v", name, a)
		}
	}
	if a := container["env"]; a.Computed {
		t.Error("env is computed, so a variable another tool added would read as one to remove")
	}
	if a := bus["sources.name"]; !a.Required {
		t.Error("a child's name is not required")
	}
}

func TestACreateSendsSecretsBesideTheSettingsAndKeepsThemOutOfStateAndPlan(t *testing.T) {
	h := newHarness(t)
	resp, planned := h.plan("hostport_container", nil, containerConfig(nil))
	noErrors(t, "planning", resp.Diagnostics)
	applied := h.mustApply("hostport_container", nil, containerConfig(nil))

	create := h.api.calls("POST", "/resources/containers")[0]
	if create.header.Get("Hostport-Owner") != "terraform/ci" || create.header.Get("Idempotency-Key") == "" {
		t.Errorf("the create's owner or idempotency key: %v", create.header)
	}
	want := map[string]string{"env.TOKEN": "tok_1", "registry.credentials": "robot:pat_1"}
	if got := secretsOf(create); !reflect.DeepEqual(got, want) {
		t.Errorf("secrets sent: %v, want %v", got, want)
	}
	settings := mustJSON(create.body["settings"])
	for _, stated := range []string{`{"name":"TOKEN","secret":true}`, `"credentials":{"secret":true}`, `{"name":"LOG_LEVEL","value":"info"}`} {
		if !strings.Contains(settings, stated) {
			t.Errorf("settings %s do not state %s", settings, stated)
		}
	}
	for _, where := range []string{settings, mustJSON(planned), mustJSON(applied.state), string(applied.private)} {
		if strings.Contains(where, "tok_1") || strings.Contains(where, "pat_1") {
			t.Fatalf("a secret's value is kept: %s", where)
		}
	}
	if applied.state["id"] == nil || applied.state["owner"] != "terraform/ci" || applied.state["state"] != "Active" {
		t.Errorf("state after create: %v", applied.state)
	}
	if ok, diff := h.unchanged(h.mustRefresh(applied), containerConfig(nil)); !ok {
		t.Errorf("a plan right after the create changes something:\n%s", diff)
	}
}

func TestACreateWritesWhatOnlyAnUpdateTakesOnceTheResourceExists(t *testing.T) {
	h := newHarness(t)
	h.api.afterCreate["sources"] = true
	config := map[string]any{
		"project_id": testProject, "name": "orders", "retention_hours": 24,
		"sources": []any{map[string]any{"name": "stripe", "provider": "stripe", "signing_secret_wo": "whsec_1"}},
	}
	applied := h.mustApply("hostport_events_bus", nil, config)

	creates := h.api.calls("POST", "/resources/events")
	if len(creates) != 2 || creates[1].body["settings"].(map[string]any)["sources"] != nil || creates[1].body["secrets"] != nil {
		t.Fatalf("the second create still states what only an update writes: %v", creates)
	}
	if creates[0].header.Get("Idempotency-Key") == creates[1].header.Get("Idempotency-Key") {
		t.Error("a different create was sent under the same idempotency key")
	}
	updates := h.api.calls("PUT", "")
	row := h.api.row("orders")
	if len(updates) != 1 || updates[0].header.Get("If-Match") == "" || updates[0].header.Get("Hostport-Owner") != "terraform/ci" {
		t.Fatalf("the update after the create: %v", updates)
	}
	if got := secretsOf(updates[0]); got["sources.stripe.signingSecret"] != "whsec_1" || row.values["sources.stripe.signingSecret"] != "whsec_1" {
		t.Errorf("the child's secret was not written: %v", got)
	}
	if len(list(applied.state["sources"])) != 1 || strings.Contains(mustJSON(applied.state), "whsec_1") {
		t.Errorf("state after the create: %v", applied.state)
	}
}

func TestAnUpdateMatchesTheETagAndOwnerAndSendsASecretOnlyWhenItMustBeWritten(t *testing.T) {
	h := newHarness(t)
	applied := h.mustRefresh(h.mustApply("hostport_container", nil, containerConfig(nil)))

	applied = h.mustRefresh(h.mustApply("hostport_container", applied, containerConfig(func(c map[string]any) { c["port"] = 9090 })))
	put := h.api.calls("PUT", "")[0]
	if put.header.Get("If-Match") == "" || put.header.Get("Hostport-Owner") != "terraform/ci" {
		t.Errorf("the update's If-Match or owner: %v", put.header)
	}
	if put.body["secrets"] != nil {
		t.Errorf("an update that changes no secret sends their values: %v", put.body["secrets"])
	}
	if h.api.row("api").settings["port"] != float64(9090) {
		t.Errorf("port was not written: %v", h.api.row("api").settings)
	}

	applied = h.mustRefresh(h.mustApply("hostport_container", applied, containerConfig(func(c map[string]any) {
		c["port"], c["secret_env_wo"], c["secret_env_wo_version"] = 9090, map[string]any{"TOKEN": "tok_2"}, 2
	})))
	if got := secretsOf(h.api.calls("PUT", "")[1]); !reflect.DeepEqual(got, map[string]string{"env.TOKEN": "tok_2"}) {
		t.Errorf("raising the version sent %v", got)
	}

	h.mustApply("hostport_container", applied, containerConfig(func(c map[string]any) {
		c["port"], c["secret_env_wo"], c["secret_env_wo_version"] = 9090, map[string]any{"TOKEN": "tok_2"}, 2
		c["registry"] = map[string]any{"host": "registry.example.test", "credentials_wo": "robot:pat_1"}
	}))
	if got := secretsOf(h.api.calls("PUT", "")[2]); !reflect.DeepEqual(got, map[string]string{"registry.credentials": "robot:pat_1"}) {
		t.Errorf("changing the registry beside its credentials sent %v", got)
	}
}

func TestAnUpdateToAResourceChangedSinceItWasReadIsRefused(t *testing.T) {
	h := newHarness(t)
	applied := h.mustRefresh(h.mustApply("hostport_container", nil, containerConfig(nil)))
	h.api.row("api").version++

	_, diags := h.apply("hostport_container", applied, containerConfig(func(c map[string]any) { c["port"] = 9090 }))
	if e := errorsOf(diags); !strings.Contains(e, "changed since Terraform read it") {
		t.Errorf("a stale ETag answered %q", e)
	}
	if h.api.row("api").settings["port"] != float64(8080) {
		t.Error("the refused update changed the resource")
	}
}

func TestAReadKeepsToWhatTheConfigurationManagesAndShowsItsDrift(t *testing.T) {
	h := newHarness(t)
	h.api.afterCreate = map[string]bool{}
	bus := map[string]any{"project_id": testProject, "name": "orders",
		"types": []any{map[string]any{"name": "order.paid"}}}
	applied := h.mustRefresh(h.mustApply("hostport_events_bus", nil, bus))
	container := h.mustRefresh(h.mustApply("hostport_container", nil, containerConfig(nil)))

	row := h.api.row("orders")
	row.settings["types"] = append(list(row.settings["types"]), map[string]any{"name": "order.refunded"})
	api := h.api.row("api")
	api.settings["env"] = append(list(api.settings["env"]), map[string]any{"name": "ADDED", "value": "elsewhere"})
	api.settings["instances"] = float64(5)
	if ok, diff := h.unchanged(h.mustRefresh(applied), bus); !ok {
		t.Errorf("a child added elsewhere reads as one to remove:\n%s", diff)
	}
	if ok, diff := h.unchanged(h.mustRefresh(container), containerConfig(nil)); !ok {
		t.Errorf("a variable added elsewhere, or a setting the configuration leaves out, reads as a change:\n%s", diff)
	}

	for _, entry := range list(api.settings["env"]) {
		if nameOf(entry) == "LOG_LEVEL" {
			object(entry)["value"] = "debug"
		}
	}
	if ok, _ := h.unchanged(h.mustRefresh(container), containerConfig(nil)); ok {
		t.Error("a managed variable changed elsewhere is not shown as drift")
	}

	h.api.mu.Lock()
	delete(h.api.rows, api.id)
	h.api.mu.Unlock()
	if gone := h.mustRefresh(container); gone.state != nil {
		t.Errorf("a resource deleted elsewhere stays in state: %v", gone.state)
	}
}

// A pool created with a default client not specified in configuration must plan no change after create.
func TestAListTheAPIFillsThatTheConfigurationLeavesOutPlansNoChange(t *testing.T) {
	h := newHarness(t)
	pool := map[string]any{"project_id": testProject, "name": "users"}
	applied := h.mustApply("hostport_iam_pool", nil, pool)
	h.api.row("users").settings["clients"] = []any{
		map[string]any{"name": "client", "type": "public", "grants": []any{"authorization_code"}}}

	if ok, diff := h.unchanged(h.mustRefresh(applied), pool); !ok {
		t.Errorf("a client the API made reads as a change:\n%s", diff)
	}
}

func TestAnEntryThatLeavesOutARequiredFieldIsRefused(t *testing.T) {
	h := newHarness(t)
	diags := h.validate("hostport_iam_pool", map[string]any{"project_id": testProject, "name": "users",
		"clients": []any{map[string]any{"name": "web", "grants": []any{"authorization_code"}}}})

	if e := errorsOf(diags); !strings.Contains(e, `"type" is required in each entry`) {
		t.Errorf("a client without its type is not refused: %q", e)
	}
}

// What Terraform core proposes for an optional nested attribute it computes is the state's value only when every child
// the state can hold is computed (see attributes).
func TestNoFieldInsideAComputedNestedAttributeIsOneOnlyTheConfigurationSets(t *testing.T) {
	h := newHarness(t)
	var check func(typeName, path string, attributes []*tfprotov6.SchemaAttribute, inComputed bool)
	check = func(typeName, path string, attributes []*tfprotov6.SchemaAttribute, inComputed bool) {
		for _, a := range attributes {
			if inComputed && !a.Computed && !a.WriteOnly {
				t.Errorf("%s: %s%s is inside a computed nested attribute and is not computed", typeName, path, a.Name)
			}
			if a.NestedType != nil {
				check(typeName, path+a.Name+".", a.NestedType.Attributes, inComputed || a.Optional && a.Computed)
			}
		}
	}
	for typeName, schema := range h.schemas {
		check(typeName, "", schema.Block.Attributes, false)
	}
}

func exportedContainer(project string) map[string]any {
	// Matches exported Terraform config: every setting, secrets as write-only variables, no _version.
	return map[string]any{
		"project_id": project, "name": "legacy", "image": "ghcr.io/acme/legacy:3", "port": 3000, "instances": 2,
		"env":           map[string]any{"MODE": "prod"},
		"secret_env_wo": map[string]any{"DB_PASSWORD": "from-a-variable"},
	}
}

func TestAnImportByIdOrByNameRecordsTerraformAndPlansNoChange(t *testing.T) {
	h := newHarness(t)
	settings := map[string]any{"image": "ghcr.io/acme/legacy:3", "port": 3000, "instances": 2,
		"env": []any{map[string]any{"name": "MODE", "value": "prod"}, map[string]any{"name": "DB_PASSWORD", "secret": true}}}
	row := h.api.add("containers", "legacy", "", settings)

	byID, diags := h.importID("hostport_container", row.id)
	noErrors(t, "importing by id", diags)
	if h.api.row("legacy").owner != "terraform/ci" || byID.state["owner"] != "terraform/ci" {
		t.Errorf("the import did not record Terraform: %v", byID.state)
	}
	if ok, diff := h.unchanged(byID, exportedContainer(testProject)); !ok {
		t.Errorf("the plan after an import by id changes something:\n%s", diff)
	}
	if puts := h.api.calls("PUT", ""); len(puts) != 0 {
		t.Errorf("an import wrote: %v", puts)
	}

	byName, diags := h.importID("hostport_container", testProject+"/legacy")
	noErrors(t, "importing by name", diags)
	if ok, diff := h.unchanged(byName, exportedContainer(testProject)); !ok {
		t.Errorf("the plan after an import by name changes something:\n%s", diff)
	}

	// Raising the version after the import sends the value the configuration gives.
	config := exportedContainer(testProject)
	config["secret_env_wo_version"] = 1
	h.mustApply("hostport_container", byName, config)
	if got := secretsOf(h.api.calls("PUT", "")[0]); got["env.DB_PASSWORD"] != "from-a-variable" {
		t.Errorf("the version raised after an import sent %v", got)
	}
}

func TestAnOnDemandAppRoundTripsScalingSettingsWithZeroDiff(t *testing.T) {
	h := newHarness(t)
	exported := func(idle, rpi int) map[string]any {
		return map[string]any{
			"project_id": testProject, "name": "e2e-web", "region": "se-sto", "plan": "Pay as you go",
			"instances": 1, "max_instances": 0, "port": 3000, "public": true,
			"idle_timeout_seconds": idle, "requests_per_instance": rpi,
			"source": map[string]any{"repository": "https://github.com/acme/web", "branch": "main", "auto_deploy": true},
		}
	}

	// Import an existing On-Demand app with scaling settings and confirm zero diff against its export.
	existing := h.api.add("apps", "e2e-web", "", map[string]any{
		"region": "se-sto", "plan": "Pay as you go", "instances": 1, "maxInstances": 0,
		"port": 3000, "public": true, "idleTimeoutSeconds": 600, "requestsPerInstance": 40,
		"source": map[string]any{"repository": "https://github.com/acme/web", "branch": "main", "autoDeploy": true},
	})
	imported, diags := h.importID("hostport_app", existing.id)
	noErrors(t, "importing on-demand app", diags)
	if ok, diff := h.unchanged(imported, exported(600, 40)); !ok {
		t.Errorf("plan after importing on-demand app has drift:\n%s", diff)
	}

	// Updating both On-Demand scaling fields sends camelCase keys and converges with zero diff.
	updated := h.mustRefresh(h.mustApply("hostport_app", imported, exported(1200, 80)))
	if row := h.api.row("e2e-web"); row.settings["idleTimeoutSeconds"] != float64(1200) || row.settings["requestsPerInstance"] != float64(80) {
		t.Errorf("on-demand settings were not written: %v", row.settings)
	}
	if ok, diff := h.unchanged(updated, exported(1200, 80)); !ok {
		t.Errorf("plan after updating on-demand app has drift:\n%s", diff)
	}

	// Creating a fresh On-Demand app sends both fields in the create settings and plans zero diff afterward.
	fresh := exported(900, 50)
	fresh["name"] = "fresh-web"
	created := h.mustRefresh(h.mustApply("hostport_app", nil, fresh))
	if row := h.api.row("fresh-web"); row.settings["idleTimeoutSeconds"] != float64(900) || row.settings["requestsPerInstance"] != float64(50) {
		t.Errorf("on-demand settings were not written at create: %v", row.settings)
	}
	if ok, diff := h.unchanged(created, fresh); !ok {
		t.Errorf("plan after creating on-demand app has drift:\n%s", diff)
	}
}

func TestAnImportPlansNoChangeAgainstAnExportThatLeavesOutAListOrWritesItEmpty(t *testing.T) {
	h := newHarness(t)
	db := h.api.add("databases", "db", "", map[string]any{"engine": "postgres", "version": "18", "region": "eu-north-1"})
	bus := h.api.add("events", "bus", "", map[string]any{"region": "eu-north-1", "sources": []any{}, "types": []any{}, "webhooks": []any{}})

	imported, diags := h.importID("hostport_database", db.id)
	noErrors(t, "importing the database", diags)
	exported := map[string]any{"project_id": testProject, "name": "db", "engine": "postgres", "version": "18", "region": "eu-north-1"}
	if ok, diff := h.unchanged(imported, exported); !ok {
		t.Errorf("the plan after importing a database with no custom roles changes something:\n%s", diff)
	}

	imported, diags = h.importID("hostport_events_bus", bus.id)
	noErrors(t, "importing the bus", diags)
	exported = map[string]any{"project_id": testProject, "name": "bus", "region": "eu-north-1",
		"sources": []any{}, "types": []any{}, "webhooks": []any{}}
	if ok, diff := h.unchanged(imported, exported); !ok {
		t.Errorf("the plan after importing a bus with empty lists changes something:\n%s", diff)
	}
}

func TestImportingSchedulerOrTelemetryCenterPlansNoChangeWhenHCLOmitsEmptyChildLists(t *testing.T) {
	h := newHarness(t)
	scheduler := h.api.add("scheduler", "scheduler", "", map[string]any{
		"region": "fi-hel", "plan": "Starter", "schedules": []any{}, "webhooks": []any{},
	})
	centre := h.api.add("observability", "observability-center", "", map[string]any{
		"region": "fi-hel", "alerts": []any{},
	})

	// Hand-written HCL omitting optional empty child lists must plan zero diff after import.
	importedSched, diags := h.importID("hostport_scheduler_clock", scheduler.id)
	noErrors(t, "importing the scheduler", diags)
	omittedSched := map[string]any{"project_id": testProject, "region": "fi-hel", "plan": "Starter"}
	if ok, diff := h.unchanged(importedSched, omittedSched); !ok {
		t.Errorf("importing scheduler with omitted schedules/webhooks planned a change:\n%s", diff)
	}
	// Explicit empty lists (as emitted by Terraform export) must also plan zero diff.
	explicitSched := map[string]any{"project_id": testProject, "region": "fi-hel", "plan": "Starter",
		"schedules": []any{}, "webhooks": []any{}}
	if ok, diff := h.unchanged(importedSched, explicitSched); !ok {
		t.Errorf("importing scheduler with explicit empty lists planned a change:\n%s", diff)
	}
	// A subsequent Read after someone adds a schedule in the portal must still ignore unmanaged entries and plan zero diff.
	h.api.row("scheduler").settings["schedules"] = []any{map[string]any{"name": "portal-only", "cron": "0 3 * * *"}}
	if ok, diff := h.unchanged(h.mustRefresh(importedSched), omittedSched); !ok {
		t.Errorf("portal-added schedule caused drift after import:\n%s", diff)
	}

	importedCentre, diags := h.importID("hostport_telemetry_center", centre.id)
	noErrors(t, "importing the observability center", diags)
	omittedCentre := map[string]any{"project_id": testProject, "region": "fi-hel"}
	if ok, diff := h.unchanged(importedCentre, omittedCentre); !ok {
		t.Errorf("importing telemetry center with omitted alerts planned a change:\n%s", diff)
	}
	explicitCentre := map[string]any{"project_id": testProject, "region": "fi-hel", "alerts": []any{}}
	if ok, diff := h.unchanged(importedCentre, explicitCentre); !ok {
		t.Errorf("importing telemetry center with explicit empty alerts planned a change:\n%s", diff)
	}

	// Removing a non-empty child list from HCL must still plan clearing it from state so Terraform stops managing it.
	centreWithAlert := h.api.add("observability", "observability-center", "", map[string]any{
		"region": "fi-hel", "alerts": []any{map[string]any{"name": "high-cpu", "signal": "cpu"}},
	})
	importedWithAlert, diags := h.importID("hostport_telemetry_center", centreWithAlert.id)
	noErrors(t, "importing center with alert", diags)
	_, planned := h.plan("hostport_telemetry_center", importedWithAlert, omittedCentre)
	if planned["alerts"] != nil {
		t.Errorf("omitting non-empty alerts in HCL kept %v in plan, want nil", planned["alerts"])
	}

	// On Create with alerts omitted (including Unknown proposed state as Terraform Core sends for Optional+Computed),
	// PlanResourceChange must resolve alerts to nil rather than leaving it unknown.
	centreSchema := h.schemas["hostport_telemetry_center"]
	proposedCreate := proposed(centreSchema.Block.Attributes, omittedCentre, nil)
	proposedCreate["alerts"] = unknown
	createPlanResp, err := h.server.PlanResourceChange(h.ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "hostport_telemetry_center",
		PriorState:       h.dynamic(centreSchema.ValueType(), nil),
		ProposedNewState: h.dynamic(centreSchema.ValueType(), proposedCreate),
		Config:           h.dynamic(centreSchema.ValueType(), omittedCentre),
	})
	if err != nil {
		t.Fatal(err)
	}
	noErrors(t, "planning create without alerts", createPlanResp.Diagnostics)
	if got := h.decode("hostport_telemetry_center", createPlanResp.PlannedState)["alerts"]; got != nil {
		t.Errorf("create plan without alerts got %v, want nil", got)
	}

	// Required fields inside computed child entries (such as alerts.name) must still be refused when omitted.
	if e := errorsOf(h.validate("hostport_telemetry_center", map[string]any{
		"project_id": testProject, "region": "fi-hel", "alerts": []any{map[string]any{"signal": "cpu"}},
	})); !strings.Contains(e, `"name" is required in each entry`) {
		t.Errorf("alert entry without name was not refused: %q", e)
	}
}

func TestAnImportIsRefusedForAnotherOwnerOrType(t *testing.T) {
	h := newHarness(t)
	owned := h.api.add("containers", "theirs", "terraform/other", map[string]any{"image": "x"})
	app := h.api.add("apps", "web", "", map[string]any{"port": 3000})

	if _, diags := h.importID("hostport_container", owned.id); !strings.Contains(errorsOf(diags), "owned by terraform/other") {
		t.Errorf("an import of another owner's resource answered %q", errorsOf(diags))
	}
	if _, diags := h.importID("hostport_container", app.id); !strings.Contains(errorsOf(diags), "Import it as hostport_app") {
		t.Errorf("an import as the wrong type answered %q", errorsOf(diags))
	}
	if _, diags := h.importID("hostport_container", "legacy"); !strings.Contains(errorsOf(diags), "<project_id>/<name>") {
		t.Errorf("an import by a bare name answered %q", errorsOf(diags))
	}
	if h.api.row("theirs").owner != "terraform/other" || h.api.row("web").owner != "" {
		t.Error("a refused import changed an owner")
	}
}

func TestAnImportAnsweredForAnotherResourceOrOwnerIsNotTakenIntoTheState(t *testing.T) {
	h := newHarness(t)
	row := h.api.add("containers", "legacy", "", map[string]any{"image": "x"})
	other := h.api.add("containers", "other", "", map[string]any{"image": "y"})
	cases := map[string]struct {
		id     string
		answer func(map[string]any)
		want   string
	}{
		"another owner":           {row.id, func(d map[string]any) { d["owner"] = "terraform/other" }, `owned by "terraform/other"`},
		"no owner":                {row.id, func(d map[string]any) { d["owner"] = "" }, `owned by ""`},
		"another id":              {row.id, func(d map[string]any) { d["id"] = other.id }, "another resource"},
		"no id":                   {row.id, func(d map[string]any) { delete(d, "id") }, "another resource"},
		"another name, by name":   {testProject + "/legacy", func(d map[string]any) { d["name"] = "other" }, "another resource"},
		"an id that is not an id": {testProject + "/legacy", func(d map[string]any) { d["id"] = "../other" }, "another resource"},
	}
	for name, c := range cases {
		h.api.importAnswer = c.answer
		imported, diags := h.importID("hostport_container", c.id)
		if got := errorsOf(diags); imported != nil || !strings.Contains(got, c.want) {
			t.Errorf("%s: imported %v, answered %q, want %q", name, imported, got, c.want)
		}
	}

}

func TestACreateOnlyFieldForcesAReplace(t *testing.T) {
	h := newHarness(t)
	applied := h.mustRefresh(h.mustApply("hostport_container", nil, containerConfig(func(c map[string]any) { c["region"] = "se-sto" })))

	resp, _ := h.plan("hostport_container", applied, containerConfig(func(c map[string]any) { c["region"] = "fi-hel" }))
	noErrors(t, "planning", resp.Diagnostics)
	if len(resp.RequiresReplace) != 1 || !resp.RequiresReplace[0].Equal(tftypes.NewAttributePath().WithAttributeName("region")) {
		t.Errorf("a new region forces a replace by %v", resp.RequiresReplace)
	}
	resp, _ = h.plan("hostport_container", applied, containerConfig(func(c map[string]any) { c["port"] = 1 }))
	if len(resp.RequiresReplace) != 0 {
		t.Errorf("a new port forces a replace by %v", resp.RequiresReplace)
	}
}

func TestADeleteMatchesTheETagAndWaitsForItsOperation(t *testing.T) {
	h := newHarness(t)
	applied := h.mustRefresh(h.mustApply("hostport_container", nil, containerConfig(nil)))

	noErrors(t, "destroying", h.destroy(applied))
	del := h.api.calls("DELETE", "")[0]
	if del.header.Get("If-Match") == "" || del.header.Get("Hostport-Owner") != "terraform/ci" {
		t.Errorf("the delete's If-Match or owner: %v", del.header)
	}
	if h.api.row("api") != nil || len(h.api.calls("GET", "/operations/op-"+applied.state["id"].(string))) < 2 {
		t.Error("the delete did not wait for its operation to succeed")
	}
}

func TestConfiguringRefusesAnOldTerraformMissingCredentialsAndABadLabel(t *testing.T) {
	h := newHarness(t)
	good := map[string]any{"api_url": h.api.server.URL, "owner_label": "ci", "client_id": "sp-1", "client_secret": "sp-secret"}
	with := func(edit func(map[string]any)) map[string]any {
		c := map[string]any{}
		for k, v := range good {
			c[k] = v
		}
		edit(c)
		return c
	}
	t.Setenv("HOSTPORT_CLIENT_ID", "")
	t.Setenv("HOSTPORT_CLIENT_SECRET", "")
	cases := map[string]struct {
		version string
		config  map[string]any
		want    string
	}{
		"terraform 1.10":   {"1.10.5", good, "1.11 or later"},
		"no credentials":   {"1.11.0", with(func(c map[string]any) { c["client_secret"] = nil }), "HOSTPORT_CLIENT_SECRET"},
		"a label with a /": {"1.11.0", with(func(c map[string]any) { c["owner_label"] = "a/b" }), "owner_label"},
		"plain http to a host": {"1.11.0", with(func(c map[string]any) { c["api_url"] = "http://api.hostport.net" }),
			"must be https"},
		"plain http to a name that starts as a loopback address": {"1.11.0",
			with(func(c map[string]any) { c["api_url"] = "http://127.0.0.1.example.com" }), "must be https"},
		"another scheme":          {"1.11.0", with(func(c map[string]any) { c["api_url"] = "ftp://api.hostport.net" }), "must be https"},
		"no scheme":               {"1.11.0", with(func(c map[string]any) { c["api_url"] = "api.hostport.net" }), "is not a URL"},
		"https":                   {"1.11.0", with(func(c map[string]any) { c["api_url"] = "https://api.example.test/" }), ""},
		"plain http on localhost": {"1.11.0", with(func(c map[string]any) { c["api_url"] = "http://localhost:8080" }), ""},
		"plain http on ::1":       {"1.11.0", with(func(c map[string]any) { c["api_url"] = "http://[::1]:8080" }), ""},
		"opentofu 1.11":           {"1.11.2", good, ""},
		"terraform 1.12":          {"1.12.0", good, ""},
		"an unknown client":       {"", good, ""},
	}
	for name, c := range cases {
		got := errorsOf(h.configure(c.version, c.config))
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}

	t.Setenv("HOSTPORT_CLIENT_ID", "sp-1")
	t.Setenv("HOSTPORT_CLIENT_SECRET", "sp-secret")
	noErrors(t, "credentials from the environment", h.configure("1.11.0", map[string]any{"api_url": h.api.server.URL}))
	t.Setenv("HOSTPORT_API_URL", "http://api.hostport.net")
	if got := errorsOf(h.configure("1.11.0", map[string]any{"owner_label": "ci"})); !strings.Contains(got, "must be https") {
		t.Errorf("plain http from HOSTPORT_API_URL: %q", got)
	}
}

// A 307 or 308 has the client send its request again, body and all, wherever the Location says: the client secret
// from the token endpoint, the secrets from a write.
func TestARedirectIsNotFollowedSoNoSecretReachesWhereItPoints(t *testing.T) {
	var mu sync.Mutex
	var reached []string
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		reached = append(reached, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+string(body))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(elsewhere.Close)

	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		for _, at := range []string{"/v1/auth/token", "/resources/containers"} {
			h := newHarness(t)
			redirected := 0
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, at) {
					mu.Lock()
					redirected++
					mu.Unlock()
					http.Redirect(w, r, elsewhere.URL+r.URL.Path, status)
					return
				}
				h.api.serve(w, r)
			}))
			t.Cleanup(api.Close)
			noErrors(t, "configuring", h.configure("1.11.0", map[string]any{"api_url": api.URL, "owner_label": "ci",
				"client_id": "sp-1", "client_secret": "sp-secret"}))

			_, diags := h.apply("hostport_container", nil, containerConfig(nil))
			if got := errorsOf(diags); !strings.Contains(got, "redirect") || !strings.Contains(got, elsewhere.URL) {
				t.Errorf("%d at %s: the create answered %q, not the redirect it refused", status, at, got)
			}
			mu.Lock()
			if redirected != 1 {
				t.Errorf("%d at %s: the request was sent %d times; a redirect is not tried again", status, at, redirected)
			}
			mu.Unlock()
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(reached) != 0 {
		t.Errorf("where a redirect pointed was sent:\n%s", strings.Join(reached, "\n"))
	}
}

func TestAJSONValueReadsBackAsTheTextTheConfigurationOrTheAPIWroteIt(t *testing.T) {
	h := newHarness(t)
	schedule := func(payload string) map[string]any {
		return map[string]any{"project_id": testProject, "name": "mail", "schedules": []any{map[string]any{
			"name": "nightly", "schedule": "0 3 * * *", "time_zone": "UTC", "enabled": true, "payload": payload}}}
	}
	config := schedule(`{ "to": "ops", "attempts": [1, 2] }`)
	applied := h.mustRefresh(h.mustApply("hostport_jobs_queue", nil, config))
	sent := list(h.api.calls("POST", "/resources/queues")[0].body["settings"].(map[string]any)["schedules"])[0]
	if !reflect.DeepEqual(object(sent)["payload"], map[string]any{"to": "ops", "attempts": []any{float64(1), float64(2)}}) {
		t.Errorf("the payload was not sent as JSON: %v", sent)
	}
	if ok, diff := h.unchanged(applied, config); !ok {
		t.Errorf("a payload the API answers in another order reads as a change:\n%s", diff)
	}

	row := h.api.add("queues", "legacy", "", map[string]any{})
	row.settings["schedules"] = []any{map[string]any{"name": "hourly", "schedule": "0 * * * *", "timeZone": "UTC", "enabled": true,
		"payload": json.RawMessage(`{"z":1,"a":{"b":"x"}}`)}}
	imported, diags := h.importID("hostport_jobs_queue", row.id)
	noErrors(t, "importing the queue", diags)
	exported := map[string]any{"project_id": testProject, "name": "legacy", "schedules": []any{map[string]any{
		"name": "hourly", "schedule": "0 * * * *", "time_zone": "UTC", "enabled": true, "payload": `{"z":1,"a":{"b":"x"}}`}}}
	if ok, diff := h.unchanged(imported, exported); !ok {
		t.Errorf("the plan after importing a payload changes something:\n%s", diff)
	}

	resp, err := h.server.ValidateResourceConfig(h.ctx, &tfprotov6.ValidateResourceConfigRequest{TypeName: "hostport_jobs_queue",
		Config: h.dynamic(h.schemas["hostport_jobs_queue"].ValueType(), schedule("not json"))})
	if err != nil || !strings.Contains(errorsOf(resp.Diagnostics), "Not JSON text") {
		t.Errorf("a payload that is not JSON answered %q", errorsOf(resp.Diagnostics))
	}
}

func TestASingletonIsCreatedUnderItsOneNameWithoutStatingIt(t *testing.T) {
	h := newHarness(t)
	config := map[string]any{"project_id": testProject, "plan": "Scratch Small"}
	if e := errorsOf(h.validate("hostport_scratch_store", config)); e != "" {
		t.Fatalf("validate: %s", e)
	}
	store := h.mustApply("hostport_scratch_store", nil, config)

	if got := h.api.calls("POST", "/resources/scratch")[0].body["name"]; got != "scratch" {
		t.Errorf("created as %v, not scratch", got)
	}
	if ok, diff := h.unchanged(h.mustRefresh(store), config); !ok {
		t.Errorf("the plan after the create changes it:\n%s", diff)
	}
	if ok, diff := h.unchanged(h.mustRefresh(store), map[string]any{"project_id": testProject, "name": "scratch", "plan": "Scratch Small"}); !ok {
		t.Errorf("stating its one name changes it:\n%s", diff)
	}
	if e := errorsOf(h.validate("hostport_scratch_store", map[string]any{"project_id": testProject, "name": "cache"})); !strings.Contains(e, "named scratch") {
		t.Errorf("another name is not refused at validate: %q", e)
	}

	imported, diags := h.importID("hostport_scratch_store", testProject+"/scratch")
	noErrors(t, "importing by its one name", diags)
	if imported.state["id"] != store.state["id"] {
		t.Errorf("imported %v, not %v", imported.state["id"], store.state["id"])
	}
}

func TestADatabaseDeleteWithRetainedBackupsCompletesOnceRetained(t *testing.T) {
	h := newHarness(t)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	h.ctx = ctx

	db := h.mustRefresh(h.mustApply("hostport_database", nil, map[string]any{
		"project_id": testProject, "name": "orders-db", "engine": "postgres", "version": "18", "region": "eu-north-1",
	}))
	dbID := db.state["id"].(string)

	h.api.operationAnswers = func(opID, rowID string, call int) map[string]any {
		if call == 1 {
			return map[string]any{"id": opID, "kind": "delete", "status": "running",
				"step": map[string]any{"code": "teardown", "message": "Waiting for fi-hel to remove it."}}
		}
		delete(h.api.rows, rowID)
		return map[string]any{"id": opID, "kind": "delete", "status": "running",
			"step": map[string]any{"code": "retained", "message": "Removed. Its backups are kept until 2026-12-28 00:00 UTC, then erased."}}
	}

	noErrors(t, "destroying database with backup retention", h.destroy(db))
	if polls := len(h.api.calls("GET", "/operations/op-"+dbID)); polls != 2 {
		t.Errorf("expected 2 operation polls (teardown then retained), got %d", polls)
	}
	if h.api.row("orders-db") != nil {
		t.Error("retained database row was not removed")
	}

	// A non-delete operation that happens to carry step.code == "retained" while running must not exit early.
	h2 := newHarness(t)
	ctx2, cancel2 := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel2()
	h2.ctx = ctx2
	proj := h2.mustApply("hostport_project", nil, map[string]any{"name": "shop"})
	h2.api.projectCentre = true
	h2.api.operationAnswers = func(opID, _ string, call int) map[string]any {
		if call == 1 {
			return map[string]any{"id": opID, "kind": "project_delete", "status": "running",
				"step": map[string]any{"code": "retained", "message": "Waiting for children."}}
		}
		return map[string]any{"id": opID, "kind": "project_delete", "status": "succeeded",
			"step": map[string]any{"code": "done", "message": "Deleted, with everything in it."}}
	}
	noErrors(t, "destroying project", h2.destroy(proj))
	if polls := len(h2.api.calls("GET", "/v1/operations/project-delete")); polls != 2 {
		t.Errorf("non-delete operation exited early on retained step: got %d poll(s), want 2", polls)
	}
}

func TestADeleteWithEmptyPrivateReadsTheETagAndStillEnforcesStaleETag(t *testing.T) {
	// Tainted resource: Terraform passes nil/empty PlannedPrivate to Delete.
	for name, emptyPrivate := range map[string][]byte{"nil private": nil, "empty private object": []byte(`{}`)} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			applied := h.mustRefresh(h.mustApply("hostport_container", nil, containerConfig(nil)))
			tainted := &instance{typeName: applied.typeName, state: applied.state, private: emptyPrivate}

			noErrors(t, "destroying tainted resource", h.destroy(tainted))
			if h.api.row("api") != nil {
				t.Error("tainted resource was not deleted")
			}
			del := h.api.calls("DELETE", "")[0]
			if del.header.Get("If-Match") == "" || del.header.Get("Hostport-Owner") != "terraform/ci" {
				t.Errorf("tainted delete headers: %v", del.header)
			}
		})
	}

	// Tainted resource already gone on the server: Read returns 404 and Delete succeeds cleanly.
	t.Run("already deleted", func(t *testing.T) {
		h := newHarness(t)
		applied := h.mustRefresh(h.mustApply("hostport_container", nil, containerConfig(nil)))
		h.api.mu.Lock()
		delete(h.api.rows, applied.state["id"].(string))
		h.api.mu.Unlock()
		tainted := &instance{typeName: applied.typeName, state: applied.state, private: nil}

		noErrors(t, "destroying already-deleted tainted resource", h.destroy(tainted))
		if dels := h.api.calls("DELETE", ""); len(dels) != 0 {
			t.Errorf("expected no DELETE after 404 Read, got %d", len(dels))
		}
	})

	// Untainted resource whose ETag went stale must still fail with 412 so concurrent edits are not overwritten.
	t.Run("stale non-empty etag refused", func(t *testing.T) {
		h := newHarness(t)
		applied := h.mustRefresh(h.mustApply("hostport_container", nil, containerConfig(nil)))
		h.api.row("api").version++

		if e := errorsOf(h.destroy(applied)); !strings.Contains(e, "changed since Terraform read it") {
			t.Errorf("stale ETag delete answered %q", e)
		}
		if h.api.row("api") == nil {
			t.Error("refused delete removed the resource")
		}
	})

	// Tainted resource owned by another label must still be refused by the server's owner check.
	t.Run("owned elsewhere refused", func(t *testing.T) {
		h := newHarness(t)
		applied := h.mustRefresh(h.mustApply("hostport_container", nil, containerConfig(nil)))
		h.api.row("api").owner = "terraform/other"
		tainted := &instance{typeName: applied.typeName, state: applied.state, private: nil}

		if e := errorsOf(h.destroy(tainted)); !strings.Contains(e, "Owned by terraform/other") {
			t.Errorf("delete of resource owned elsewhere answered %q", e)
		}
		if h.api.row("api") == nil {
			t.Error("refused delete removed the resource")
		}
	})
}

func TestAnAppCreateWithAnalyticsConvergesAcrossTransientEdgeGateClosed(t *testing.T) {
	gateDetail := "Analytics cannot be turned on for this app yet: it is not yet served through the HTTP edge, or the chosen mode is not available for it."

	t.Run("public app converges after transient gate_closed and ETag change", func(t *testing.T) {
		h := newHarness(t)
		h.api.afterCreate["analytics"] = true
		failuresLeft := 2
		h.api.putHook = func(row *fakeRow, body map[string]any) (int, string, string) {
			if failuresLeft > 0 {
				failuresLeft--
				// Simulate the HTTP edge staging a policy and bumping the ETag between retries.
				row.version++
				return http.StatusUnprocessableEntity, "gate_closed", gateDetail
			}
			return 0, "", ""
		}

		config := map[string]any{
			"project_id": testProject, "name": "web", "public": true, "port": 3000,
			"analytics":     map[string]any{"enabled": true, "mode": "server"},
			"secret_env_wo": map[string]any{"API_TOKEN": "tok_analytics_1"},
		}
		applied := h.mustApply("hostport_app", nil, config)

		puts := h.api.calls("PUT", "")
		if len(puts) != 3 {
			t.Fatalf("expected 3 PUT attempts (2 gate_closed + 1 success), got %d", len(puts))
		}
		if puts[0].header.Get("If-Match") == puts[1].header.Get("If-Match") {
			t.Errorf("retry did not refresh ETag after server version bump: %q == %q",
				puts[0].header.Get("If-Match"), puts[1].header.Get("If-Match"))
		}
		analytics := object(applied.state["analytics"])
		if analytics["enabled"] != true || analytics["mode"] != "server" {
			t.Errorf("state analytics after create: %v", applied.state["analytics"])
		}
		if strings.Contains(mustJSON(applied.state), "tok_analytics_1") || strings.Contains(string(applied.private), "tok_analytics_1") {
			t.Fatal("secret_env_wo leaked into state or private")
		}
		if h.api.row("web").values["env.API_TOKEN"] != "tok_analytics_1" {
			t.Errorf("secret_env_wo was not written on create: %v", h.api.row("web").values)
		}
		if ok, diff := h.unchanged(h.mustRefresh(applied), config); !ok {
			t.Errorf("plan right after create with analytics has drift:\n%s", diff)
		}
	})

	t.Run("default public app converges", func(t *testing.T) {
		h := newHarness(t)
		h.api.afterCreate["analytics"] = true
		failuresLeft := 1
		h.api.putHook = func(_ *fakeRow, _ map[string]any) (int, string, string) {
			if failuresLeft > 0 {
				failuresLeft--
				return http.StatusUnprocessableEntity, "gate_closed", gateDetail
			}
			return 0, "", ""
		}

		config := map[string]any{
			"project_id": testProject, "name": "default-pub", "port": 3000,
			"analytics": map[string]any{"enabled": true, "mode": "server"},
		}
		applied := h.mustApply("hostport_app", nil, config)
		if len(h.api.calls("PUT", "")) != 2 {
			t.Fatalf("expected 2 PUT attempts, got %d", len(h.api.calls("PUT", "")))
		}
		if ok, diff := h.unchanged(h.mustRefresh(applied), config); !ok {
			t.Errorf("plan right after create has drift:\n%s", diff)
		}
	})

	t.Run("private app fails fast and tainted destroy cleans it up", func(t *testing.T) {
		h := newHarness(t)
		h.api.afterCreate["analytics"] = true
		h.api.putHook = func(_ *fakeRow, _ map[string]any) (int, string, string) {
			return http.StatusUnprocessableEntity, "gate_closed", gateDetail
		}

		config := map[string]any{
			"project_id": testProject, "name": "internal-web", "public": false, "port": 3000,
			"analytics": map[string]any{"enabled": true, "mode": "server"},
		}
		applied, diags := h.apply("hostport_app", nil, config)
		if e := errorsOf(diags); !strings.Contains(e, "not yet served through the HTTP edge") {
			t.Fatalf("expected gate_closed error, got %q", e)
		}
		if puts := len(h.api.calls("PUT", "")); puts != 1 {
			t.Errorf("private app retried gate_closed %d times, want 1 attempt", puts)
		}
		// Simulate Terraform destroying the tainted resource with empty PlannedPrivate.
		tainted := &instance{typeName: applied.typeName, state: applied.state, private: nil}
		noErrors(t, "destroying tainted app after failed analytics", h.destroy(tainted))
		if h.api.row("internal-web") != nil {
			t.Error("tainted app was not deleted")
		}
	})

	t.Run("permanent gate_closed stops after bounded retries", func(t *testing.T) {
		h := newHarness(t)
		h.api.afterCreate["analytics"] = true
		h.api.putHook = func(_ *fakeRow, _ map[string]any) (int, string, string) {
			return http.StatusUnprocessableEntity, "gate_closed", gateDetail
		}

		config := map[string]any{
			"project_id": testProject, "name": "unqualified-web", "public": true, "port": 3000,
			"analytics": map[string]any{"enabled": true, "mode": "server"},
		}
		applied, diags := h.apply("hostport_app", nil, config)
		if e := errorsOf(diags); !strings.Contains(e, "not yet served through the HTTP edge") {
			t.Fatalf("expected gate_closed error after retries exhausted, got %q", e)
		}
		if applied.state["id"] == nil {
			t.Error("created app was lost from state after deferred update failed")
		}
		if puts := len(h.api.calls("PUT", "")); puts <= 1 {
			t.Errorf("expected bounded retries on public app, got %d attempt(s)", puts)
		}
	})

	t.Run("non-transient deferred error fails immediately", func(t *testing.T) {
		h := newHarness(t)
		h.api.afterCreate["analytics"] = true
		h.api.putHook = func(_ *fakeRow, _ map[string]any) (int, string, string) {
			return http.StatusUnprocessableEntity, "invalid_request", "Analytics refused these settings."
		}

		config := map[string]any{
			"project_id": testProject, "name": "bad-rules", "public": true, "port": 3000,
			"analytics": map[string]any{"enabled": true, "mode": "server"},
		}
		_, diags := h.apply("hostport_app", nil, config)
		if e := errorsOf(diags); !strings.Contains(e, "Analytics refused these settings") {
			t.Fatalf("expected invalid_request error, got %q", e)
		}
		if puts := len(h.api.calls("PUT", "")); puts != 1 {
			t.Errorf("non-transient error retried %d times, want 1 attempt", puts)
		}
	})
}

func TestSpendEnvelopeHoldShowsApprovalLinkAndStops(t *testing.T) {
	h := newHarness(t)
	approvalID := "11111111-2222-4333-8444-555555555555"
	approvalURL := "https://portal.hostport.net/organization/billing/envelopes/approvals"
	h.api.postHook = func(_, _ string, _ map[string]any) (int, map[string]any) {
		return http.StatusPaymentRequired, map[string]any{
			"error":             "spend_approval_required",
			"detail":            "This change exceeds the spending envelope and waits for approval.",
			"approvalRequestId": approvalID,
			"approvalUrl":       approvalURL,
		}
	}

	config := map[string]any{
		"project_id": testProject, "name": "held-web", "region": "se-sto", "port": 3000,
		"source": map[string]any{"repository": "https://github.com/acme/web"},
	}
	_, diags := h.apply("hostport_app", nil, config)
	errText := errorsOf(diags)
	if !strings.Contains(errText, approvalURL) {
		t.Errorf("expected error to include approval URL %q, got %q", approvalURL, errText)
	}
	if !strings.Contains(errText, approvalID) {
		t.Errorf("expected error to include approval request ID %q, got %q", approvalID, errText)
	}
	if h.api.row("held-web") != nil {
		t.Error("held create created a resource")
	}
	if posts := len(h.api.calls("POST", "/apps")); posts != 1 {
		t.Errorf("spend hold retried POST %d times, want 1", posts)
	}
}
