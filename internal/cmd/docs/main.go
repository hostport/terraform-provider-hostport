// Command docs writes the registry documentation (docs/index.md and docs/resources/*.md) from the provider's own
// schema, or with -check says whether the files written are what the schema makes. The Terraform Registry publishes
// no provider without docs/index.md and a page per resource, and reads them from the release's tagged commit.
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	fwprovider "github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/hostport/terraform-provider-hostport/internal/provider"
)

func main() {
	out := flag.String("out", "docs", "the documentation directory")
	check := flag.Bool("check", false, "change nothing: exit 1 when a page is not what the schema makes")
	flag.Parse()
	pages, err := render()
	if err != nil {
		fmt.Fprintln(os.Stderr, "docs:", err)
		os.Exit(1)
	}
	if *check {
		stale := compare(*out, pages)
		for _, s := range stale {
			fmt.Fprintln(os.Stderr, s)
		}
		if len(stale) > 0 {
			fmt.Fprintln(os.Stderr, "docs: run go generate ./... and commit the result")
			os.Exit(1)
		}
		return
	}
	if err := write(*out, pages); err != nil {
		fmt.Fprintln(os.Stderr, "docs:", err)
		os.Exit(1)
	}
}

// render returns each page by its path under the documentation directory.
func render() (map[string][]byte, error) {
	ctx := context.Background()
	p := provider.New("docs")()
	var ps fwprovider.SchemaResponse
	p.Schema(ctx, fwprovider.SchemaRequest{}, &ps)
	if ps.Diagnostics.HasError() {
		return nil, fmt.Errorf("the provider's schema: %v", ps.Diagnostics)
	}
	pages := map[string][]byte{}
	for _, factory := range p.Resources(ctx) {
		r := factory()
		var meta resource.MetadataResponse
		r.Metadata(ctx, resource.MetadataRequest{ProviderTypeName: "hostport"}, &meta)
		var rs resource.SchemaResponse
		r.Schema(ctx, resource.SchemaRequest{}, &rs)
		if rs.Diagnostics.HasError() {
			return nil, fmt.Errorf("%s's schema: %v", meta.TypeName, rs.Diagnostics)
		}
		pages[filepath.Join("resources", strings.TrimPrefix(meta.TypeName, "hostport_")+".md")] =
			resourcePage(meta.TypeName, rs.Schema)
	}
	for _, factory := range p.DataSources(ctx) {
		d := factory()
		var meta datasource.MetadataResponse
		d.Metadata(ctx, datasource.MetadataRequest{ProviderTypeName: "hostport"}, &meta)
		var ds datasource.SchemaResponse
		d.Schema(ctx, datasource.SchemaRequest{}, &ds)
		if ds.Diagnostics.HasError() {
			return nil, fmt.Errorf("%s's data source schema: %v", meta.TypeName, ds.Diagnostics)
		}
		pages[filepath.Join("data-sources", strings.TrimPrefix(meta.TypeName, "hostport_")+".md")] =
			dataSourcePage(meta.TypeName, ds.Schema)
	}
	attrs := map[string]attribute{}
	for name, a := range ps.Schema.Attributes {
		attrs[name] = a
	}
	pages["index.md"] = indexPage(ps.Schema.Description, attrs)
	return pages, nil
}

func indexPage(description string, attrs map[string]attribute) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "---\npage_title: \"Provider: Hostport\"\ndescription: |-\n  %s\n---\n\n", description)
	fmt.Fprintf(&b, "# Hostport Provider\n\n%s\n\n", escape(description))
	b.WriteString(`## Example Usage

` + "```terraform" + `
terraform {
  required_version = ">= ` + provider.MinimumVersion + `"
  required_providers {
    hostport = {
      source = "hostport/hostport"
    }
  }
}

# Service principal credentials: HOSTPORT_CLIENT_ID and HOSTPORT_CLIENT_SECRET.
provider "hostport" {
  owner_label = "platform-prod"
}
` + "```" + `

## Ownership and concurrent changes

A resource this provider creates or imports is owned by ` + "`terraform/<owner_label>`" + `. A write to a resource with
another owner is refused, and so is a write to one changed since Terraform read it. Give each configuration that
manages the same project its own ` + "`owner_label`" + `.

## Secrets

Every secret is a write-only attribute (` + "`*_wo`" + `), never kept in state or plan, which needs Terraform or
OpenTofu ` + provider.MinimumVersion + ` or later. Its value is sent at create, when the resource holds none, when a
setting written with it changes, and when its ` + "`*_wo_version`" + ` attribute is raised.

## Keyed lists

` + "`env`" + ` and lists of named entries are compared by name: an entry the configuration does not name is no longer
managed here and stays on the resource as it is.

## GitHub repositories

` + "`hostport_app`" + ` and ` + "`hostport_function`" + ` build from ` + "`source.repository`" + `. A public repository needs nothing more. A
private one must be granted to a GitHub account connected to the organization; the service principal then creates and
deploys from it with no personal GitHub link and no person attached to the resource.

Connecting an account is portal-only: a person with the ` + "`integrations.connection.manage`" + ` permission connects it
under Organization → Integrations, through GitHub's installation flow and a GitHub sign-in that proves they control the
account. Neither this provider nor the API can connect one, whatever the credentials. Which repositories an account
grants is set on GitHub, in the installation's repository access. ` + "`GET /v1/integrations/github/accounts`" + ` and
` + "`GET /v1/integrations/github/accounts/{id}/repositories`" + ` list what is connected and granted.
`)
	b.WriteString("\n## Schema\n\n")
	var nested []nestedSchema
	groups(&b, attrs, "", &nested)
	return []byte(strings.TrimRight(b.String(), "\n") + "\n")
}

func resourcePage(name string, s rschema.Schema) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "---\npage_title: \"%s Resource - hostport\"\nsubcategory: \"\"\ndescription: |-\n  %s\n---\n\n",
		name, s.Description)
	fmt.Fprintf(&b, "# %s (Resource)\n\n%s\n\n## Schema\n\n", name, escape(s.Description))
	var nested []nestedSchema
	groups(&b, resourceAttributes(s.Attributes), "", &nested)
	for i := 0; i < len(nested); i++ {
		n := nested[i]
		fmt.Fprintf(&b, "<a id=\"nestedatt--%s\"></a>\n### Nested Schema for `%s`\n\n", n.anchor, n.path)
		groups(&b, n.attrs, n.anchor, &nested)
	}
	b.WriteString("## Import\n\n```terraform\nimport {\n  to = " + name + ".example\n")
	switch name {
	case "hostport_project", "hostport_iam_role", "hostport_iam_role_binding", "hostport_service_principal", "hostport_tenant_security_policy":
		b.WriteString("  id = \"<id>\"\n}\n```\n")
	case "hostport_service_principal_federated_credential":
		b.WriteString("  id = \"<service_principal_id>/<credential_id>\"\n}\n```\n")
	case "hostport_sso_connection":
		b.WriteString("  id = \"<tenant_id>/<connection_id>\"\n}\n```\n")
	default:
		b.WriteString("  id = \"<id>\" # or \"<project_id>/<name>\"\n}\n```\n\n" +
			"An import records Terraform as the owner when the plan runs, and is refused for a resource another " +
			"owner holds.\n")
	}
	return []byte(b.String())
}

func dataSourcePage(name string, s dschema.Schema) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "---\npage_title: \"%s Data Source - hostport\"\nsubcategory: \"\"\ndescription: |-\n  %s\n---\n\n",
		name, s.Description)
	fmt.Fprintf(&b, "# %s (Data Source)\n\n%s\n\n## Schema\n\n", name, escape(s.Description))
	var nested []nestedSchema
	groups(&b, dataSourceAttributes(s.Attributes), "", &nested)
	for i := 0; i < len(nested); i++ {
		n := nested[i]
		fmt.Fprintf(&b, "<a id=\"nestedatt--%s\"></a>\n### Nested Schema for `%s`\n\n", n.anchor, n.path)
		groups(&b, n.attrs, n.anchor, &nested)
	}
	return []byte(strings.TrimRight(b.String(), "\n") + "\n")
}

func dataSourceAttributes(in map[string]dschema.Attribute) map[string]attribute {
	out := map[string]attribute{}
	for name, a := range in {
		out[name] = a
	}
	return out
}

// attribute is what the provider and resource schemas' attributes share.
type attribute interface {
	IsRequired() bool
	IsOptional() bool
	IsComputed() bool
	IsSensitive() bool
	IsWriteOnly() bool
	GetDescription() string
	GetType() attr.Type
}

type nestedSchema struct {
	path, anchor string
	attrs        map[string]attribute
}

func resourceAttributes(in map[string]rschema.Attribute) map[string]attribute {
	out := map[string]attribute{}
	for name, a := range in {
		out[name] = a
	}
	return out
}

func groups(b *strings.Builder, attrs map[string]attribute, parent string, nested *[]nestedSchema) {
	names := make([]string, 0, len(attrs))
	for name := range attrs {
		names = append(names, name)
	}
	sort.Strings(names)
	heading := "### %s\n\n"
	if parent != "" {
		heading = "%s:\n\n"
	}
	for _, group := range []struct {
		title string
		in    func(attribute) bool
	}{
		{"Required", attribute.IsRequired},
		{"Optional", attribute.IsOptional},
		{"Read-Only", func(a attribute) bool { return a.IsComputed() && !a.IsOptional() && !a.IsRequired() }},
	} {
		var lines []string
		for _, name := range names {
			a := attrs[name]
			if !group.in(a) {
				continue
			}
			line := fmt.Sprintf("- `%s` (%s) %s", name, kind(a), escape(a.GetDescription()))
			if children := children(a); children != nil {
				anchor := name
				if parent != "" {
					anchor = parent + "--" + name
				}
				*nested = append(*nested, nestedSchema{path: strings.ReplaceAll(anchor, "--", "."), anchor: anchor, attrs: children})
				line += fmt.Sprintf(" (see [below for nested schema](#nestedatt--%s))", anchor)
			}
			lines = append(lines, strings.TrimRight(line, " "))
		}
		if len(lines) > 0 {
			fmt.Fprintf(b, heading, group.title)
			b.WriteString(strings.Join(lines, "\n") + "\n\n")
		}
	}
}

func children(a attribute) map[string]attribute {
	switch n := a.(type) {
	case rschema.ListNestedAttribute:
		return resourceAttributes(n.NestedObject.Attributes)
	case rschema.SingleNestedAttribute:
		return resourceAttributes(n.Attributes)
	}
	return nil
}

func kind(a attribute) string {
	var k string
	switch a.(type) {
	case rschema.ListNestedAttribute:
		k = "Attributes List"
	case rschema.SingleNestedAttribute:
		k = "Attributes"
	default:
		k = typeName(a.GetType())
	}
	if a.IsSensitive() {
		k += ", Sensitive"
	}
	if a.IsWriteOnly() {
		k += ", Write-only"
	}
	return k
}

func typeName(t attr.Type) string {
	switch t := t.(type) {
	case basetypes.StringType:
		return "String"
	case basetypes.Int64Type, basetypes.Float64Type, basetypes.NumberType:
		return "Number"
	case basetypes.BoolType:
		return "Boolean"
	case basetypes.MapType:
		return "Map of " + typeName(t.ElemType)
	case basetypes.ListType:
		return "List of " + typeName(t.ElemType)
	case basetypes.SetType:
		return "Set of " + typeName(t.ElemType)
	}
	return t.String()
}

// escape keeps a placeholder such as <owner_label> from being read as an HTML tag, which the registry would drop.
func escape(s string) string {
	return strings.NewReplacer("<", "&lt;", ">", "&gt;").Replace(s)
}

func write(dir string, pages map[string][]byte) error {
	for _, sub := range []string{"resources", "data-sources"} {
		if err := os.RemoveAll(filepath.Join(dir, sub)); err != nil {
			return err
		}
	}
	for path, content := range pages {
		full := filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, content, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// compare names each page that is missing, differs or is left over from a resource the provider no longer has.
func compare(dir string, pages map[string][]byte) []string {
	var stale []string
	paths := make([]string, 0, len(pages))
	for path := range pages {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		current, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil {
			stale = append(stale, filepath.Join(dir, path)+": missing")
		} else if !bytes.Equal(current, pages[path]) {
			stale = append(stale, filepath.Join(dir, path)+": not what the provider's schema makes")
		}
	}
	for _, sub := range []string{"resources", "data-sources"} {
		entries, _ := os.ReadDir(filepath.Join(dir, sub))
		for _, e := range entries {
			if _, ok := pages[filepath.Join(sub, e.Name())]; !ok {
				stale = append(stale, filepath.Join(dir, sub, e.Name())+": no resource of the provider")
			}
		}
	}
	return stale
}
