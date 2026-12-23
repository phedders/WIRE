// Package layout computes graph ranks and a layered left-to-right layout that
// is shared by the GUI (and available to other renderers).
package layout

import (
	"sort"

	"wire/internal/model"
)

const (
	NodeW  = 204.0
	NodeH  = 48.0
	GapX   = 78.0
	GapY   = 16.0
	Margin = 40.0
)

// Point is a logical canvas coordinate.
type Point struct {
	X float64
	Y float64
}

// Result is a computed layered layout.
type Result struct {
	Pos     map[string]Point
	W, H    float64
	Columns int
	MaxRank int
	Visible int
}

// AssignRanks computes a longest-path rank for every node of the full graph.
// Info edges (aliases) are included so alias nodes sit one column upstream of
// the object they name. Cycles are broken by ignoring DFS back edges.
func AssignRanks(g *model.Graph) {
	byID := make(map[string]*model.Node, len(g.Nodes))
	for _, n := range g.Nodes {
		n.Rank = 0
		byID[n.ID] = n
	}
	// Base ranks come from data edges only. Alias nodes are placed afterwards,
	// one column to the left of the object they name, so thousands of names do
	// not pile up in a single leftmost column.
	adj := make(map[string][]string, len(g.Nodes))
	indeg := make(map[string]int, len(g.Nodes))
	for _, n := range g.Nodes {
		indeg[n.ID] = 0
	}
	for _, e := range g.Edges {
		if e.Class == model.ClassInfo {
			continue
		}
		from, to := byID[e.From], byID[e.To]
		if from == nil || to == nil || from.ID == to.ID || from.Kind == "alias" || to.Kind == "alias" {
			continue
		}
		adj[e.From] = append(adj[e.From], e.To)
	}
	for from := range adj {
		sort.Strings(adj[from])
		adj[from] = unique(adj[from])
	}
	color := make(map[string]int, len(g.Nodes)) // 0 white, 1 gray, 2 black
	back := map[string]bool{}
	var dfs func(u string)
	dfs = func(u string) {
		color[u] = 1
		for _, v := range adj[u] {
			switch color[v] {
			case 0:
				dfs(v)
			case 1:
				back[u+"\x00"+v] = true
			}
		}
		color[u] = 2
	}
	for _, n := range g.Nodes {
		if n.Kind == "alias" {
			continue
		}
		if color[n.ID] == 0 {
			dfs(n.ID)
		}
	}
	for u, vs := range adj {
		for _, v := range vs {
			if !back[u+"\x00"+v] {
				indeg[v]++
			}
		}
	}
	var queue []string
	for _, n := range g.Nodes {
		if n.Kind == "alias" {
			continue
		}
		if indeg[n.ID] == 0 {
			queue = append(queue, n.ID)
		}
	}
	sort.Strings(queue)
	for len(queue) > 0 {
		u := queue[0]
		queue = queue[1:]
		ru := byID[u].Rank
		for _, v := range adj[u] {
			if back[u+"\x00"+v] {
				continue
			}
			if nv := byID[v]; nv != nil && nv.Rank < ru+1 {
				nv.Rank = ru + 1
			}
			indeg[v]--
			if indeg[v] == 0 {
				queue = insertSorted(queue, v)
			}
		}
	}
	// Place alias nodes immediately before their target.
	var placeAlias func(n *model.Node, depth int) int
	placeAlias = func(n *model.Node, depth int) int {
		if n == nil || n.Kind != "alias" || depth > 8 {
			return 0
		}
		best := 0
		found := false
		for _, e := range g.OutEdges(n.ID) {
			if e.Class != model.ClassInfo {
				continue
			}
			t := byID[e.To]
			if t == nil {
				continue
			}
			r := t.Rank
			if t.Kind == "alias" {
				r = placeAlias(t, depth+1)
			}
			if !found || r-1 < best {
				best = r - 1
				found = true
			}
		}
		if !found {
			best = 0
		}
		n.Rank = best
		return best
	}
	for _, n := range g.Nodes {
		if n.Kind == "alias" {
			placeAlias(n, 0)
		}
	}
}

func insertSorted(s []string, v string) []string {
	i := sort.SearchStrings(s, v)
	s = append(s, "")
	copy(s[i+1:], s[i:])
	s[i] = v
	return s
}

func unique(in []string) []string {
	if len(in) == 0 {
		return in
	}
	out := in[:1]
	for _, s := range in[1:] {
		if s != out[len(out)-1] {
			out = append(out, s)
		}
	}
	return out
}

// Compute builds a layered layout for the visible groups. If groups is nil or
// empty, all groups are shown. The naming (alias) group is included only when
// includeAliases is true. Ranks are taken from the full graph (AssignRanks must
// have been called), so filtering does not reshuffle the meaning of columns.
func Compute(g *model.Graph, groups map[string]bool, includeAliases bool) *Result {
	return ComputeFiltered(g, groups, includeAliases, nil)
}

// ComputeFiltered is like Compute but additionally restricts the layout to the
// nodes in allow. A nil allow map means no restriction. Group/alias filtering
// still applies, so allow can simply contain every candidate node (for example
// the selected object and its linked neighbours).
func ComputeFiltered(g *model.Graph, groups map[string]bool, includeAliases bool, allow map[string]bool) *Result {
	return ComputeFilteredSpacing(g, groups, includeAliases, allow, 1.0)
}

// ComputeFilteredSpacing is ComputeFiltered with an adjustable spacing factor.
// spacing multiplies the horizontal and vertical gaps between nodes; 1.0 is the
// default layout, values below 1 tighten the map and values above 1 spread it
// out. Node sizes are unchanged. Non-positive values fall back to 1.0.
func ComputeFilteredSpacing(g *model.Graph, groups map[string]bool, includeAliases bool, allow map[string]bool, spacing float64) *Result {
	if spacing <= 0 {
		spacing = 1.0
	}
	gapX := GapX * spacing
	gapY := GapY * spacing
	res := &Result{Pos: map[string]Point{}}
	// 1. Visible nodes.
	vis := map[string]*model.Node{}
	for _, n := range g.Nodes {
		if allow != nil && !allow[n.ID] {
			continue
		}
		if n.Group == model.GroupNaming {
			if !includeAliases {
				continue
			}
		} else if len(groups) > 0 && !groups[n.Group] {
			continue
		}
		vis[n.ID] = n
	}
	res.Visible = len(vis)
	if len(vis) == 0 {
		res.W, res.H = 900, 620
		return res
	}
	// 2. Visible edges between visible nodes.
	type edgePair struct{ from, to string }
	adjOut := map[string][]string{}
	adjIn := map[string][]string{}
	for _, e := range g.Edges {
		if vis[e.From] == nil || vis[e.To] == nil {
			continue
		}
		adjOut[e.From] = append(adjOut[e.From], e.To)
		adjIn[e.To] = append(adjIn[e.To], e.From)
	}
	// 3. Compress used ranks into columns.
	used := map[int]bool{}
	for _, n := range vis {
		used[n.Rank] = true
	}
	var ranks []int
	for r := range used {
		ranks = append(ranks, r)
	}
	sort.Ints(ranks)
	colOfRank := map[int]int{}
	for i, r := range ranks {
		colOfRank[r] = i
	}
	res.Columns = len(ranks)
	cols := make([][]*model.Node, len(ranks))
	for _, n := range vis {
		c := colOfRank[n.Rank]
		cols[c] = append(cols[c], n)
	}
	// 4. Initial ordering within columns: structured, deterministic.
	for c := range cols {
		sort.SliceStable(cols[c], func(i, j int) bool {
			a, b := cols[c][i], cols[c][j]
			if a.Group != b.Group {
				return model.GroupIndex(a.Group) < model.GroupIndex(b.Group)
			}
			if a.Kind != b.Kind {
				return a.Kind < b.Kind
			}
			la, lb := lower(a.Label), lower(b.Label)
			if la != lb {
				return la < lb
			}
			return a.ID < b.ID
		})
	}
	// 5. Barycenter sweeps.
	pos := map[string]float64{}
	reindex := func(c int) {
		for i, n := range cols[c] {
			pos[n.ID] = float64(i)
		}
	}
	for c := range cols {
		reindex(c)
	}
	bary := func(n *model.Node, neighbors []string, fallback float64) float64 {
		sum, cnt := 0.0, 0
		for _, id := range neighbors {
			if _, ok := pos[id]; ok {
				sum += pos[id]
				cnt++
			}
		}
		if cnt == 0 {
			return fallback
		}
		return sum / float64(cnt)
	}
	for iter := 0; iter < 10; iter++ {
		// Forward sweep: order by predecessors.
		for c := 1; c < len(cols); c++ {
			type keyed struct {
				n *model.Node
				b float64
				i int
			}
			ks := make([]keyed, len(cols[c]))
			for i, n := range cols[c] {
				ks[i] = keyed{n, bary(n, adjIn[n.ID], float64(i)), i}
			}
			sort.SliceStable(ks, func(i, j int) bool {
				if ks[i].b != ks[j].b {
					return ks[i].b < ks[j].b
				}
				return ks[i].i < ks[j].i
			})
			for i := range ks {
				cols[c][i] = ks[i].n
				pos[ks[i].n.ID] = float64(i)
			}
		}
		// Backward sweep: order by successors.
		for c := len(cols) - 2; c >= 0; c-- {
			type keyed struct {
				n *model.Node
				b float64
				i int
			}
			ks := make([]keyed, len(cols[c]))
			for i, n := range cols[c] {
				ks[i] = keyed{n, bary(n, adjOut[n.ID], float64(i)), i}
			}
			sort.SliceStable(ks, func(i, j int) bool {
				if ks[i].b != ks[j].b {
					return ks[i].b < ks[j].b
				}
				return ks[i].i < ks[j].i
			})
			for i := range ks {
				cols[c][i] = ks[i].n
				pos[ks[i].n.ID] = float64(i)
			}
		}
	}
	// 6. Coordinates.
	maxCount := 0
	for _, c := range cols {
		if len(c) > maxCount {
			maxCount = len(c)
		}
	}
	colH := func(n int) float64 {
		if n == 0 {
			return 0
		}
		return float64(n)*NodeH + float64(n-1)*gapY
	}
	maxH := colH(maxCount)
	for c, nodes := range cols {
		offset := (maxH - colH(len(nodes))) / 2
		x := Margin + float64(c)*(NodeW+gapX)
		for i, n := range nodes {
			res.Pos[n.ID] = Point{X: x, Y: Margin + offset + float64(i)*(NodeH+gapY)}
		}
	}
	res.W = 2*Margin + float64(len(cols))*NodeW + float64(len(cols)-1)*gapX
	res.H = 2*Margin + maxH
	if len(ranks) > 0 {
		res.MaxRank = ranks[len(ranks)-1]
	}
	return res
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
