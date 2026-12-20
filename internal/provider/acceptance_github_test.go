package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// TestAcceptanceAServicePrincipalDeploysAPrivateRepositoryItsOrganizationsConnectionGrants verifies deploying from an
// organization-connected private GitHub repository via a service principal (with no personal GitHub link attached),
// planning no change afterward, and destroying the app.
//
// Beyond newAcc's settings it needs a stack that builds apps and a GitHub account connected to the service principal's
// organization under Organization → Integrations, granting HOSTPORT_ACC_PRIVATE_REPOSITORY (https://github.com/owner/name,
// private), with HOSTPORT_ACC_PRIVATE_BRANCH as its branch (main if unset). Skipped when HOSTPORT_ACC_PRIVATE_REPOSITORY
// is unset.
func TestAcceptanceAServicePrincipalDeploysAPrivateRepositoryItsOrganizationsConnectionGrants(t *testing.T) {
	repository := os.Getenv("HOSTPORT_ACC_PRIVATE_REPOSITORY")
	if os.Getenv("TF_ACC") != "" && repository == "" {
		t.Skip("HOSTPORT_ACC_PRIVATE_REPOSITORY is not set: it needs a connected GitHub account granting a private repository")
	}
	a := newAcc(t)
	branch := os.Getenv("HOSTPORT_ACC_PRIVATE_BRANCH")
	if branch == "" {
		branch = "main"
	}
	fullName := strings.TrimSuffix(strings.TrimPrefix(repository, "https://github.com/"), ".git")
	if !strings.HasPrefix(repository, "https://github.com/") || strings.Count(fullName, "/") != 1 {
		t.Fatalf("HOSTPORT_ACC_PRIVATE_REPOSITORY is %q, not https://github.com/owner/name", repository)
	}

	granted := grantedPrivately(t, fullName)
	if !granted {
		t.Fatalf("no active GitHub account connected to the service principal's organization grants %s as a private repository", fullName)
	}

	suffix := fmt.Sprintf("%x", time.Now().UnixNano())[8:]
	a.write(map[string]string{"provider.tf": accProvider, "main.tf": fmt.Sprintf(`resource "hostport_project" "acc" {
  name = "acc-git-%[1]s"
}

resource "hostport_app" "private" {
  project_id = hostport_project.acc.id
  name       = "acc-private-%[1]s"
  source = {
    repository = %[2]q
    branch     = %[3]q
  }
}
`, suffix, repository, branch)})
	t.Cleanup(func() {
		if code, out := a.run("destroy", "-auto-approve", "-input=false", "-no-color"); code != 0 {
			t.Logf("cleanup destroy exited %d:\n%s", code, out)
		}
	})

	a.must("apply", "-auto-approve", "-input=false", "-no-color")
	if state := fmt.Sprint(a.attribute("hostport_app.private", "state")); strings.EqualFold(state, "Failed") {
		t.Fatalf("the app from %s is %s: its build could not read the repository through the organization's connection", fullName, state)
	}
	source, _ := a.attribute("hostport_app.private", "source").(map[string]any)
	if source["repository"] != repository {
		t.Errorf("the app's source.repository reads back as %v, not %s", source["repository"], repository)
	}
	a.noChange("right after the create from a private repository")

	a.must("destroy", "-auto-approve", "-input=false", "-no-color")
	if text := a.stateText(); strings.Contains(text, `"type": "hostport_`) {
		t.Fatalf("the state still holds resources after the destroy:\n%s", text)
	}
}

// grantedPrivately asks the API, as the provider's own client signs in, whether an active connected account grants the
// repository as a private one.
func grantedPrivately(t *testing.T, fullName string) bool {
	t.Helper()
	base, err := apiBase(os.Getenv("HOSTPORT_API_URL"))
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{
		base:         base,
		http:         &http.Client{Timeout: 60 * time.Second, CheckRedirect: refuseRedirect},
		clientID:     os.Getenv("HOSTPORT_CLIENT_ID"),
		clientSecret: os.Getenv("HOSTPORT_CLIENT_SECRET"),
		userAgent:    "terraform-provider-hostport/acceptance",
		poll:         time.Second,
	}
	ctx := context.Background()
	var accounts struct {
		Accounts []struct {
			ID    string `json:"id"`
			State string `json:"state"`
		} `json:"accounts"`
	}
	read := func(path string, into any) {
		r, err := c.send(ctx, request{method: http.MethodGet, path: path, retry: true})
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		if r.status != http.StatusOK {
			t.Fatalf("GET %s answered %d: %s", path, r.status, r.body)
		}
		if err := json.Unmarshal(r.body, into); err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
	}
	read("/v1/integrations/github/accounts", &accounts)
	for _, account := range accounts.Accounts {
		if account.State != "active" {
			continue
		}
		var page struct {
			Repositories []struct {
				FullName string `json:"fullName"`
				Private  bool   `json:"private"`
			} `json:"repositories"`
		}
		read("/v1/integrations/github/accounts/"+account.ID+"/repositories?take=100&name="+url.QueryEscape(fullName), &page)
		for _, r := range page.Repositories {
			if strings.EqualFold(r.FullName, fullName) && r.Private {
				return true
			}
		}
	}
	return false
}
