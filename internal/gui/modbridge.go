package gui

import (
	"sort"
	"strings"

	"wire/internal/modbridge"
	"wire/internal/model"
)

func (u *UI) bridgeModules() bool {
	return u.g != nil && !u.groups[model.GroupModules] &&
		u.isolation == isolationOff && !u.linked && u.subsystem == ""
}

// displayEdges returns the normal graph edges plus synthetic hardware/logical
// bridges through hidden modules when the Modules group is disabled.
func (u *UI) displayEdges() []*model.Edge {
	if !u.bridgeModules() || u.lay == nil {
		return u.g.Edges
	}
	bridges := modbridge.Active(u.g, func(id string) bool {
		_, ok := u.lay.Pos[id]
		return ok
	})
	if len(bridges) == 0 {
		return u.g.Edges
	}
	out := make([]*model.Edge, 0, len(u.g.Edges)+len(bridges))
	out = append(out, u.g.Edges...)
	out = append(out, bridges...)
	return out
}

func (u *UI) displayFlowNeighbors(n *model.Node, up bool) []model.Neighbor {
	if n == nil {
		return nil
	}
	if !u.bridgeModules() {
		if up {
			return u.g.Upstream(n.ID, u.flow)
		}
		return u.g.Downstream(n.ID, u.flow)
	}
	var out []model.Neighbor
	seen := map[string]bool{}
	for _, e := range u.displayEdges() {
		if !model.FlowMatch(e, u.flow) {
			continue
		}
		otherID := ""
		if up && e.To == n.ID {
			otherID = e.From
		} else if !up && e.From == n.ID {
			otherID = e.To
		}
		if otherID == "" || seen[otherID] {
			continue
		}
		if u.lay != nil {
			if _, ok := u.lay.Pos[otherID]; !ok {
				continue
			}
		}
		other := u.g.Node(otherID)
		if other == nil {
			continue
		}
		seen[otherID] = true
		out = append(out, model.Neighbor{Node: other, Edge: e})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Node, out[j].Node
		if a.Group != b.Group {
			return model.GroupIndex(a.Group) < model.GroupIndex(b.Group)
		}
		la, lb := strings.ToLower(a.Label), strings.ToLower(b.Label)
		if la != lb {
			return la < lb
		}
		return a.ID < b.ID
	})
	return out
}
