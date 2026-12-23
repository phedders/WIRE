package layout

import (
	"fmt"
	"math"
	"sort"
	"testing"

	"wire/internal/model"
)

func TestComputeFiltered(t *testing.T) {
	g := model.New()
	for _, id := range []string{"a", "b", "c", "d"} {
		g.AddNode(&model.Node{ID: id, Kind: "disk", Label: id})
	}
	g.AddEdge("a", "b", "link", model.ClassData, "")
	g.AddEdge("b", "c", "link", model.ClassData, "")
	AssignRanks(g)

	all := Compute(g, nil, true)
	if len(all.Pos) != 4 {
		t.Fatalf("unfiltered layout has %d nodes, want 4", len(all.Pos))
	}

	only := ComputeFiltered(g, nil, true, map[string]bool{"a": true, "b": true})
	if len(only.Pos) != 2 {
		t.Fatalf("filtered layout has %d nodes, want 2", len(only.Pos))
	}
	if _, ok := only.Pos["c"]; ok {
		t.Fatalf("filtered layout unexpectedly contains c")
	}
}

func TestComputeFilteredSpacing(t *testing.T) {
	g := model.New()
	for _, id := range []string{"a", "b", "c"} {
		g.AddNode(&model.Node{ID: id, Kind: "disk", Label: id})
	}
	g.AddEdge("a", "b", "link", model.ClassData, "")
	g.AddEdge("b", "c", "link", model.ClassData, "")
	AssignRanks(g)

	normal := ComputeFilteredSpacing(g, nil, true, nil, 1.0)
	wide := ComputeFilteredSpacing(g, nil, true, nil, 2.0)
	tight := ComputeFilteredSpacing(g, nil, true, nil, 0.5)
	if !(wide.W > normal.W && normal.W > tight.W) {
		t.Fatalf("widths should grow with spacing: tight=%.1f normal=%.1f wide=%.1f", tight.W, normal.W, wide.W)
	}
	// Node positions differ only in the gaps, never in node size.
	xgapNormal := normal.Pos["b"].X - normal.Pos["a"].X
	xgapWide := wide.Pos["b"].X - wide.Pos["a"].X
	if got, want := xgapWide-xgapNormal, (GapX * 1.0); got < want-1 || got > want+1 {
		t.Errorf("horizontal gap delta = %.1f, want ~%.1f", got, want)
	}
	if normal.Pos["a"].X != tight.Pos["a"].X {
		t.Errorf("first column should not move with spacing")
	}
	// Non-positive spacing falls back to default.
	fallback := ComputeFilteredSpacing(g, nil, true, nil, 0)
	if fallback.W != normal.W {
		t.Errorf("zero spacing should fall back to default: got W=%.1f want %.1f", fallback.W, normal.W)
	}
}

// fanGraph builds src -> leaf_00..leaf_{n-1} -> dst so the middle tier has n
// objects and all other tiers have one.
func fanGraph(n int) *model.Graph {
	g := model.New()
	g.AddNode(&model.Node{ID: "src", Kind: "disk", Label: "src"})
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("leaf_%02d", i)
		g.AddNode(&model.Node{ID: id, Kind: "disk", Label: id})
	}
	g.AddNode(&model.Node{ID: "dst", Kind: "disk", Label: "dst"})
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("leaf_%02d", i)
		g.AddEdge("src", id, "link", model.ClassData, "")
		g.AddEdge(id, "dst", "link", model.ClassData, "")
	}
	AssignRanks(g)
	return g
}

func TestAdaptiveSpacingScalesCrowdedTierOnly(t *testing.T) {
	const n = 24
	g := fanGraph(n)
	res := ComputeFilteredSpacing(g, nil, true, nil, 1.0)

	scale := adaptiveTierScale(n)
	if scale <= 1.0 || scale >= densityCap {
		t.Fatalf("unexpected adaptive scale for %d objects: %.4f", n, scale)
	}
	if math.Abs(res.AdaptiveScale-scale) > 1e-9 {
		t.Errorf("AdaptiveScale = %.4f, want %.4f", res.AdaptiveScale, scale)
	}
	if res.AdaptiveTiers != 1 {
		t.Errorf("AdaptiveTiers = %d, want 1 (only the middle tier is crowded)", res.AdaptiveTiers)
	}
	// Vertical row gap inside the crowded tier grows by the tier scale.
	rowGap := res.Pos["leaf_01"].Y - res.Pos["leaf_00"].Y - NodeH
	if want := GapY * scale; math.Abs(rowGap-want) > 1e-6 {
		t.Errorf("crowded tier row gap = %.3f, want %.3f", rowGap, want)
	}
	// Both horizontal gaps adjacent to the crowded tier grow too.
	inGap := res.Pos["leaf_00"].X - res.Pos["src"].X - NodeW
	outGap := res.Pos["dst"].X - res.Pos["leaf_00"].X - NodeW
	if want := GapX * scale; math.Abs(inGap-want) > 1e-6 || math.Abs(outGap-want) > 1e-6 {
		t.Errorf("gaps around crowded tier = %.3f / %.3f, want %.3f", inGap, outGap, want)
	}
	wantW := 2*Margin + 3*NodeW + 2*GapX*scale
	wantH := 2*Margin + float64(n)*NodeH + float64(n-1)*GapY*scale
	if math.Abs(res.W-wantW) > 1e-6 || math.Abs(res.H-wantH) > 1e-6 {
		t.Errorf("dense layout size = %.2f x %.2f, want %.2f x %.2f", res.W, res.H, wantW, wantH)
	}

	// The slider's spacing factor remains the base multiplier: doubling it
	// doubles the base gap while the same adaptive tier multiplier applies.
	wide := ComputeFilteredSpacing(g, nil, true, nil, 2.0)
	wideRowGap := wide.Pos["leaf_01"].Y - wide.Pos["leaf_00"].Y - NodeH
	if want := GapY * 2.0 * scale; math.Abs(wideRowGap-want) > 1e-6 {
		t.Errorf("crowded tier row gap at 2.0x = %.3f, want %.3f", wideRowGap, want)
	}
	if math.Abs(wide.AdaptiveScale-scale) > 1e-9 {
		t.Errorf("adaptive scale should be independent of base spacing: got %.4f want %.4f", wide.AdaptiveScale, scale)
	}

	// More objects in the tier scale up further; the multiplier is capped.
	if adaptiveTierScale(16) <= adaptiveTierScale(9) || adaptiveTierScale(64) <= adaptiveTierScale(16) {
		t.Errorf("adaptive scale should grow with tier population: 9=%.3f 16=%.3f 64=%.3f",
			adaptiveTierScale(9), adaptiveTierScale(16), adaptiveTierScale(64))
	}
	if got := adaptiveTierScale(100000); math.Abs(got-densityCap) > 1e-9 {
		t.Errorf("adaptive scale cap = %.3f, want %.3f", got, densityCap)
	}
}

func TestAdaptiveSpacingLeavesSparseTiersCompact(t *testing.T) {
	g := model.New()
	for i := 0; i < 3; i++ {
		a := fmt.Sprintf("a%d", i)
		b := fmt.Sprintf("b%d", i)
		g.AddNode(&model.Node{ID: a, Kind: "disk", Label: a})
		g.AddNode(&model.Node{ID: b, Kind: "disk", Label: b})
		g.AddEdge(a, b, "link", model.ClassData, "")
	}
	AssignRanks(g)
	res := ComputeFilteredSpacing(g, nil, true, nil, 1.0)
	if res.AdaptiveScale != 1 || res.AdaptiveTiers != 0 {
		t.Errorf("sparse tiers should not auto-expand: scale=%.3f tiers=%d", res.AdaptiveScale, res.AdaptiveTiers)
	}
	if got := res.Pos["b1"].Y - res.Pos["b0"].Y - NodeH; math.Abs(got-GapY) > 1e-6 {
		t.Errorf("sparse row gap = %.3f, want base %.3f", got, GapY)
	}
	if got := res.Pos["b0"].X - res.Pos["a0"].X - NodeW; math.Abs(got-GapX) > 1e-6 {
		t.Errorf("sparse horizontal gap = %.3f, want base %.3f", got, GapX)
	}
	if got := adaptiveTierScale(int(densityThreshold)); got != 1.0 {
		t.Errorf("tier at threshold should use base spacing, got %.3f", got)
	}
}

func TestAliasVisibilityFollowsVisibleTargets(t *testing.T) {
	g := model.New()
	add := func(id, kind, group string) {
		g.AddNode(&model.Node{ID: id, Kind: kind, Group: group, Label: id})
	}
	add("disk", "disk", model.GroupStorage)
	add("pci", "pci", model.GroupHardware)
	add("al-disk", "alias", model.GroupNaming)
	add("al-pci", "alias", model.GroupNaming)
	add("al-chain", "alias", model.GroupNaming)
	add("al-chain-hidden", "alias", model.GroupNaming)
	g.Node("al-disk").Attrs = map[string]string{"target": "disk"}
	g.Node("al-pci").Attrs = map[string]string{"target": "pci"}
	g.Node("al-chain").Attrs = map[string]string{"target": "al-disk"}
	g.Node("al-chain-hidden").Attrs = map[string]string{"target": "al-pci"}
	g.AddEdge("al-disk", "disk", "alias of", model.ClassInfo, "alias")
	g.AddEdge("al-pci", "pci", "alias of", model.ClassInfo, "alias")
	g.AddEdge("al-chain", "al-disk", "alias of", model.ClassInfo, "alias")
	g.AddEdge("al-chain-hidden", "al-pci", "alias of", model.ClassInfo, "alias")
	AssignRanks(g)

	// Storage + Aliases: only aliases whose target chain reaches a visible
	// storage object appear; hidden PCI/char aliases are pruned.
	storageAliases := ComputeFilteredSpacing(g, map[string]bool{
		model.GroupStorage: true, model.GroupHardware: false, model.GroupNaming: true,
	}, true, nil, 1.0)
	for _, id := range []string{"disk", "al-disk", "al-chain"} {
		if _, ok := storageAliases.Pos[id]; !ok {
			t.Errorf("Storage+Aliases layout should include %s: %v", id, keys(storageAliases.Pos))
		}
	}
	for _, id := range []string{"pci", "al-pci", "al-chain-hidden"} {
		if _, ok := storageAliases.Pos[id]; ok {
			t.Errorf("Storage+Aliases layout should prune %s: %v", id, keys(storageAliases.Pos))
		}
	}

	// Aliases-only view keeps every alias as a standalone naming index even
	// though no target group is enabled.
	aliasOnly := ComputeFilteredSpacing(g, map[string]bool{
		model.GroupStorage: false, model.GroupHardware: false, model.GroupNaming: true,
	}, true, nil, 1.0)
	for _, id := range []string{"al-disk", "al-pci", "al-chain", "al-chain-hidden"} {
		if _, ok := aliasOnly.Pos[id]; !ok {
			t.Errorf("Aliases-only layout should include %s: %v", id, keys(aliasOnly.Pos))
		}
	}
	if _, ok := aliasOnly.Pos["disk"]; ok {
		t.Errorf("Aliases-only layout should not include non-alias target disk")
	}

	// With every group enabled all aliases are visible.
	all := ComputeFilteredSpacing(g, map[string]bool{
		model.GroupStorage: true, model.GroupHardware: true, model.GroupNaming: true,
	}, true, nil, 1.0)
	for _, id := range []string{"disk", "pci", "al-disk", "al-pci", "al-chain", "al-chain-hidden"} {
		if _, ok := all.Pos[id]; !ok {
			t.Errorf("all-groups layout should include %s: %v", id, keys(all.Pos))
		}
	}

	// Allow-map views (subsystem /dev/aliases, isolation, Linked) keep aliases
	// selected by the scope even when their target is outside the scope.
	allow := ComputeFilteredSpacing(g, nil, true, map[string]bool{"al-pci": true}, 1.0)
	if _, ok := allow.Pos["al-pci"]; !ok || len(allow.Pos) != 1 {
		t.Errorf("allow-map layout should keep al-pci only: %v", keys(allow.Pos))
	}
}

func keys(m map[string]Point) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
