package provider

import (
	"strings"
	"testing"
)

func TestAProjectIsCreatedChangedImportedAndDeletedOnlyWhenEmpty(t *testing.T) {
	h := newHarness(t)
	config := map[string]any{"name": "shop", "description": "The shop"}
	applied := h.mustRefresh(h.mustApply("hostport_project", nil, config))
	if applied.state["default_region_code"] != "se-sto" || applied.state["id"] == nil {
		t.Errorf("state after create: %v", applied.state)
	}
	if ok, diff := h.unchanged(applied, config); !ok {
		t.Errorf("a plan right after the create changes something:\n%s", diff)
	}

	applied = h.mustRefresh(h.mustApply("hostport_project", applied, map[string]any{"name": "shop", "description": "Shop"}))
	if put := h.api.calls("PUT", "")[0].body; put["description"] != "Shop" || put["defaultRegionCode"] != "se-sto" {
		t.Errorf("the update sent %v", put)
	}

	imported, diags := h.importID("hostport_project", applied.state["id"].(string))
	noErrors(t, "importing the project", diags)
	if ok, diff := h.unchanged(imported, map[string]any{"name": "shop", "description": "Shop", "default_region_code": "se-sto"}); !ok {
		t.Errorf("the plan after an import changes something:\n%s", diff)
	}

	h.api.projectResources = 1
	if e := errorsOf(h.destroy(applied)); !strings.Contains(e, "Project still contains 1 resource(s)") {
		t.Errorf("deleting a project that holds resources answered %q", e)
	}
	h.api.projectResources = 0
	noErrors(t, "deleting the empty project", h.destroy(applied))
	if len(h.api.projects) != 0 {
		t.Error("the project was not deleted")
	}
}

// Destroying a project that still holds a platform-managed Observability Center returns HTTP 202 and must follow the
// delete operation until completion.
func TestAProjectDeletedWithThePlatformsCentreFollowsTheDeletesOperation(t *testing.T) {
	h := newHarness(t)
	applied := h.mustApply("hostport_project", nil, map[string]any{"name": "shop"})
	h.api.projectCentre = true

	noErrors(t, "deleting a project that holds only the platform's centre", h.destroy(applied))
	if len(h.api.projects) != 0 || len(h.api.calls("GET", "/v1/operations/project-delete")) != 1 {
		t.Errorf("projects %v; the delete's operation was read %d time(s)", h.api.projects,
			len(h.api.calls("GET", "/v1/operations/project-delete")))
	}
}
