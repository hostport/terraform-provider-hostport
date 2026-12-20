package release

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The release workflow's supply chain and key custody: what it runs is pinned by content, and
// the signing key reaches one job.

var (
	usesLine   = regexp.MustCompile(`^\s*(?:-\s+)?uses:\s*(\S+)(.*)$`)
	pinnedUses = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+(?:/[A-Za-z0-9_./-]+)?@[0-9a-f]{40}$`)
	versionTag = regexp.MustCompile(`^\s*#\s*v\d+\.\d+\.\d+\s*$`)
	jobLine    = regexp.MustCompile(`^  ([A-Za-z0-9_-]+):\s*$`)
	// secretRead is a read of the secrets context however it is spelt (secrets.X, secrets['X'], toJSON(secrets), any
	// spacing or case), or a called workflow's secrets: inherit.
	secretRead = regexp.MustCompile(`(?im)\$\{\{[^}]*\bsecrets\b|^\s*secrets:\s*inherit\b`)
)

func workflow(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(data), "\n")
}

// jobs splits the workflow's lines by job, under jobs:.
func jobs(lines []string) map[string][]string {
	out := map[string][]string{}
	in, job := false, ""
	for _, line := range lines {
		switch {
		case line == "jobs:":
			in = true
		case in && line != "" && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "#"):
			in = false
		case in:
			if m := jobLine.FindStringSubmatch(line); m != nil {
				job = m[1]
			}
			if job != "" {
				out[job] = append(out[job], line)
			}
		}
	}
	return out
}

// secretReads counts the secrets each job reads, under "" those read outside every job, as a workflow-level env: that
// every job gets.
func secretReads(lines []string) map[string]int {
	out := map[string]int{}
	outside := len(secretRead.FindAllString(strings.Join(lines, "\n"), -1))
	for name, job := range jobs(lines) {
		if n := len(secretRead.FindAllString(strings.Join(job, "\n"), -1)); n > 0 {
			out[name] = n
			outside -= n
		}
	}
	if outside > 0 {
		out[""] = outside
	}
	return out
}

func TestEveryActionIsPinnedByCommitWithItsVersionNamed(t *testing.T) {
	uses := 0
	for i, line := range workflow(t) {
		m := usesLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		uses++
		if !pinnedUses.MatchString(m[1]) {
			t.Errorf("line %d: %s is not an action pinned by a 40-character commit SHA", i+1, m[1])
		}
		if !versionTag.MatchString(m[2]) {
			t.Errorf("line %d: %s does not name the version its commit is, as # vX.Y.Z", i+1, m[1])
		}
	}
	if uses == 0 {
		t.Fatal("the workflow uses no action, so this test reads nothing")
	}
}

func TestTheWorkflowGrantsNothingByDefaultAndRunsOnANamedImage(t *testing.T) {
	lines := workflow(t)
	top := false
	for _, line := range lines {
		if line == "permissions: {}" {
			top = true
		}
		if strings.Contains(line, "runs-on:") && strings.Contains(line, "latest") {
			t.Errorf("%q: a runner image named latest changes under the release without a change here", strings.TrimSpace(line))
		}
	}
	if !top {
		t.Error("the workflow does not set permissions: {} at the top, so a job that names none gets the defaults")
	}
}

func TestOnlyTheSignJobSeesTheSigningKeyAndOnlyInTheReleaseEnvironment(t *testing.T) {
	lines := workflow(t)
	byJob := jobs(lines)
	for _, name := range []string{"build", "sign", "publish"} {
		if byJob[name] == nil {
			t.Fatalf("the workflow has no %s job", name)
		}
	}
	reads := secretReads(lines)
	if reads[""] > 0 {
		t.Error("the workflow reads a secret outside its jobs, which every job then gets: only sign may read one")
	}
	for name, lines := range byJob {
		text := strings.Join(lines, "\n")
		if name != "sign" && reads[name] > 0 {
			t.Errorf("job %s reads a secret: only sign may", name)
		}
		if name == "sign" {
			if reads[name] == 0 {
				t.Error("the sign job reads no secret, so this test no longer sees where the key goes")
			}
			if !regexp.MustCompile(`(?m)^    environment: release$`).MatchString(text) {
				t.Error("the sign job is not in the release environment, whose protection rules hold the key")
			}
			if strings.Contains(text, "contents: write") || strings.Contains(text, "id-token") {
				t.Error("the sign job holds the key and must not also be able to write the repository or mint tokens")
			}
		}
	}
}

func TestASecretReadIsSeenHoweverItIsSpelt(t *testing.T) {
	job := "jobs:\n  build:\n    runs-on: ubuntu-24.04\n"
	cases := map[string]struct{ workflow, reader string }{
		"no spaces":                {job + "    env:\n      KEY: ${{secrets.KEY}}\n", "build"},
		"an index":                 {job + "    env:\n      KEY: ${{ secrets['KEY'] }}\n", "build"},
		"the whole context":        {job + "    env:\n      ALL: ${{ toJSON(secrets) }}\n", "build"},
		"capitals":                 {job + "    env:\n      KEY: ${{ Secrets.KEY }}\n", "build"},
		"after another expression": {job + "    env:\n      KEY: ${{ github.ref }}-${{ secrets.KEY }}\n", "build"},
		"inherited":                {"jobs:\n  build:\n    uses: ./.github/workflows/b.yml\n    secrets: inherit\n", "build"},
		"a workflow env":           {"env:\n  KEY: ${{ secrets.KEY }}\n" + job, ""},
	}
	for name, c := range cases {
		if got := secretReads(strings.Split(c.workflow, "\n")); got[c.reader] != 1 || len(got) != 1 {
			t.Errorf("%s: read %v, want one by %q", name, got, c.reader)
		}
	}
	if got := secretReads(strings.Split(job+"    env:\n      TOKEN: ${{ github.token }}\n", "\n")); len(got) != 0 {
		t.Errorf("a job that reads no secret: %v", got)
	}
}
