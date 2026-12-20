// Package schema reads the desired-state API's published OpenAPI document into the types the provider's resources are
// generated from, writes them as Go, and names what a provider generated from an older document lacks.
package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/format"
	"regexp"
	"sort"
	"strings"
)

// Kind is how a field is carried, and so which Terraform attributes it becomes.
type Kind string

const (
	String  Kind = "string"
	Integer Kind = "integer"
	Number  Kind = "number"
	Bool    Kind = "bool"
	// List is an array of scalars, written whole.
	List Kind = "list"
	// Object is a block of settings.
	Object Kind = "object"
	// Objects is an array of objects, written whole.
	Objects Kind = "objects"
	// Variables is a list of environment variables keyed by name (x-hostport-list: variables): a map of the plain values
	// and a write-only map of the secrets.
	Variables Kind = "variables"
	// Children is a list of a resource's children keyed by name (x-hostport-list: children). A write compares each
	// child it names and keeps one it does not.
	Children Kind = "children"
	// Secret is a value given at apply and never read back (x-hostport-secret): a write-only attribute.
	Secret Kind = "secret"
	// JSON is any JSON value (a field without a type, such as a schedule's payload), held in Terraform as JSON text.
	JSON Kind = "json"
)

// Field is one key of a type's canonical shape.
type Field struct {
	Key         string
	Kind        Kind
	Elem        Kind
	Fields      []Field
	CreateOnly  bool
	Required    bool
	Description string
}

// Type is one service type the desired-state API carries.
type Type struct {
	// Key is the type's key in a blueprint and in the API's routes: apps.
	Key string
	// ResourceType is the type as the platform names it: app, iam.pool.
	ResourceType string
	Display      string
	// Singleton is the one name a project's resource of the type carries, where a project holds one (scratch).
	Singleton string
	Fields    []Field
}

// Name is the Terraform resource type: hostport_app, hostport_iam_pool.
func (t Type) Name() string { return "hostport_" + Snake(t.ResourceType) }

// HasWriteOnly says whether a field holds a write-only attribute, which Terraform does not let a computed attribute
// hold.
func (f Field) HasWriteOnly() bool {
	if f.Kind == Secret || f.Kind == Variables {
		return true
	}
	for _, child := range f.Fields {
		if child.HasWriteOnly() {
			return true
		}
	}
	return false
}

var underscores = regexp.MustCompile("_+")

// Snake converts a canonical key to a Terraform snake_case attribute name:
// cpuCores is cpu_cores, iam.pool is iam_pool.
func Snake(text string) string {
	var b strings.Builder
	runes := []rune(text)
	for i, c := range runes {
		if !isLetterOrDigit(c) {
			b.WriteByte('_')
			continue
		}
		if isUpper(c) && i > 0 && (isLower(runes[i-1]) || isDigit(runes[i-1]) ||
			(isUpper(runes[i-1]) && i+1 < len(runes) && isLower(runes[i+1]))) {
			b.WriteByte('_')
		}
		b.WriteString(strings.ToLower(string(c)))
	}
	return strings.Trim(underscores.ReplaceAllString(b.String(), "_"), "_")
}

func isUpper(c rune) bool         { return c >= 'A' && c <= 'Z' }
func isLower(c rune) bool         { return c >= 'a' && c <= 'z' }
func isDigit(c rune) bool         { return c >= '0' && c <= '9' }
func isLetterOrDigit(c rune) bool { return isUpper(c) || isLower(c) || isDigit(c) }

type node = map[string]any

// Load reads every type the document's desired-state routes carry, sorted by key. A shape this package does not know
// how to carry is an error, so a schema that grows one reds the provider's CI instead of being left out.
func Load(document []byte) ([]Type, error) {
	var doc node
	if err := json.Unmarshal(document, &doc); err != nil {
		return nil, fmt.Errorf("the document is not JSON: %w", err)
	}
	schemas, _ := dig(doc, "components", "schemas").(node)
	paths, _ := doc["paths"].(node)
	if schemas == nil || paths == nil {
		return nil, fmt.Errorf("the document has no paths or no components.schemas")
	}

	var types []Type
	for path, raw := range paths {
		item, _ := raw.(node)
		key, _ := item["x-hostport-key"].(string)
		post, _ := item["post"].(node)
		// The collection's path is the one whose POST creates; the item and import paths carry the same key.
		if key == "" || post == nil || strings.HasSuffix(path, "/import") {
			continue
		}
		resourceType, _ := item["x-hostport-resourceType"].(string)
		write, err := ref(schemas, dig(post, "requestBody", "content", "application/json", "schema"))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		settings, err := ref(schemas, dig(write, "properties", "settings"))
		if err != nil {
			return nil, fmt.Errorf("%s: settings: %w", key, err)
		}
		fields, err := fieldsOf(settings, key, false)
		if err != nil {
			return nil, err
		}
		for _, f := range fields {
			if reserved[Snake(f.Key)] {
				return nil, fmt.Errorf("%s.%s: its attribute would be the provider's own %s", key, f.Key, Snake(f.Key))
			}
		}
		single, _ := dig(write, "properties", "name", "const").(string)
		display := key
		if tags, ok := post["tags"].([]any); ok && len(tags) > 0 {
			display, _ = tags[0].(string)
		}
		types = append(types, Type{Key: key, ResourceType: resourceType, Display: display, Singleton: single, Fields: fields})
	}
	if len(types) == 0 {
		return nil, fmt.Errorf("the document names no desired-state type (no path carries x-hostport-key)")
	}
	sort.Slice(types, func(i, j int) bool { return types[i].Key < types[j].Key })
	return types, nil
}

func fieldsOf(object node, at string, honourRequired bool) ([]Field, error) {
	properties, _ := object["properties"].(node)
	if properties == nil {
		return nil, fmt.Errorf("%s: an object without properties is a shape the provider does not carry", at)
	}
	required := map[string]bool{}
	if honourRequired {
		if list, ok := object["required"].([]any); ok {
			for _, name := range list {
				if s, ok := name.(string); ok {
					required[s] = true
				}
			}
		}
	}
	keys := make([]string, 0, len(properties))
	for key := range properties {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	fields := make([]Field, 0, len(keys))
	for _, key := range keys {
		value, _ := properties[key].(node)
		field, err := fieldOf(key, value, at+"."+key)
		if err != nil {
			return nil, err
		}
		field.Required = required[key]
		fields = append(fields, field)
	}
	return fields, nil
}

func fieldOf(key string, value node, at string) (Field, error) {
	field := Field{Key: key}
	field.Description, _ = value["description"].(string)
	field.CreateOnly, _ = value["x-hostport-createOnly"].(bool)
	if secret, _ := value["x-hostport-secret"].(bool); secret {
		field.Kind = Secret
		return field, nil
	}
	kind, ok := value["type"].(string)
	if _, typed := value["type"]; !typed && !composed(value) {
		field.Kind = JSON
		return field, nil
	}
	if !ok {
		return field, fmt.Errorf("%s: a field without one type is a shape the provider does not carry", at)
	}
	if scalar, ok := scalars[kind]; ok {
		field.Kind = scalar
		return field, nil
	}
	switch kind {
	case "object":
		if _, ok := value["additionalProperties"].(node); ok {
			return field, fmt.Errorf("%s: a map of objects is a shape the provider does not carry", at)
		}
		fields, err := fieldsOf(value, at, false)
		field.Kind, field.Fields = Object, fields
		return field, err
	case "array":
		items, _ := value["items"].(node)
		switch list, _ := value["x-hostport-list"].(string); list {
		case "variables":
			field.Kind = Variables
			return field, nil
		case "children":
			fields, err := fieldsOf(items, at+"[]", true)
			field.Kind, field.Fields = Children, fields
			return field, err
		case "":
		default:
			return field, fmt.Errorf("%s: x-hostport-list %q is a list the provider does not carry", at, list)
		}
		itemKind, _ := items["type"].(string)
		if scalar, ok := scalars[itemKind]; ok {
			field.Kind, field.Elem = List, scalar
			return field, nil
		}
		if itemKind == "object" {
			fields, err := fieldsOf(items, at+"[]", true)
			field.Kind, field.Fields = Objects, fields
			if err == nil && field.HasWriteOnly() {
				// A secret is addressed by its key path, and an entry of a list written whole has no name to give one.
				err = fmt.Errorf("%s: a secret in a list written whole is a shape the provider does not carry", at)
			}
			return field, err
		}
		return field, fmt.Errorf("%s: an array of %q is a shape the provider does not carry", at, itemKind)
	}
	return field, fmt.Errorf("%s: type %q is a shape the provider does not carry", at, kind)
}

// reserved are the attributes every resource has beside its settings.
var reserved = map[string]bool{"id": true, "project_id": true, "name": true, "owner": true, "state": true}

// composed says whether a schema without a type still constrains its value, which the provider would not check.
func composed(value node) bool {
	for _, key := range []string{"oneOf", "anyOf", "allOf", "$ref", "enum", "const", "properties", "items"} {
		if _, ok := value[key]; ok {
			return true
		}
	}
	return false
}

var scalars = map[string]Kind{"string": String, "integer": Integer, "number": Number, "boolean": Bool}

func dig(n any, keys ...string) any {
	for _, key := range keys {
		m, ok := n.(node)
		if !ok {
			return nil
		}
		n = m[key]
	}
	return n
}

func ref(schemas node, n any) (node, error) {
	target, _ := dig(n, "$ref").(string)
	name := strings.TrimPrefix(target, "#/components/schemas/")
	if target == "" || name == target {
		return nil, fmt.Errorf("expected a $ref to #/components/schemas, found %v", n)
	}
	resolved, ok := schemas[name].(node)
	if !ok {
		return nil, fmt.Errorf("%s is not in components.schemas", target)
	}
	return resolved, nil
}

// Missing names every type and field the published document holds that the generated types lack, or hold otherwise
// than it does, and each the generated types hold that the document no longer does. Empty when they agree.
func Missing(published, generated []Type) []string {
	have := map[string]Type{}
	for _, t := range generated {
		have[t.Key] = t
	}
	var missing []string
	seen := map[string]bool{}
	for _, t := range published {
		seen[t.Key] = true
		g, ok := have[t.Key]
		if !ok {
			missing = append(missing, fmt.Sprintf("type %s (%s) is in the schema and not in the provider", t.Key, t.Name()))
			continue
		}
		if g.ResourceType != t.ResourceType {
			missing = append(missing, fmt.Sprintf("type %s is %s in the schema and %s in the provider", t.Key, t.ResourceType, g.ResourceType))
		}
		if g.Singleton != t.Singleton {
			missing = append(missing, fmt.Sprintf("type %s's one name is %q in the schema and %q in the provider", t.Key, t.Singleton, g.Singleton))
		}
		missing = append(missing, compare(t.Key, t.Fields, g.Fields)...)
	}
	for _, g := range generated {
		if !seen[g.Key] {
			missing = append(missing, fmt.Sprintf("type %s (%s) is in the provider and no longer in the schema", g.Key, g.Name()))
		}
	}
	return missing
}

func compare(at string, published, generated []Field) []string {
	have := map[string]Field{}
	for _, f := range generated {
		have[f.Key] = f
	}
	var missing []string
	seen := map[string]bool{}
	for _, f := range published {
		seen[f.Key] = true
		path := at + "." + f.Key
		g, ok := have[f.Key]
		switch {
		case !ok:
			missing = append(missing, fmt.Sprintf("field %s is in the schema and not in the provider", path))
			continue
		case g.Kind != f.Kind || g.Elem != f.Elem:
			missing = append(missing, fmt.Sprintf("field %s is %s in the schema and %s in the provider", path, describe(f), describe(g)))
			continue
		case g.CreateOnly != f.CreateOnly:
			missing = append(missing, fmt.Sprintf("field %s is create-only=%t in the schema and %t in the provider", path, f.CreateOnly, g.CreateOnly))
		case g.Required != f.Required:
			missing = append(missing, fmt.Sprintf("field %s is required=%t in the schema and %t in the provider", path, f.Required, g.Required))
		}
		missing = append(missing, compare(path, f.Fields, g.Fields)...)
	}
	for _, g := range generated {
		if !seen[g.Key] {
			missing = append(missing, fmt.Sprintf("field %s.%s is in the provider and no longer in the schema", at, g.Key))
		}
	}
	return missing
}

func describe(f Field) string {
	if f.Elem != "" {
		return fmt.Sprintf("%s of %s", f.Kind, f.Elem)
	}
	return string(f.Kind)
}

// Render writes the types as the Go source of a package-level variable, gofmt-formatted.
func Render(pkg, variable, source string, types []Type) ([]byte, error) {
	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by internal/cmd/generate from %s. DO NOT EDIT.\n\n", source)
	fmt.Fprintf(&b, "package %s\n\nimport \"github.com/hostport/terraform-provider-hostport/internal/schema\"\n\n", pkg)
	fmt.Fprintf(&b, "var %s = []schema.Type{\n", variable)
	for _, t := range types {
		fmt.Fprintf(&b, "{Key: %q, ResourceType: %q, Display: %q, ", t.Key, t.ResourceType, t.Display)
		if t.Singleton != "" {
			fmt.Fprintf(&b, "Singleton: %q, ", t.Singleton)
		}
		b.WriteString("Fields: ")
		renderFields(&b, t.Fields)
		b.WriteString("},\n")
	}
	b.WriteString("}\n")
	return format.Source(b.Bytes())
}

func renderFields(b *bytes.Buffer, fields []Field) {
	b.WriteString("[]schema.Field{\n")
	for _, f := range fields {
		fmt.Fprintf(b, "{Key: %q, Kind: schema.%s", f.Key, kindName[f.Kind])
		if f.Elem != "" {
			fmt.Fprintf(b, ", Elem: schema.%s", kindName[f.Elem])
		}
		if f.CreateOnly {
			b.WriteString(", CreateOnly: true")
		}
		if f.Required {
			b.WriteString(", Required: true")
		}
		if f.Description != "" {
			fmt.Fprintf(b, ", Description: %q", f.Description)
		}
		if len(f.Fields) > 0 {
			b.WriteString(", Fields: ")
			renderFields(b, f.Fields)
		}
		b.WriteString("},\n")
	}
	b.WriteString("}")
}

var kindName = map[Kind]string{
	String: "String", Integer: "Integer", Number: "Number", Bool: "Bool", List: "List", Object: "Object",
	Objects: "Objects", Variables: "Variables", Children: "Children", Secret: "Secret", JSON: "JSON",
}
