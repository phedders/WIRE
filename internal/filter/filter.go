// Package filter implements user-defined whitelist/blacklist field filters for
// graph nodes. A filter matches when the node has the named field and its
// trimmed value equals the filter value (case-insensitive).
package filter

import (
	"strings"

	"wire/internal/model"
)

// Filter is one field/value condition.
type Filter struct {
	Field     string `json:"field"`
	Display   string `json:"display"`
	Value     string `json:"value"`
	Whitelist bool   `json:"whitelist"`
}

// Key returns the canonical field key for an attribute.
func AttrField(key string) string { return "attr:" + key }

// FromAttr builds a filter for an attribute row.
func FromAttr(key, value string, whitelist bool) Filter {
	return Filter{
		Field:     AttrField(key),
		Display:   model.AttrDisplayName(key),
		Value:     strings.TrimSpace(value),
		Whitelist: whitelist,
	}
}

// FromField builds a filter for a node pseudo-field (kind/group/status/label/id…).
func FromField(field, display, value string, whitelist bool) Filter {
	return Filter{
		Field:     field,
		Display:   display,
		Value:     strings.TrimSpace(value),
		Whitelist: whitelist,
	}
}

// Value extracts the node value for a filter field.
func Value(n *model.Node, field string) (string, bool) {
	if n == nil {
		return "", false
	}
	if strings.HasPrefix(field, "attr:") {
		key := strings.TrimPrefix(field, "attr:")
		if n.Attrs == nil {
			return "", false
		}
		v := strings.TrimSpace(n.Attrs[key])
		if v == "" {
			return "", false
		}
		return v, true
	}
	switch field {
	case "kind":
		return n.Kind, n.Kind != ""
	case "group":
		return n.Group, n.Group != ""
	case "status":
		return n.Status, n.Status != ""
	case "label":
		return n.Label, n.Label != ""
	case "id":
		return n.ID, n.ID != ""
	case "title":
		return n.Title, n.Title != ""
	case "subtitle":
		return n.Subtitle, n.Subtitle != ""
	}
	if n.Attrs != nil {
		if v := strings.TrimSpace(n.Attrs[field]); v != "" {
			return v, true
		}
	}
	return "", false
}

// Match reports whether n satisfies one filter.
func (f Filter) Match(n *model.Node) bool {
	value, ok := Value(n, f.Field)
	if !ok {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(value), strings.TrimSpace(f.Value))
}

// Allowed reports whether n satisfies all active filters. Whitelist filters
// require a matching field; blacklist filters reject matching nodes.
func Allowed(filters []Filter, n *model.Node) bool {
	if len(filters) == 0 {
		return true
	}
	if n == nil {
		return false
	}
	for _, f := range filters {
		match := f.Match(n)
		if f.Whitelist && !match {
			return false
		}
		if !f.Whitelist && match {
			return false
		}
	}
	return true
}

// AllowedSet returns the set of allowed node IDs, or nil when filters is empty.
func AllowedSet(g *model.Graph, filters []Filter) map[string]bool {
	if len(filters) == 0 || g == nil {
		return nil
	}
	out := make(map[string]bool, len(g.Nodes))
	for _, n := range g.Nodes {
		if Allowed(filters, n) {
			out[n.ID] = true
		}
	}
	return out
}

// Add appends f unless an identical field/value/mode condition exists.
func Add(filters []Filter, f Filter) []Filter {
	if strings.TrimSpace(f.Field) == "" || strings.TrimSpace(f.Value) == "" {
		return filters
	}
	for _, old := range filters {
		if old.Field == f.Field && old.Whitelist == f.Whitelist && strings.EqualFold(strings.TrimSpace(old.Value), strings.TrimSpace(f.Value)) {
			return filters
		}
	}
	return append(append([]Filter(nil), filters...), f)
}

// Remove deletes the filter at index.
func Remove(filters []Filter, idx int) []Filter {
	if idx < 0 || idx >= len(filters) {
		return filters
	}
	out := make([]Filter, 0, len(filters)-1)
	out = append(out, filters[:idx]...)
	out = append(out, filters[idx+1:]...)
	return out
}

// ToggleMode flips whitelist/blacklist for one filter.
func ToggleMode(filters []Filter, idx int) []Filter {
	if idx < 0 || idx >= len(filters) {
		return filters
	}
	out := append([]Filter(nil), filters...)
	out[idx].Whitelist = !out[idx].Whitelist
	return out
}

// Signature returns a stable key for caching filtered layouts.
func Signature(filters []Filter) string {
	if len(filters) == 0 {
		return ""
	}
	var b strings.Builder
	for _, f := range filters {
		b.WriteString(f.Field)
		b.WriteByte('=')
		b.WriteString(strings.ToLower(strings.TrimSpace(f.Value)))
		if f.Whitelist {
			b.WriteString(":w;")
		} else {
			b.WriteString(":b;")
		}
	}
	return b.String()
}

// Describe renders the filter for editors/status lines.
func (f Filter) Describe() string {
	display := f.Display
	if display == "" {
		display = f.Field
	}
	mode := "blacklist"
	if f.Whitelist {
		mode = "whitelist"
	}
	return mode + " " + display + " = " + f.Value
}
