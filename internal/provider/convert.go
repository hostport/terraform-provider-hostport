package provider

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"reflect"
	"sort"

	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/hostport/terraform-provider-hostport/internal/schema"
)

// unknown stands for a value Terraform knows only after apply.
type unknownValue struct{}

var unknown = unknownValue{}

// goValue reads a Terraform value as plain Go: nil, unknown, string, json.Number, bool, []any or map[string]any.
func goValue(v tftypes.Value) (any, error) {
	if !v.IsKnown() {
		return unknown, nil
	}
	if v.IsNull() {
		return nil, nil
	}
	t := v.Type()
	switch {
	case t.Is(tftypes.String):
		var s string
		return s, v.As(&s)
	case t.Is(tftypes.Bool):
		var b bool
		return b, v.As(&b)
	case t.Is(tftypes.Number):
		n := new(big.Float)
		if err := v.As(&n); err != nil {
			return nil, err
		}
		if n.IsInt() {
			return json.Number(n.Text('f', 0)), nil
		}
		return json.Number(n.Text('g', -1)), nil
	case t.Is(tftypes.List{}), t.Is(tftypes.Set{}), t.Is(tftypes.Tuple{}):
		var items []tftypes.Value
		if err := v.As(&items); err != nil {
			return nil, err
		}
		out := make([]any, 0, len(items))
		for _, item := range items {
			g, err := goValue(item)
			if err != nil {
				return nil, err
			}
			out = append(out, g)
		}
		return out, nil
	case t.Is(tftypes.Map{}), t.Is(tftypes.Object{}):
		var entries map[string]tftypes.Value
		if err := v.As(&entries); err != nil {
			return nil, err
		}
		out := make(map[string]any, len(entries))
		for key, entry := range entries {
			g, err := goValue(entry)
			if err != nil {
				return nil, err
			}
			out[key] = g
		}
		return out, nil
	}
	return nil, fmt.Errorf("a value of type %s is not one the provider reads", t)
}

// tfValue writes plain Go as a Terraform value of type t; an attribute a map does not hold is null.
func tfValue(t tftypes.Type, v any) (tftypes.Value, error) {
	if v == nil {
		return tftypes.NewValue(t, nil), nil
	}
	if v == unknown {
		return tftypes.NewValue(t, tftypes.UnknownValue), nil
	}
	switch {
	case t.Is(tftypes.String):
		s, ok := v.(string)
		if !ok {
			return tftypes.Value{}, fmt.Errorf("expected a string, found %v", v)
		}
		return tftypes.NewValue(t, s), nil
	case t.Is(tftypes.Bool):
		b, ok := v.(bool)
		if !ok {
			return tftypes.Value{}, fmt.Errorf("expected true or false, found %v", v)
		}
		return tftypes.NewValue(t, b), nil
	case t.Is(tftypes.Number):
		n, ok := new(big.Float).SetString(fmt.Sprint(v))
		if !ok {
			return tftypes.Value{}, fmt.Errorf("expected a number, found %v", v)
		}
		return tftypes.NewValue(t, n), nil
	case t.Is(tftypes.List{}):
		items, ok := v.([]any)
		if !ok {
			return tftypes.Value{}, fmt.Errorf("expected a list, found %v", v)
		}
		element := t.(tftypes.List).ElementType
		out := make([]tftypes.Value, 0, len(items))
		for _, item := range items {
			value, err := tfValue(element, item)
			if err != nil {
				return tftypes.Value{}, err
			}
			out = append(out, value)
		}
		return tftypes.NewValue(t, out), nil
	case t.Is(tftypes.Map{}):
		entries, ok := v.(map[string]any)
		if !ok {
			return tftypes.Value{}, fmt.Errorf("expected a map, found %v", v)
		}
		element := t.(tftypes.Map).ElementType
		out := make(map[string]tftypes.Value, len(entries))
		for key, entry := range entries {
			value, err := tfValue(element, entry)
			if err != nil {
				return tftypes.Value{}, err
			}
			out[key] = value
		}
		return tftypes.NewValue(t, out), nil
	case t.Is(tftypes.Object{}):
		entries, ok := v.(map[string]any)
		if !ok {
			return tftypes.Value{}, fmt.Errorf("expected an object, found %v", v)
		}
		out := map[string]tftypes.Value{}
		for name, attribute := range t.(tftypes.Object).AttributeTypes {
			value, err := tfValue(attribute, entries[name])
			if err != nil {
				return tftypes.Value{}, fmt.Errorf("%s: %w", name, err)
			}
			out[name] = value
		}
		return tftypes.NewValue(t, out), nil
	}
	return tftypes.Value{}, fmt.Errorf("type %s is not one the provider writes", t)
}

// Terraform attribute naming helpers for canonical schema keys.
func attribute(f schema.Field) string       { return schema.Snake(f.Key) }
func secretAttribute(f schema.Field) string { return attribute(f) + "_wo" }
func secretsAttribute(f schema.Field) string {
	return "secret_" + attribute(f) + "_wo"
}
func versionAttribute(writeOnly string) string { return writeOnly + "_version" }

func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

func known(v any) any {
	if v == unknown {
		return nil
	}
	return v
}

func nameOf(v any) string {
	name, _ := object(v)["name"].(string)
	return name
}

// terraformShape is the canonical settings as Terraform holds them: keys in snake_case, a keyed list of variables as a
// map of its plain values, a JSON value as its text as the API wrote it. A secret becomes nothing: no read returns its
// value.
func terraformShape(fields []schema.Field, canonical json.RawMessage) map[string]any {
	out := map[string]any{}
	var keys map[string]json.RawMessage
	if json.Unmarshal(canonical, &keys) != nil {
		return out
	}
	for _, f := range fields {
		raw, ok := keys[f.Key]
		if !ok || string(raw) == "null" {
			continue
		}
		var value any
		if decode(raw, &value) != nil {
			continue
		}
		switch f.Kind {
		case schema.Secret:
		case schema.JSON:
			var text bytes.Buffer
			if json.Compact(&text, raw) == nil {
				out[attribute(f)] = text.String()
			}
		case schema.Object:
			if object(value) != nil {
				out[attribute(f)] = terraformShape(f.Fields, raw)
			}
		case schema.Objects, schema.Children:
			var items []json.RawMessage
			_ = json.Unmarshal(raw, &items)
			shaped := []any{}
			for _, item := range items {
				shaped = append(shaped, terraformShape(f.Fields, item))
			}
			out[attribute(f)] = shaped
		case schema.Variables:
			plain := map[string]any{}
			for _, entry := range list(value) {
				e := object(entry)
				if secret, _ := e["secret"].(bool); secret || nameOf(e) == "" {
					continue
				}
				if text, ok := e["value"].(string); ok {
					plain[nameOf(e)] = text
				}
			}
			if len(plain) > 0 {
				out[attribute(f)] = plain
			}
		default:
			out[attribute(f)] = value
		}
	}
	return out
}

// canonicalShape is what a configuration states, as the API's settings: a key it leaves out is not changed. A
// secret it gives a value for is stated as {secret: true}; the value goes beside the settings, never in them.
func canonicalShape(fields []schema.Field, config map[string]any) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		value := known(config[attribute(f)])
		switch f.Kind {
		case schema.Secret:
			if known(config[secretAttribute(f)]) != nil {
				out[f.Key] = map[string]any{"secret": true}
			}
		case schema.JSON:
			// Checked as JSON text by the attribute's validator before any apply.
			if text, ok := value.(string); ok && json.Valid([]byte(text)) {
				out[f.Key] = json.RawMessage(text)
			}
		case schema.Object:
			if m := object(value); m != nil {
				out[f.Key] = canonicalShape(f.Fields, m)
			}
		case schema.Objects, schema.Children:
			if items := list(value); items != nil {
				shaped := make([]any, 0, len(items))
				for _, item := range items {
					shaped = append(shaped, canonicalShape(f.Fields, object(item)))
				}
				out[f.Key] = shaped
			}
		case schema.Variables:
			plain, secrets := object(value), object(known(config[secretsAttribute(f)]))
			if plain == nil && secrets == nil {
				continue
			}
			entries := []any{}
			for _, name := range sortedKeys(plain) {
				if text, ok := known(plain[name]).(string); ok {
					entries = append(entries, map[string]any{"name": name, "value": text})
				}
			}
			for _, name := range sortedKeys(secrets) {
				entries = append(entries, map[string]any{"name": name, "secret": true})
			}
			out[f.Key] = entries
		default:
			if value != nil {
				out[f.Key] = value
			}
		}
	}
	return out
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// held is the key path of each secret the live resource holds a value for.
func held(fields []schema.Field, canonical map[string]any, prefix string, into map[string]bool) {
	for _, f := range fields {
		value := canonical[f.Key]
		switch f.Kind {
		case schema.Secret:
			if secret, _ := object(value)["secret"].(bool); secret {
				into[prefix+f.Key] = true
			}
		case schema.Object:
			held(f.Fields, object(value), prefix+f.Key+".", into)
		case schema.Children:
			for _, item := range list(value) {
				if name := nameOf(item); name != "" {
					held(f.Fields, object(item), prefix+f.Key+"."+name+".", into)
				}
			}
		case schema.Variables:
			for _, entry := range list(value) {
				if secret, _ := object(entry)["secret"].(bool); secret && nameOf(entry) != "" {
					into[prefix+f.Key+"."+nameOf(entry)] = true
				}
			}
		}
	}
}

// secretWrite says which values of the configuration's secrets an apply sends. The value Terraform never keeps cannot
// be compared, so one is sent when there is no telling the resource holds it already: at create, when its version
// attribute changed, when the resource holds none, or when a setting beside it changed, which the API writes together
// with the value.
type secretWrite struct {
	create bool
	held   map[string]bool
}

func (w secretWrite) collect(fields []schema.Field, config, prior, plan map[string]any, prefix string, blockChanged bool) []SecretValue {
	var out []SecretValue
	for _, f := range fields {
		switch f.Kind {
		case schema.Secret:
			value, ok := known(config[secretAttribute(f)]).(string)
			if !ok {
				continue
			}
			address := prefix + f.Key
			version := versionAttribute(secretAttribute(f))
			if w.create || !w.held[address] || blockChanged || !reflect.DeepEqual(prior[version], plan[version]) {
				out = append(out, SecretValue{Address: address, Value: value})
			}
		case schema.Variables:
			values := object(known(config[secretsAttribute(f)]))
			version := versionAttribute(secretsAttribute(f))
			changed := !reflect.DeepEqual(prior[version], plan[version])
			for _, name := range sortedKeys(values) {
				value, ok := known(values[name]).(string)
				address := prefix + f.Key + "." + name
				if ok && (w.create || changed || !w.held[address]) {
					out = append(out, SecretValue{Address: address, Value: value})
				}
			}
		case schema.Object:
			name := attribute(f)
			changed := !reflect.DeepEqual(prior[name], plan[name])
			out = append(out, w.collect(f.Fields, object(config[name]), object(prior[name]), object(plan[name]), prefix+f.Key+".",
				changed)...)
		case schema.Children:
			name := attribute(f)
			for _, item := range list(config[name]) {
				child := nameOf(item)
				if child == "" {
					continue
				}
				before, after := byName(prior[name], child), byName(plan[name], child)
				out = append(out, w.collect(f.Fields, object(item), before, after, prefix+f.Key+"."+child+".",
					!reflect.DeepEqual(before, after))...)
			}
		}
	}
	return out
}

func byName(items any, name string) map[string]any {
	for _, item := range list(items) {
		if nameOf(item) == name {
			return object(item)
		}
	}
	return nil
}

// fill is the state an apply leaves: what was planned, each value known only after apply taken from the resource as it
// now is. Terraform refuses a state that differs from a value it planned.
func fill(plan, live any) any {
	switch p := plan.(type) {
	case unknownValue:
		return live
	case map[string]any:
		l := object(live)
		out := make(map[string]any, len(p))
		for key, value := range p {
			out[key] = fill(value, l[key])
		}
		return out
	case []any:
		l := list(live)
		out := make([]any, len(p))
		for i, item := range p {
			var match any
			if name := nameOf(item); name != "" {
				match = byName(l, name)
			} else if i < len(l) {
				match = l[i]
			}
			out[i] = fill(item, match)
		}
		return out
	}
	return plan
}

// project is the state a read leaves. A setting Terraform computes is read as it is; one it does not compute (a keyed
// list, or a block holding a write-only attribute) is read only as far as Terraform already manages it, so a variable
// or child someone else added is not shown as one to remove. On import, everything is read.
func project(fields []schema.Field, live, ref map[string]any, all bool) map[string]any {
	out := map[string]any{}
	for _, f := range fields {
		name := attribute(f)
		switch f.Kind {
		case schema.Secret:
			version := versionAttribute(secretAttribute(f))
			out[version] = ref[version]
		case schema.Variables:
			version := versionAttribute(secretsAttribute(f))
			out[version] = ref[version]
			plain := object(live[name])
			if all {
				if len(plain) > 0 {
					out[name] = plain
				}
				continue
			}
			managed := object(ref[name])
			if managed == nil {
				continue
			}
			kept := map[string]any{}
			for key := range managed {
				if value, ok := plain[key]; ok {
					kept[key] = value
				}
			}
			out[name] = kept
		case schema.Children:
			// An import keeps a list the resource does not answer with out of the state, as the export leaves it out of
			// the file; one answered empty stays [], as the export writes it.
			if ref[name] == nil && (!all || live[name] == nil) {
				continue
			}
			items := []any{}
			if all {
				for _, item := range list(live[name]) {
					items = append(items, project(f.Fields, object(item), nil, true))
				}
			} else {
				for _, item := range list(ref[name]) {
					if found := byName(live[name], nameOf(item)); found != nil {
						items = append(items, project(f.Fields, found, object(item), false))
					}
				}
			}
			out[name] = items
		case schema.Object:
			if !f.HasWriteOnly() {
				out[name] = live[name]
			} else if ref[name] != nil || all {
				if l := object(live[name]); l != nil {
					out[name] = project(f.Fields, l, object(ref[name]), all)
				}
			}
		default:
			out[name] = live[name]
		}
	}
	return out
}

// sameText keeps the JSON text the state already holds wherever the resource's value means the same JSON, so a
// payload written with other spacing or key order than the API answers with is not read as a change.
func sameText(fields []schema.Field, read, ref map[string]any) {
	for _, f := range fields {
		name := attribute(f)
		switch f.Kind {
		case schema.JSON:
			before, after := ref[name], read[name]
			if b, ok := before.(string); ok {
				if a, ok := after.(string); ok && equalJSON(a, b) {
					read[name] = b
				}
			}
		case schema.Object:
			if r, ok := read[name].(map[string]any); ok {
				sameText(f.Fields, r, object(ref[name]))
			}
		case schema.Objects, schema.Children:
			before := list(ref[name])
			for i, item := range list(read[name]) {
				var match any
				if n := nameOf(item); n != "" {
					match = byName(before, n)
				} else if i < len(before) {
					match = before[i]
				}
				if r, ok := item.(map[string]any); ok {
					sameText(f.Fields, r, object(match))
				}
			}
		}
	}
}

func equalJSON(a, b string) bool {
	var x, y any
	return decode([]byte(a), &x) == nil && decode([]byte(b), &y) == nil && reflect.DeepEqual(x, y)
}
