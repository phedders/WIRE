// Package viewlimit applies a soft object budget to large views so the
// interactive front-ends stay readable and responsive. The selected object is
// always kept, priority objects (search matches and direct neighbours) come
// first, and remaining slots are shared fairly across groups with a
// round-robin pick instead of letting a huge group crowd out the rest.
package viewlimit

import (
	"sort"

	"wire/internal/model"
)

const (
	// DefaultLimit is the automatic object cap used when the user has not
	// chosen an explicit limit. Views at or below this size are never cut.
	DefaultLimit = 120
	// Step is how many extra objects each "show more" action adds.
	Step = 120
)

// Result describes the subset selected by Apply. Allowed always contains every
// shown node id. Limit is the effective positive cap, or 0 for unlimited.
type Result struct {
	Allowed map[string]bool
	Total   int
	Shown   int
	Hidden  int
	Limit   int
	Limited bool
}

// EffectiveLimit maps the UI limit setting to an object cap. A negative
// setting means unlimited, zero selects DefaultLimit, and positive values are
// explicit caps.
func EffectiveLimit(limit int) int {
	switch {
	case limit < 0:
		return 0
	case limit == 0:
		return DefaultLimit
	default:
		return limit
	}
}

// NextLimit returns the expanded setting after one show-more step. Once the
// expanded cap covers total (when total is known), unlimited (-1) is returned.
func NextLimit(current, total int) int {
	if current < 0 {
		return -1
	}
	eff := EffectiveLimit(current) + Step
	if total > 0 && eff >= total {
		return -1
	}
	return eff
}

// Apply selects at most the effective limit of nodes. selected is always kept
// when present. priority nodes are ordered first inside their group bucket (for
// example search matches or the selected object's direct neighbours). Remaining
// capacity is filled round-robin across groups in canonical order, preserving
// the input order within each group.
func Apply(nodes []*model.Node, limit int, selected string, priority map[string]bool) Result {
	eff := EffectiveLimit(limit)
	res := Result{Allowed: make(map[string]bool, len(nodes)), Total: len(nodes), Limit: eff}
	if len(nodes) == 0 {
		return res
	}
	if eff == 0 || len(nodes) <= eff {
		for _, n := range nodes {
			if n != nil {
				res.Allowed[n.ID] = true
			}
		}
		res.Shown = len(res.Allowed)
		return res
	}

	buckets := map[string][]*model.Node{}
	selectedPresent := false
	for _, n := range nodes {
		if n == nil {
			continue
		}
		if n.ID == selected {
			selectedPresent = true
			continue
		}
		buckets[n.Group] = append(buckets[n.Group], n)
	}
	// Stable priority partition inside each group.
	if len(priority) > 0 {
		for grp, list := range buckets {
			if len(list) < 2 {
				continue
			}
			hi := make([]*model.Node, 0, len(list))
			lo := make([]*model.Node, 0, len(list))
			for _, n := range list {
				if priority[n.ID] {
					hi = append(hi, n)
				} else {
					lo = append(lo, n)
				}
			}
			buckets[grp] = append(hi, lo...)
		}
	}

	if selectedPresent {
		res.Allowed[selected] = true
	}
	shown := len(res.Allowed)
	if shown >= eff {
		res.Shown = shown
		res.Hidden = res.Total - res.Shown
		res.Limited = res.Hidden > 0
		return res
	}

	// Canonical group order first, then any unknown groups deterministically.
	groupKeys := make([]string, 0, len(buckets))
	seen := map[string]bool{}
	for _, grp := range model.GroupOrder {
		if len(buckets[grp]) > 0 {
			groupKeys = append(groupKeys, grp)
			seen[grp] = true
		}
	}
	var extra []string
	for grp := range buckets {
		if !seen[grp] {
			extra = append(extra, grp)
		}
	}
	sort.Strings(extra)
	groupKeys = append(groupKeys, extra...)

	for round := 0; shown < eff; round++ {
		added := false
		for _, grp := range groupKeys {
			list := buckets[grp]
			if round >= len(list) {
				continue
			}
			n := list[round]
			if n == nil || res.Allowed[n.ID] {
				continue
			}
			res.Allowed[n.ID] = true
			shown++
			added = true
			if shown >= eff {
				break
			}
		}
		if !added {
			break
		}
	}
	res.Shown = shown
	res.Hidden = res.Total - shown
	res.Limited = res.Hidden > 0
	return res
}
