package provider

import (
	"context"
	"net/http"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// projectResource is hostport_project, over /v1/projects.
type projectResource struct {
	client *Client
}

var (
	_ resource.ResourceWithConfigure   = (*projectResource)(nil)
	_ resource.ResourceWithImportState = (*projectResource)(nil)
)

type projectModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Description       types.String `tfsdk:"description"`
	DefaultRegionCode types.String `tfsdk:"default_region_code"`
}

func (r *projectResource) Metadata(_ context.Context, _ resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = "hostport_project"
}

func (r *projectResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = rschema.Schema{
		Description: "A Hostport project. Deleting it is refused while it holds resources.",
		Attributes: map[string]rschema.Attribute{
			"id":   rschema.StringAttribute{Computed: true, Description: "The project's id.", PlanModifiers: keep},
			"name": rschema.StringAttribute{Required: true, Description: "The project's name."},
			"description": rschema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keep,
				Description: "The project's description."},
			"default_region_code": rschema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keep,
				Description: "The region a resource created in the project is placed in when it names none, such as se-sto."},
		},
	}
}

func (r *projectResource) Configure(_ context.Context, req resource.ConfigureRequest, _ *resource.ConfigureResponse) {
	if client, ok := req.ProviderData.(*Client); ok {
		r.client = client
	}
}

func (m projectModel) body() map[string]any {
	body := map[string]any{"name": m.Name.ValueString()}
	if !m.Description.IsUnknown() && !m.Description.IsNull() {
		body["description"] = m.Description.ValueString()
	}
	if !m.DefaultRegionCode.IsUnknown() && !m.DefaultRegionCode.IsNull() {
		body["defaultRegionCode"] = m.DefaultRegionCode.ValueString()
	}
	return body
}

func modelOf(p *Project) projectModel {
	return projectModel{
		ID:                types.StringValue(p.ID),
		Name:              types.StringValue(p.Name),
		Description:       types.StringPointerValue(p.Description),
		DefaultRegionCode: types.StringPointerValue(p.DefaultRegionCode),
	}
}

func projectPath(id string) string { return "/v1/projects/" + url.PathEscape(id) }

func (r *projectResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	created, err := r.client.project(ctx, http.MethodPost, "/v1/projects", plan.body(), http.StatusCreated, http.StatusOK)
	if err != nil {
		resp.Diagnostics.AddError("Creating project "+plan.Name.ValueString(), err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, modelOf(created))...)
}

func (r *projectResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	read, err := r.client.project(ctx, http.MethodGet, projectPath(state.ID.ValueString()), nil, http.StatusOK)
	if err != nil {
		resp.Diagnostics.AddError("Reading project "+state.Name.ValueString(), err.Error())
		return
	}
	if read == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, modelOf(read))...)
}

func (r *projectResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state projectModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	updated, err := r.client.project(ctx, http.MethodPut, projectPath(state.ID.ValueString()), plan.body(), http.StatusOK)
	if err != nil {
		resp.Diagnostics.AddError("Updating project "+state.Name.ValueString(), err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, modelOf(updated))...)
}

func (r *projectResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state projectModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || r.client == nil {
		return
	}
	res, err := r.client.send(ctx, request{method: http.MethodDelete, path: projectPath(state.ID.ValueString())})
	if err == nil {
		switch res.status {
		case http.StatusNoContent, http.StatusNotFound:
		case http.StatusAccepted:
			// A project left with only the Observability Center the platform made beside it is deleted with that
			// centre, whose delete its operation follows.
			err = r.client.follow(ctx, res.body)
		default:
			err = refusal(res)
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Deleting project "+state.Name.ValueString(), err.Error())
	}
}

func (r *projectResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
