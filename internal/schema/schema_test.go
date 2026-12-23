package schema

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// published is the desired-state API's OpenAPI document, the module's copy of the one Hostport publishes.
const published = "../../schema/openapi.v1.json"

func load(t *testing.T) (map[string]any, []Type) {
	t.Helper()
	text, err := os.ReadFile(published)
	if err != nil {
		t.Fatal(err)
	}
	types, err := Load(text)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(text, &doc); err != nil {
		t.Fatal(err)
	}
	return doc, types
}

func reload(t *testing.T, doc map[string]any) ([]Type, error) {
	t.Helper()
	text, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return Load(text)
}

func TestSnakeSpellsAttributesAsTheExportDoes(t *testing.T) {
	for in, want := range map[string]string{
		"cpuCores": "cpu_cores", "iam.pool": "iam_pool", "events.bus": "events_bus", "signingSecret": "signing_secret",
		"hourUtc": "hour_utc", "owaspCrs": "owasp_crs", "URLPath": "url_path", "ipv6Ranges": "ipv6_ranges", "env": "env",
	} {
		if got := Snake(in); got != want {
			t.Errorf("Snake(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEveryPublishedTypeLoadsWithItsSecretsAndKeyedLists(t *testing.T) {
	_, types := load(t)
	byKey := map[string]Type{}
	for _, typ := range types {
		byKey[typ.Key] = typ
	}
	field := func(typ string, path ...string) Field {
		fields := byKey[typ].Fields
		var found Field
		for _, key := range path {
			for _, f := range fields {
				if f.Key == key {
					found, fields = f, f.Fields
				}
			}
		}
		return found
	}
	checks := []struct {
		got  Field
		want Kind
	}{
		{field("containers", "plan"), String},
		{field("containers", "telemetry", "logs", "enabled"), Bool},
		{field("containers", "telemetry", "logs", "retentionDays"), Integer},
		{field("containers", "telemetry", "traces", "enabled"), Bool},
		{field("containers", "telemetry", "metrics", "enabled"), Bool},
		{field("containers", "registry", "credentials"), Secret},
		{field("containers", "env"), Variables},
		{field("functions", "plan"), String},
		{field("functions", "telemetry", "logs", "enabled"), Bool},
		{field("functions", "telemetry", "traces", "enabled"), Bool},
		{field("workers", "telemetry", "logs", "enabled"), Bool},
		{field("workers", "telemetry", "traces", "enabled"), Bool},
		{field("workers", "telemetry", "metrics", "enabled"), Bool},
		{field("events", "sources"), Children},
		{field("events", "sources", "signingSecret"), Secret},
		{field("identityPools", "clients"), Objects},
		{field("apps", "domains"), List},
		{field("apps", "idleTimeoutSeconds"), Integer},
		{field("apps", "requestsPerInstance"), Integer},
		{field("queues", "schedules", "payload"), JSON},
	}
	for _, c := range checks {
		if c.got.Kind != c.want {
			t.Errorf("%s is %q, want %q", c.got.Key, c.got.Kind, c.want)
		}
	}
	if !field("apps", "region").CreateOnly || !field("apps", "source", "repository").CreateOnly || field("apps", "port").CreateOnly {
		t.Error("create-only is not read from x-hostport-createOnly")
	}
	if !field("events", "sources", "name").Required {
		t.Error("a child's name is not required")
	}
	if field("functions", "telemetry", "metrics").Key == "metrics" {
		t.Error("functions.telemetry should not advertise metrics")
	}
	if byKey["identityPools"].Name() != "hostport_iam_pool" || byKey["events"].Name() != "hostport_events_bus" {
		t.Errorf("resource names: %s, %s", byKey["identityPools"].Name(), byKey["events"].Name())
	}
}

func TestMissingNamesATypeOrFieldTheProviderLacks(t *testing.T) {
	doc, generated := load(t)
	if missing := Missing(generated, generated); len(missing) != 0 {
		t.Fatalf("a schema differs from itself: %v", missing)
	}

	// A fixture schema with one type more: the apps routes and settings again, as widgets.
	paths := doc["paths"].(map[string]any)
	for path, item := range paths {
		if strings.Contains(path, "/resources/apps") {
			copied := map[string]any{}
			raw, _ := json.Marshal(item)
			_ = json.Unmarshal(raw, &copied)
			copied["x-hostport-key"], copied["x-hostport-resourceType"] = "widgets", "widget"
			paths[strings.Replace(path, "/resources/apps", "/resources/widgets", 1)] = copied
		}
	}
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	settings := schemas["ContainerBlueprint"].(map[string]any)["properties"].(map[string]any)
	settings["gpu"] = map[string]any{"type": "integer", "description": "A field added after the provider was generated."}
	fixture, err := reload(t, doc)
	if err != nil {
		t.Fatal(err)
	}

	missing := strings.Join(Missing(fixture, generated), "\n")
	for _, want := range []string{"type widgets (hostport_widget) is in the schema and not in the provider",
		"field containers.gpu is in the schema and not in the provider"} {
		if !strings.Contains(missing, want) {
			t.Errorf("Missing does not say %q:\n%s", want, missing)
		}
	}
	if gone := strings.Join(Missing(generated, fixture), "\n"); !strings.Contains(gone, "type widgets (hostport_widget) is in the provider and no longer in the schema") {
		t.Errorf("Missing does not name a type the schema dropped:\n%s", gone)
	}
}

func TestAShapeTheProviderCannotCarryFailsTheLoad(t *testing.T) {
	cases := map[string]func(settings map[string]any){
		"a field without a type that still constrains it": func(s map[string]any) {
			s["mystery"] = map[string]any{"oneOf": []any{map[string]any{"type": "string"}, map[string]any{"type": "integer"}}}
		},
		"an unknown keyed list": func(s map[string]any) {
			s["things"] = map[string]any{"type": "array", "x-hostport-list": "bags", "items": map[string]any{"type": "object"}}
		},
		"a map of objects": func(s map[string]any) {
			s["labels"] = map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}}
		},
		"a reserved name": func(s map[string]any) { s["owner"] = map[string]any{"type": "string"} },
	}
	for name, edit := range cases {
		doc, _ := load(t)
		schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
		edit(schemas["ContainerBlueprint"].(map[string]any)["properties"].(map[string]any))
		if _, err := reload(t, doc); err == nil {
			t.Errorf("%s loaded", name)
		}
	}
}

func TestASingletonCarriesItsOneNameAndOtherTypesNone(t *testing.T) {
	doc, types := load(t)
	singletons := map[string]string{}
	for _, typ := range types {
		if typ.Singleton != "" {
			singletons[typ.Key] = typ.Singleton
		}
	}
	if singletons["scratch"] != "scratch" || singletons["apps"] != "" {
		t.Fatalf("one names read: %v", singletons)
	}

	write := doc["components"].(map[string]any)["schemas"].(map[string]any)["ScratchBlueprintWrite"].(map[string]any)
	write["properties"].(map[string]any)["name"].(map[string]any)["const"] = "store"
	renamed, err := reload(t, doc)
	if err != nil {
		t.Fatal(err)
	}
	if missing := strings.Join(Missing(renamed, types), "\n"); !strings.Contains(missing, `type scratch's one name is "store" in the schema and "scratch" in the provider`) {
		t.Errorf("Missing does not name a changed one name:\n%s", missing)
	}
}
