package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hostport/terraform-provider-hostport/internal/provider"
)

func TestEveryResourceHasARegistryPage(t *testing.T) {
	pages, err := render()
	if err != nil {
		t.Fatal(err)
	}
	// index.md + project.md + len(provider.Types) + 6 IAM resources + 6 IAM data sources
	if len(pages) != len(provider.Types)+14 {
		t.Errorf("want index.md, project.md, 6 IAM resources, 6 IAM data sources, and one page per type (%d), got %d pages",
			len(provider.Types), len(pages))
	}
	for _, typ := range provider.Types {
		page := string(pages[filepath.Join("resources", strings.TrimPrefix(typ.Name(), "hostport_")+".md")])
		if !strings.HasPrefix(page, "---\npage_title: \""+typ.Name()+" Resource - hostport\"") {
			t.Errorf("%s has no page, or one without its front matter", typ.Name())
		}
	}
	index := string(pages["index.md"])
	if !strings.Contains(index, `required_version = ">= `+provider.MinimumVersion+`"`) {
		t.Error("the index does not state the minimum Terraform and OpenTofu version")
	}
}

// The index states how a private repository is reached, and that connecting a GitHub
// account is portal-only.
func TestTheIndexSaysConnectingAGitHubAccountIsPortalOnly(t *testing.T) {
	pages, err := render()
	if err != nil {
		t.Fatal(err)
	}
	index := string(pages["index.md"])
	for _, want := range []string{
		"## GitHub repositories",
		"Connecting an account is portal-only",
		"Neither this provider nor the API can connect one",
		"no person attached to the resource",
	} {
		if !strings.Contains(index, want) {
			t.Errorf("the index does not say %q", want)
		}
	}
}

func TestAPageMarksWriteOnlySecretsAndKeepsPlaceholders(t *testing.T) {
	pages, err := render()
	if err != nil {
		t.Fatal(err)
	}
	app := string(pages[filepath.Join("resources", "app.md")])
	if !strings.Contains(app, "- `secret_env_wo` (Map of String, Sensitive, Write-only)") {
		t.Error("app.md does not mark secret_env_wo write-only")
	}
	for path, page := range pages {
		if strings.Contains(strings.SplitN(string(page), "```", 2)[0], "<owner_label>") {
			t.Errorf("%s writes <owner_label> as markup, which the registry drops", path)
		}
	}
}

func TestCompareNamesAStaleMissingAndLeftOverPage(t *testing.T) {
	pages, err := render()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := write(dir, pages); err != nil {
		t.Fatal(err)
	}
	if stale := compare(dir, pages); len(stale) > 0 {
		t.Fatalf("pages just written: %v", stale)
	}
	_ = os.WriteFile(filepath.Join(dir, "resources", "app.md"), []byte("old"), 0o644)
	_ = os.Remove(filepath.Join(dir, "index.md"))
	_ = os.WriteFile(filepath.Join(dir, "resources", "gone.md"), []byte("old"), 0o644)
	got := strings.Join(compare(dir, pages), "\n")
	for _, want := range []string{"app.md: not what", "index.md: missing", "gone.md: no resource"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in:\n%s", want, got)
		}
	}
}
