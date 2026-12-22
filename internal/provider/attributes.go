package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/float64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/hostport/terraform-provider-hostport/internal/schema"
)

// How a field becomes attributes:
//   - a create-only field forces a replace when the configuration states a new value;
//   - any other field is optional and computed: one the configuration leaves out keeps the value the resource has, as
//     the API leaves a key a write does not state, so the plan keeps the state's value;
//   - a field inside a list's entry is required when the schema requires it, and otherwise optional and computed,
//     without keeping the state's value, since an entry's position may change;
//   - inside a nested attribute Terraform computes, no field is required: there a field the schema requires is optional
//     and computed, and each entry the configuration states is held to it by a validator. Terraform core proposes null
//     for an optional nested attribute the configuration leaves out whenever the state holds a child that is not
//     computed (objchange's optionalValueNotComputable), taking it to have come from configuration, so a pool's clients
//     the API made read as a change on every plan after the create;
//   - a secret is a write-only attribute with a version attribute that sends its value again when raised;
//   - a keyed list of variables, or a block or list holding a write-only attribute, is optional and not computed:
//     Terraform does not let a computed attribute hold a write-only one, and omitted variables stay untouched;
//   - a list of named children with no write-only attribute is optional and computed with keepEmptyChildren: an import
//     whose API answers [] plans no change whether HCL omits the attribute or writes [], while omitting a non-empty
//     list clears it from state so Terraform stops managing those children without removing them on the server.
func attributes(fields []schema.Field, element bool) map[string]rschema.Attribute {
	return nestedAttributes(fields, element, false)
}

// nestedAttributes builds fields; inComputed is whether they sit inside a nested attribute Terraform computes.
func nestedAttributes(fields []schema.Field, element, inComputed bool) map[string]rschema.Attribute {
	required := func(f schema.Field) bool { return element && f.Required && !inComputed }
	out := map[string]rschema.Attribute{}
	for _, f := range fields {
		if element && f.Required && inComputed {
			f.Description = describe(f.Description, "Required in each entry.")
		}
		name := attribute(f)
		switch f.Kind {
		case schema.Secret:
			wo := secretAttribute(f)
			out[wo] = rschema.StringAttribute{
				Optional: true, WriteOnly: true, Sensitive: true,
				Description: writeOnlyNote(f.Description, wo),
			}
			out[versionAttribute(wo)] = rschema.Int64Attribute{
				Optional:    true,
				Description: "Raise it to send " + wo + "'s value again.",
			}
		case schema.Variables:
			wo := secretsAttribute(f)
			out[name] = rschema.MapAttribute{
				ElementType: types.StringType, Optional: true,
				Description: "Plain variables by name. A variable left out is no longer managed here and stays as it is.",
			}
			out[wo] = rschema.MapAttribute{
				ElementType: types.StringType, Optional: true, WriteOnly: true, Sensitive: true,
				Description: writeOnlyNote("Secret variables by name.", wo),
			}
			out[versionAttribute(wo)] = rschema.Int64Attribute{
				Optional:    true,
				Description: "Raise it to send every value in " + wo + " again.",
			}
		case schema.Children:
			computed := !f.HasWriteOnly()
			a := rschema.ListNestedAttribute{
				NestedObject: rschema.NestedAttributeObject{Attributes: nestedAttributes(f.Fields, true, inComputed || computed)},
				Optional:     true, Computed: computed,
				Description: describe(f.Description, "Entries are matched by name. An entry left out is no longer managed here and stays as it is."),
			}
			if inComputed || computed {
				a.NestedObject.Validators = requiredIn(f.Fields)
			}
			if computed && !element {
				a.PlanModifiers = []planmodifier.List{keepEmptyChildren{}}
			}
			out[name] = a
		case schema.Objects:
			computed := !f.HasWriteOnly() && !required(f)
			a := rschema.ListNestedAttribute{
				NestedObject: rschema.NestedAttributeObject{Attributes: nestedAttributes(f.Fields, true, inComputed || computed)},
				Optional:     !required(f), Required: required(f), Computed: computed,
				Description: describe(f.Description, "Written whole: the list stated replaces the one the resource has."),
			}
			if inComputed || computed {
				a.NestedObject.Validators = requiredIn(f.Fields)
			}
			if a.Computed && !element {
				a.PlanModifiers = []planmodifier.List{listplanmodifier.UseStateForUnknown()}
			}
			out[name] = a
		case schema.Object:
			computed := !f.HasWriteOnly() && !required(f)
			a := rschema.SingleNestedAttribute{
				Attributes: nestedAttributes(f.Fields, element, inComputed || computed),
				Optional:   !required(f), Required: required(f), Computed: computed,
				Description: f.Description,
			}
			if element && (inComputed || computed) {
				a.Validators = requiredIn(f.Fields)
			}
			if computed && !element {
				a.PlanModifiers = []planmodifier.Object{objectplanmodifier.UseStateForUnknown()}
			}
			out[name] = a
		default:
			out[name] = scalar(f, element, required(f))
		}
	}
	return out
}

func describe(description, note string) string {
	if description == "" {
		return note
	}
	return description + " " + note
}

func writeOnlyNote(description, attribute string) string {
	return describe(description, "Write-only: never kept in state or plan. Needs Terraform or OpenTofu 1.11 or later. Raise "+
		versionAttribute(attribute)+" to send a changed value.")
}

func scalar(f schema.Field, element, req bool) rschema.Attribute {
	opt, computed := !req, !req
	keep := computed && !element
	switch f.Kind {
	case schema.String:
		var m []planmodifier.String
		if keep {
			m = append(m, stringplanmodifier.UseStateForUnknown())
		}
		if f.CreateOnly {
			m = append(m, stringplanmodifier.RequiresReplaceIfConfigured())
		}
		return rschema.StringAttribute{Required: req, Optional: opt, Computed: computed, Description: f.Description, PlanModifiers: m}
	case schema.JSON:
		var m []planmodifier.String
		if keep {
			m = append(m, stringplanmodifier.UseStateForUnknown())
		}
		return rschema.StringAttribute{Required: req, Optional: opt, Computed: computed, PlanModifiers: m,
			Description: describe(f.Description, "JSON text, such as jsonencode({...})."),
			Validators:  []validator.String{jsonText{}}}
	case schema.Integer:
		var m []planmodifier.Int64
		if keep {
			m = append(m, int64planmodifier.UseStateForUnknown())
		}
		if f.CreateOnly {
			m = append(m, int64planmodifier.RequiresReplaceIfConfigured())
		}
		return rschema.Int64Attribute{Required: req, Optional: opt, Computed: computed, Description: f.Description, PlanModifiers: m}
	case schema.Number:
		var m []planmodifier.Float64
		if keep {
			m = append(m, float64planmodifier.UseStateForUnknown())
		}
		if f.CreateOnly {
			m = append(m, float64planmodifier.RequiresReplaceIfConfigured())
		}
		return rschema.Float64Attribute{Required: req, Optional: opt, Computed: computed, Description: f.Description, PlanModifiers: m}
	case schema.Bool:
		var m []planmodifier.Bool
		if keep {
			m = append(m, boolplanmodifier.UseStateForUnknown())
		}
		if f.CreateOnly {
			m = append(m, boolplanmodifier.RequiresReplaceIfConfigured())
		}
		return rschema.BoolAttribute{Required: req, Optional: opt, Computed: computed, Description: f.Description, PlanModifiers: m}
	case schema.List:
		var m []planmodifier.List
		if keep {
			m = append(m, listplanmodifier.UseStateForUnknown())
		}
		if f.CreateOnly {
			m = append(m, listplanmodifier.RequiresReplaceIfConfigured())
		}
		return rschema.ListAttribute{ElementType: elementType(f.Elem), Required: req, Optional: opt, Computed: computed,
			Description: f.Description, PlanModifiers: m}
	}
	panic("schema.Load refuses kind " + string(f.Kind))
}

func elementType(kind schema.Kind) attr.Type {
	switch kind {
	case schema.Integer:
		return types.Int64Type
	case schema.Number:
		return types.Float64Type
	case schema.Bool:
		return types.BoolType
	}
	return types.StringType
}

// requiredIn holds each entry the configuration states to the fields the schema requires of it, where the attributes
// cannot be Required themselves (see attributes).
func requiredIn(fields []schema.Field) []validator.Object {
	var names []string
	for _, f := range fields {
		if f.Required {
			names = append(names, attribute(f))
		}
	}
	if len(names) == 0 {
		return nil
	}
	return []validator.Object{requiredFields(names)}
}

type requiredFields []string

func (r requiredFields) Description(context.Context) string {
	return "each entry states " + strings.Join(r, ", ")
}
func (r requiredFields) MarkdownDescription(ctx context.Context) string { return r.Description(ctx) }

func (r requiredFields) ValidateObject(_ context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	stated := req.ConfigValue.Attributes()
	for _, name := range r {
		if v, ok := stated[name]; !ok || v.IsNull() {
			resp.Diagnostics.AddAttributeError(req.Path.AtName(name), "Missing required argument",
				fmt.Sprintf("The argument %q is required in each entry.", name))
		}
	}
}

type jsonText struct{}

func (jsonText) Description(context.Context) string         { return "must be JSON text" }
func (jsonText) MarkdownDescription(context.Context) string { return "must be JSON text" }

func (jsonText) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || json.Valid([]byte(req.ConfigValue.ValueString())) {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Not JSON text", "Give it as JSON text, such as jsonencode({...}).")
}

// oneName refuses at validate what the API would refuse at apply: a singleton under any name but its own.
type oneName struct{ display, name string }

func (o oneName) Description(context.Context) string         { return "must be " + o.name }
func (o oneName) MarkdownDescription(context.Context) string { return "must be `" + o.name + "`" }

func (o oneName) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || req.ConfigValue.ValueString() == o.name {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Not this "+o.display+"'s name",
		fmt.Sprintf("A project holds one %s, and it is named %s: leave name out, or set it to %s.", o.display, o.name, o.name))
}

// keepEmptyChildren keeps an empty list in state when configuration leaves a schema.Children attribute out, so an
// import whose API answers with [] plans zero diff whether HCL omits the attribute or writes []. A non-empty list
// left out of configuration still plans null so Terraform stops managing those children without removing them.
type keepEmptyChildren struct{}

func (keepEmptyChildren) Description(context.Context) string {
	return "Keep an empty list in state when configuration leaves it out, and clear a non-empty list."
}
func (k keepEmptyChildren) MarkdownDescription(ctx context.Context) string { return k.Description(ctx) }

func (keepEmptyChildren) PlanModifyList(ctx context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if !req.ConfigValue.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	if !req.StateValue.IsNull() && !req.StateValue.IsUnknown() && len(req.StateValue.Elements()) == 0 {
		resp.PlanValue = req.StateValue
		return
	}
	resp.PlanValue = types.ListNull(req.PlanValue.ElementType(ctx))
}
