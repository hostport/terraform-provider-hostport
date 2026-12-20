package provider

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Acceptance tests build the provider from this tree and run Terraform against a live Hostport API.
// They run only with TF_ACC set and require HOSTPORT_API_URL, HOSTPORT_CLIENT_ID, HOSTPORT_CLIENT_SECRET,
// and HOSTPORT_ACC_TERRAFORM (path to the terraform binary).

type acc struct {
	t         *testing.T
	terraform string
	dir       string
	env       []string
	// token is var.token, given as TF_VAR_token: an argument is readable in /proc by every user of the machine.
	token string
}

func newAcc(t *testing.T) *acc {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("TF_ACC is not set: acceptance tests run against a live Hostport API")
	}
	for _, name := range []string{"HOSTPORT_API_URL", "HOSTPORT_CLIENT_ID", "HOSTPORT_CLIENT_SECRET", "HOSTPORT_ACC_TERRAFORM"} {
		if os.Getenv(name) == "" {
			t.Fatalf("%s is not set", name)
		}
	}
	plugins := t.TempDir()
	build := exec.Command("go", "build", "-o", filepath.Join(plugins, "terraform-provider-hostport"), "github.com/hostport/terraform-provider-hostport")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building the provider: %v\n%s", err, out)
	}
	cliConfig := filepath.Join(t.TempDir(), "terraformrc")
	if err := os.WriteFile(cliConfig, []byte(fmt.Sprintf("provider_installation {\n  dev_overrides {\n    \"hostport/hostport\" = %q\n  }\n  direct {}\n}\n", plugins)), 0o600); err != nil {
		t.Fatal(err)
	}
	return &acc{t: t, terraform: os.Getenv("HOSTPORT_ACC_TERRAFORM"), dir: t.TempDir(),
		env: append(os.Environ(), "TF_CLI_CONFIG_FILE="+cliConfig, "TF_IN_AUTOMATION=1", "CHECKPOINT_DISABLE=1")}
}

// write replaces the configuration with these files.
func (a *acc) write(files map[string]string) {
	a.t.Helper()
	entries, _ := os.ReadDir(a.dir)
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tf") {
			_ = os.Remove(filepath.Join(a.dir, e.Name()))
		}
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(a.dir, name), []byte(text), 0o600); err != nil {
			a.t.Fatal(err)
		}
	}
}

// run runs terraform and answers its exit code and output.
func (a *acc) run(args ...string) (int, string) {
	a.t.Helper()
	cmd := exec.Command(a.terraform, args...)
	cmd.Dir, cmd.Env = a.dir, append(append([]string{}, a.env...), "TF_VAR_token="+a.token)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	code := 0
	if exit, ok := err.(*exec.ExitError); ok {
		code = exit.ExitCode()
	} else if err != nil {
		a.t.Fatalf("terraform %s: %v", strings.Join(args, " "), err)
	}
	return code, out.String()
}

func (a *acc) must(args ...string) string {
	a.t.Helper()
	code, out := a.run(args...)
	if code != 0 {
		a.t.Fatalf("terraform %s exited %d:\n%s", strings.Join(args, " "), code, out)
	}
	return out
}

// planned answers the saved plan's resource changes, as terraform show -json gives them.
func (a *acc) planned(vars ...string) (int, []map[string]any, string) {
	a.t.Helper()
	args := append([]string{"plan", "-input=false", "-no-color", "-detailed-exitcode", "-out=acc.tfplan"}, vars...)
	code, out := a.run(args...)
	if code == 1 {
		a.t.Fatalf("terraform plan failed:\n%s", out)
	}
	var plan struct {
		ResourceChanges []map[string]any `json:"resource_changes"`
	}
	if err := json.Unmarshal([]byte(a.must("show", "-json", "acc.tfplan")), &plan); err != nil {
		a.t.Fatal(err)
	}
	return code, plan.ResourceChanges, out
}

func actions(change map[string]any) string {
	list, _ := change["change"].(map[string]any)["actions"].([]any)
	parts := make([]string, 0, len(list))
	for _, v := range list {
		parts = append(parts, fmt.Sprint(v))
	}
	return strings.Join(parts, ",")
}

// noChange fails unless a plan of the configuration as it is changes nothing.
func (a *acc) noChange(doing string, vars ...string) {
	a.t.Helper()
	code, changes, out := a.planned(vars...)
	if code != 0 {
		var what []string
		for _, c := range changes {
			if act := actions(c); act != "no-op" && act != "read" {
				what = append(what, fmt.Sprintf("%s: %s", c["address"], act))
			}
		}
		a.t.Fatalf("%s: the plan changes something (%s):\n%s", doing, strings.Join(what, "; "), out)
	}
}

func (a *acc) stateText() string {
	a.t.Helper()
	text, err := os.ReadFile(filepath.Join(a.dir, "terraform.tfstate"))
	if err != nil {
		a.t.Fatal(err)
	}
	return string(text)
}

func (a *acc) attribute(address, name string) any {
	a.t.Helper()
	var state struct {
		Values struct {
			RootModule struct {
				Resources []struct {
					Address string         `json:"address"`
					Values  map[string]any `json:"values"`
				} `json:"resources"`
			} `json:"root_module"`
		} `json:"values"`
	}
	if err := json.Unmarshal([]byte(a.must("show", "-json")), &state); err != nil {
		a.t.Fatal(err)
	}
	for _, r := range state.Values.RootModule.Resources {
		if r.Address == address {
			return r.Values[name]
		}
	}
	a.t.Fatalf("%s is not in the state", address)
	return nil
}

const accProvider = `terraform {
  required_providers {
    hostport = { source = "hostport/hostport" }
  }
}

provider "hostport" {
  owner_label = "acceptance"
}

variable "token" {
  type      = string
  sensitive = true
  ephemeral = true
}
`

func accMain(suffix, region string, maxAttempts int, tokenVersion int) string {
	return fmt.Sprintf(`resource "hostport_project" "acc" {
  name = "acc-%[1]s"
}

resource "hostport_jobs_queue" "jobs" {
  project_id   = hostport_project.acc.id
  name         = "acc-jobs-%[1]s"
  max_attempts = %[3]d%[2]s
}

resource "hostport_iam_pool" "users" {
  project_id = hostport_project.acc.id
  name       = "acc-users-%[1]s"
}

# A function carries the write-only secret rather than an app so this test does not require a build pipeline;
# write-only secret handling is shared across all resource types.
resource "hostport_function" "fn" {
  project_id = hostport_project.acc.id
  name       = "acc-fn-%[1]s"
  runtime    = "nodejs22"
  env = {
    GREETING = "hello"
  }
  secret_env_wo         = { API_TOKEN = var.token }
  secret_env_wo_version = %[4]d
}
`, suffix, region, maxAttempts, tokenVersion)
}

// TestAcceptanceTheProviderCreatesPlansImportsReplacesAndDestroysAgainstTheAPI verifies resource lifecycle end to end: create-only
// fields force a replace, server defaults read back as optional and computed values, a secret is write-only with a
// version and is in neither the state nor a plan, an import by id and by project and name plans no change, and a
// destroy removes what was created.
func TestAcceptanceTheProviderCreatesPlansImportsReplacesAndDestroysAgainstTheAPI(t *testing.T) {
	a := newAcc(t)
	suffix := fmt.Sprintf("%x", time.Now().UnixNano())[8:]
	sentinel := "acc-sentinel-" + suffix + "-never-stored"
	a.token = sentinel
	a.write(map[string]string{"provider.tf": accProvider, "main.tf": accMain(suffix, "", 4, 1)})

	t.Cleanup(func() {
		if code, out := a.run("destroy", "-auto-approve", "-input=false", "-no-color"); code != 0 {
			t.Logf("cleanup destroy exited %d:\n%s", code, out)
		}
	})

	a.must("apply", "-auto-approve", "-input=false", "-no-color")
	if strings.Contains(a.stateText(), sentinel) {
		t.Fatal("the secret's value is in the state")
	}
	a.noChange("right after the create")
	if text, _ := os.ReadFile(filepath.Join(a.dir, "acc.tfplan")); bytes.Contains(text, []byte(sentinel)) {
		t.Fatal("the secret's value is in a saved plan")
	}
	if show := a.must("show", "-json", "acc.tfplan"); strings.Contains(show, sentinel) {
		t.Fatal("the secret's value is in the plan's JSON")
	}

	// Optional and computed: what the configuration leaves out reads back as the server's default.
	if v := a.attribute("hostport_jobs_queue.jobs", "max_messages"); v == nil {
		t.Error("max_messages, left out, did not read back as the server's default")
	}
	if v := a.attribute("hostport_jobs_queue.jobs", "owner"); v != "terraform/acceptance" {
		t.Errorf("the queue's owner is %v, not terraform/acceptance", v)
	}
	if v := a.attribute("hostport_function.fn", "secret_env_wo"); v != nil {
		t.Errorf("the write-only secrets read back as %v", v)
	}

	// An in-place change, and a secret given again only with its version raised.
	a.write(map[string]string{"provider.tf": accProvider, "main.tf": accMain(suffix, "", 5, 1)})
	code, changes, out := a.planned()
	if code != 2 {
		t.Fatalf("a changed max_attempts plans no change:\n%s", out)
	}
	for _, c := range changes {
		if c["address"] == "hostport_jobs_queue.jobs" && actions(c) != "update" {
			t.Errorf("max_attempts plans %s, not an update in place", actions(c))
		}
	}
	a.must("apply", "-auto-approve", "-input=false", "-no-color")
	a.noChange("after the update")
	a.write(map[string]string{"provider.tf": accProvider, "main.tf": accMain(suffix, "", 5, 2)})
	a.token = sentinel + "-rotated"
	code, changes, out = a.planned()
	if code != 2 {
		t.Fatalf("a raised secret version plans no change:\n%s", out)
	}
	for _, c := range changes {
		if c["address"] == "hostport_function.fn" && actions(c) != "update" {
			t.Errorf("a raised secret version plans %s for the function, not an update in place", actions(c))
		}
	}
	a.must("apply", "-auto-approve", "-input=false", "-no-color")
	if strings.Contains(a.stateText(), sentinel) {
		t.Fatal("the rotated secret's value is in the state")
	}
	a.noChange("after the secret was given again")

	// A create-only field forces a replace.
	a.write(map[string]string{"provider.tf": accProvider, "main.tf": accMain(suffix, "\n  region       = \"eu-west-1\"", 5, 2)})
	code, changes, out = a.planned()
	if code != 2 {
		t.Fatalf("a changed region plans no change:\n%s", out)
	}
	replaced := false
	for _, c := range changes {
		if c["address"] == "hostport_jobs_queue.jobs" {
			replaced = actions(c) == "delete,create" || actions(c) == "create,delete"
			if paths, _ := c["change"].(map[string]any)["replace_paths"].([]any); !strings.Contains(fmt.Sprint(paths), "region") {
				t.Errorf("the replace does not name region: %v", paths)
			}
		}
	}
	if !replaced {
		t.Fatalf("a changed region does not replace the queue:\n%s", out)
	}
	a.write(map[string]string{"provider.tf": accProvider, "main.tf": accMain(suffix, "", 5, 2)})

	// An import by id, then by project and name, each planning no change.
	queueID := fmt.Sprint(a.attribute("hostport_jobs_queue.jobs", "id"))
	projectID := fmt.Sprint(a.attribute("hostport_project.acc", "id"))
	for _, id := range []string{queueID, projectID + "/acc-jobs-" + suffix} {
		a.must("state", "rm", "hostport_jobs_queue.jobs")
		a.write(map[string]string{"provider.tf": accProvider, "main.tf": accMain(suffix, "", 5, 2),
			"import.tf": fmt.Sprintf("import {\n  to = hostport_jobs_queue.jobs\n  id = %q\n}\n", id)})
		code, changes, out = a.planned()
		for _, c := range changes {
			if c["address"] == "hostport_jobs_queue.jobs" && actions(c) != "no-op" {
				t.Fatalf("importing by %s plans %s, not only the import:\n%s", id, actions(c), out)
			}
		}
		if !strings.Contains(out, "1 to import") {
			t.Fatalf("importing by %s does not plan the import:\n%s", id, out)
		}
		a.must("apply", "-auto-approve", "-input=false", "-no-color")
		a.noChange("after importing by " + id)
	}
	a.write(map[string]string{"provider.tf": accProvider, "main.tf": accMain(suffix, "", 5, 2)})

	a.must("destroy", "-auto-approve", "-input=false", "-no-color")
	if text := a.stateText(); strings.Contains(text, `"type": "hostport_`) {
		t.Fatalf("the state still holds resources after the destroy:\n%s", text)
	}
}
