package provider

import (
	"os"
	"testing"

	"github.com/hostport/terraform-provider-hostport/internal/schema"
)

// TestTheGeneratedTypesAreThePublishedSchemas fails, naming each discrepancy, when the published
// desired-state schema holds a type or field the provider lacks.
func TestTheGeneratedTypesAreThePublishedSchemas(t *testing.T) {
	document := "../../schema/openapi.v1.json"
	text, err := os.ReadFile(document)
	if err != nil {
		t.Fatal(err)
	}
	published, err := schema.Load(text)
	if err != nil {
		t.Fatal(err)
	}
	for _, missing := range schema.Missing(published, Types) {
		t.Error(missing)
	}
	source, err := schema.Render("provider", "Types", "the desired-state API's OpenAPI document", published)
	if err != nil {
		t.Fatal(err)
	}
	current, err := os.ReadFile("types_gen.go")
	if err != nil {
		t.Fatal(err)
	}
	if string(current) != string(source) {
		t.Error("types_gen.go is not what the published schema generates: run go generate ./... and commit the result")
	}
}
