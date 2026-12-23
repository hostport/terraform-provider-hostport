package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
)

const testProject = "0b9d2f6e-6a51-4c3e-9b1e-0f2a4c7d8e01"

// fakeAPI is the desired-state API as far as the provider calls it, in memory: resources by id with their canonical
// settings, an ETag that changes with each write, an owner a write must match, and every request recorded.
type fakeAPI struct {
	t      *testing.T
	server *httptest.Server

	mu       sync.Mutex
	rows     map[string]*fakeRow
	ids      int
	requests []recorded
	// afterCreate are the settings keys a create refuses as written_after_create.
	afterCreate map[string]bool
	operations  map[string]string
	// operationAnswers returns the GET /v1/operations/{id} payload when set, letting tests drive retention or failure steps.
	operationAnswers func(id, rowID string, call int) map[string]any
	operationCalls   map[string]int
	// postHook runs before a POST creates a row; a non-zero status responds with that status and JSON payload.
	postHook func(project, key string, body map[string]any) (int, map[string]any)
	// putHook runs before a PUT mutates the row; a non-zero status refuses the write with that error.
	putHook  func(row *fakeRow, body map[string]any) (status int, code, detail string)
	projects map[string]map[string]any
	// projectResources counts the resources a project's delete is refused for.
	projectResources int
	// projectCentre is whether a project holds the untouched Observability Center the platform made, which its delete
	// takes with it (ProjectService) and answers 202 for.
	projectCentre bool
	// importAnswer changes what an import answers, as an API that answers wrongly would.
	importAnswer func(dto map[string]any)
}

type fakeRow struct {
	id, project, key, resourceType, name, owner, state string
	version                                            int
	settings                                           map[string]any
	values                                             map[string]string
}

type recorded struct {
	method, path string
	header       http.Header
	body         map[string]any
}

var keyedLists = map[string]bool{"env": true, "types": true, "sources": true, "webhooks": true}

var resourceTypes = map[string]string{
	"apps": "app", "containers": "container", "databases": "database", "events": "events.bus",
	"observability": "telemetry.center", "queues": "jobs.queue", "scheduler": "scheduler.clock",
}

func newFakeAPI(t *testing.T) *fakeAPI {
	f := &fakeAPI{t: t, rows: map[string]*fakeRow{}, afterCreate: map[string]bool{}, operations: map[string]string{},
		operationCalls: map[string]int{}, projects: map[string]map[string]any{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (r *fakeRow) etag() string { return fmt.Sprintf(`"%s-%d"`, r.id, r.version) }

func (r *fakeRow) dto() map[string]any {
	// Marshalled as stored, so a JSON value kept raw reads back in the order it was written, as the API's does.
	settings, _ := json.Marshal(r.settings)
	return map[string]any{"id": r.id, "name": r.name, "owner": r.owner, "state": r.state, "etag": r.etag(),
		"settings": json.RawMessage(settings)}
}

func clone(v any) map[string]any {
	raw, _ := json.Marshal(v)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

// add stores a resource as if made outside Terraform.
func (f *fakeAPI) add(key, name, owner string, settings map[string]any) *fakeRow {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.addLocked(key, name, owner, settings)
}

func (f *fakeAPI) addLocked(key, name, owner string, settings map[string]any) *fakeRow {
	f.ids++
	row := &fakeRow{id: fmt.Sprintf("7f0e7a8e-0000-4000-8000-%012d", f.ids), project: testProject, key: key,
		resourceType: resourceTypes[key], name: name, owner: owner, state: "Active", version: 1,
		settings: clone(settings), values: map[string]string{}}
	f.rows[row.id] = row
	return row
}

func (f *fakeAPI) row(name string) *fakeRow {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, row := range f.rows {
		if row.name == name {
			return row
		}
	}
	return nil
}

func (f *fakeAPI) calls(method, suffix string) []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []recorded
	for _, r := range f.requests {
		if r.method == method && strings.HasSuffix(r.path, suffix) {
			out = append(out, r)
		}
	}
	return out
}

func (f *fakeAPI) find(project, key, reference string) *fakeRow {
	for _, row := range f.rows {
		if row.project == project && row.key == key && (row.id == reference || row.name == reference) {
			return row
		}
	}
	return nil
}

func answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	if dto, ok := body.(map[string]any); ok {
		if tag, ok := dto["etag"].(string); ok {
			w.Header().Set("ETag", tag)
		}
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func refuse(w http.ResponseWriter, status int, code, detail string) {
	answer(w, status, map[string]any{"error": code, "detail": detail})
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/auth/token" {
		_ = r.ParseForm()
		if r.Form.Get("grant_type") != "client_credentials" || r.Form.Get("client_secret") != "sp-secret" {
			refuse(w, http.StatusUnauthorized, "invalid_client", "The client id or secret is wrong.")
			return
		}
		answer(w, http.StatusOK, map[string]any{"access_token": "token-1", "token_type": "Bearer", "expires_in": 3600})
		return
	}
	if r.Header.Get("Authorization") != "Bearer token-1" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, recorded{method: r.Method, path: r.URL.Path, header: r.Header.Clone(), body: body})

	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case parts[1] == "projects" && len(parts) <= 3:
		f.project(w, r, parts, body)
	case len(parts) == 3 && parts[1] == "resources":
		row := f.rows[parts[2]]
		if row == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		answer(w, http.StatusOK, map[string]any{"id": row.id, "projectId": row.project, "type": row.resourceType, "name": row.name})
	case len(parts) == 3 && parts[1] == "operations":
		id := f.operations[parts[2]]
		f.operationCalls[parts[2]]++
		if f.operationAnswers != nil {
			if payload := f.operationAnswers(parts[2], id, f.operationCalls[parts[2]]); payload != nil {
				answer(w, http.StatusOK, payload)
				return
			}
		}
		if row := f.rows[id]; row != nil && row.state != "Deleting" {
			row.state = "Deleting"
			answer(w, http.StatusOK, map[string]any{"id": parts[2], "kind": "delete", "status": "running",
				"step": map[string]any{"code": "teardown", "message": "Removing from its region."}})
			return
		}
		delete(f.rows, id)
		answer(w, http.StatusOK, map[string]any{"id": parts[2], "kind": "delete", "status": "succeeded",
			"step": map[string]any{"code": "done", "message": "Deleted."}})
	case len(parts) == 6 && r.Method == http.MethodPost:
		f.create(w, r, parts[3], parts[5], body)
	case len(parts) == 7 || (len(parts) == 8 && parts[7] == "import"):
		row := f.find(parts[3], parts[5], parts[6])
		if row == nil {
			refuse(w, http.StatusNotFound, "not_found", "No such resource.")
			return
		}
		f.item(w, r, row, body, len(parts) == 8)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeAPI) create(w http.ResponseWriter, r *http.Request, project, key string, body map[string]any) {
	owner := r.Header.Get("Hostport-Owner")
	if !strings.HasPrefix(owner, "terraform/") || r.Header.Get("Idempotency-Key") == "" {
		refuse(w, http.StatusBadRequest, "invalid_owner", "A create states a Terraform owner and an idempotency key.")
		return
	}
	if f.postHook != nil {
		if status, payload := f.postHook(project, key, body); status != 0 {
			answer(w, status, payload)
			return
		}
	}
	settings, _ := body["settings"].(map[string]any)
	var findings []any
	for key := range settings {
		if f.afterCreate[key] {
			findings = append(findings, map[string]any{"code": "written_after_create", "message": key + " is written by an update.",
				"path": "settings." + key})
		}
	}
	if findings != nil {
		answer(w, http.StatusUnprocessableEntity, map[string]any{"error": "blueprint_invalid", "detail": "Not valid.", "findings": findings})
		return
	}
	name, _ := body["name"].(string)
	if f.find(project, key, name) != nil {
		refuse(w, http.StatusConflict, "name_taken", name+" is taken.")
		return
	}
	row := f.addLocked(key, name, owner, settings)
	row.state = "Provisioning"
	f.take(row, body)
	answer(w, http.StatusCreated, row.dto())
}

// take keeps each secret's value apart from the settings, as the API does.
func (f *fakeAPI) take(row *fakeRow, body map[string]any) {
	secrets, _ := body["secrets"].([]any)
	for _, s := range secrets {
		secret, _ := s.(map[string]any)
		row.values[secret["address"].(string)] = secret["value"].(string)
	}
}

func (f *fakeAPI) item(w http.ResponseWriter, r *http.Request, row *fakeRow, body map[string]any, importing bool) {
	owner := r.Header.Get("Hostport-Owner")
	switch {
	case importing:
		if row.owner != "" && row.owner != owner {
			answer(w, http.StatusConflict, map[string]any{"error": "resource_owned_elsewhere",
				"detail": row.name + " is owned by " + row.owner + ".", "owner": row.owner})
			return
		}
		row.owner = owner
		dto := row.dto()
		if f.importAnswer != nil {
			f.importAnswer(dto)
		}
		answer(w, http.StatusOK, dto)
	case r.Method == http.MethodGet:
		dto := row.dto()
		if row.state == "Provisioning" {
			row.state = "Active"
		}
		answer(w, http.StatusOK, dto)
	case strings.TrimSpace(r.Header.Get("If-Match")) == "":
		refuse(w, http.StatusPreconditionRequired, "precondition_required",
			"Send If-Match with the ETag of your last read of "+row.name+", so a change made since is not overwritten.")
	case r.Header.Get("If-Match") != row.etag():
		refuse(w, http.StatusPreconditionFailed, "precondition_failed", "Changed since read.")
	case owner != row.owner:
		answer(w, http.StatusConflict, map[string]any{"error": "resource_owned_elsewhere", "detail": "Owned by " + row.owner + ".",
			"owner": row.owner})
	case r.Method == http.MethodPut:
		if f.putHook != nil {
			if status, code, detail := f.putHook(row, body); status != 0 {
				refuse(w, status, code, detail)
				return
			}
		}
		settings, _ := body["settings"].(map[string]any)
		before := clone(row.settings)
		for key, value := range settings {
			if keyedLists[key] {
				row.settings[key] = mergeByName(row.settings[key], value)
			} else {
				row.settings[key] = value
			}
		}
		f.take(row, body)
		if !reflect.DeepEqual(before, clone(row.settings)) || body["secrets"] != nil {
			row.version++
		}
		answer(w, http.StatusOK, row.dto())
	case r.Method == http.MethodDelete:
		id := fmt.Sprintf("op-%s", row.id)
		f.operations[id] = row.id
		answer(w, http.StatusAccepted, map[string]any{"id": id, "status": "accepted"})
	}
}

func mergeByName(stored, given any) []any {
	out, _ := stored.([]any)
	out = append([]any(nil), out...)
	for _, entry := range given.([]any) {
		replaced := false
		for i, have := range out {
			if nameOf(have) == nameOf(entry) {
				out[i], replaced = entry, true
			}
		}
		if !replaced {
			out = append(out, entry)
		}
	}
	return out
}

func (f *fakeAPI) project(w http.ResponseWriter, r *http.Request, parts []string, body map[string]any) {
	if len(parts) == 2 && r.Method == http.MethodPost {
		id := fmt.Sprintf("0b9d2f6e-0000-4000-8000-%012d", len(f.projects)+1)
		project := map[string]any{"id": id, "name": body["name"], "description": body["description"], "defaultRegionCode": "se-sto"}
		if region, ok := body["defaultRegionCode"]; ok {
			project["defaultRegionCode"] = region
		}
		f.projects[id] = project
		answer(w, http.StatusCreated, project)
		return
	}
	project := f.projects[parts[len(parts)-1]]
	switch {
	case project == nil:
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodGet:
		answer(w, http.StatusOK, project)
	case r.Method == http.MethodPut:
		for _, key := range []string{"name", "description", "defaultRegionCode"} {
			project[key] = body[key]
		}
		answer(w, http.StatusOK, project)
	case r.Method == http.MethodDelete && f.projectResources > 0:
		// As ProjectService answers it: the projects routes refuse as {code, message}, not {error, detail}.
		answer(w, http.StatusConflict, map[string]any{"code": "project_not_empty",
			"message": "Project still contains 1 resource(s). Delete them first."})
	case r.Method == http.MethodDelete && f.projectCentre:
		delete(f.projects, project["id"].(string))
		f.operations["project-delete"] = ""
		answer(w, http.StatusAccepted, map[string]any{"id": "project-delete", "status": "accepted"})
	case r.Method == http.MethodDelete:
		delete(f.projects, project["id"].(string))
		w.WriteHeader(http.StatusNoContent)
	}
}
