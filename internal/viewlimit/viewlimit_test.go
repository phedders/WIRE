package viewlimit

import (
	"strconv"
	"testing"

	"wire/internal/model"
)

func testNodes(counts map[string]int) []*model.Node {
	var out []*model.Node
	for _, grp := range model.GroupOrder {
		for i := 0; i < counts[grp]; i++ {
			out = append(out, &model.Node{ID: grp + ":" + strconv.Itoa(i), Group: grp, Kind: "test"})
		}
	}
	return out
}

func TestApplyUnlimitedAndSmallViews(t *testing.T) {
	nodes := testNodes(map[string]int{model.GroupStorage: 3, model.GroupNetwork: 2})
	res := Apply(nodes, -1, "", nil)
	if res.Limited || res.Hidden != 0 || res.Shown != 5 || res.Limit != 0 {
		t.Fatalf("unlimited result = %+v", res)
	}
	for _, n := range nodes {
		if !res.Allowed[n.ID] {
			t.Errorf("unlimited view dropped %s", n.ID)
		}
	}
	// Zero selects the automatic default; small graphs stay complete.
	res = Apply(nodes, 0, "", nil)
	if res.Limited || res.Shown != len(nodes) || res.Limit != DefaultLimit {
		t.Fatalf("small default result = %+v", res)
	}
}

func TestApplyFairGroupsPriorityAndSelected(t *testing.T) {
	nodes := testNodes(map[string]int{
		model.GroupOpenFiles: 300,
		model.GroupStorage:   10,
		model.GroupServices:  10,
	})
	// Priority node deep inside the large FD group must still be included.
	priorityID := "openfiles:250"
	selected := "storage:8"
	res := Apply(nodes, 0, selected, map[string]bool{priorityID: true})
	if !res.Limited || res.Limit != DefaultLimit || res.Shown != DefaultLimit || res.Hidden != len(nodes)-DefaultLimit {
		t.Fatalf("limited result = %+v", res)
	}
	if !res.Allowed[selected] {
		t.Error("selected node must always be kept")
	}
	if !res.Allowed[priorityID] {
		t.Error("priority node should be kept")
	}
	// Each small group gets all its nodes; the huge group cannot crowd them out.
	for _, n := range nodes {
		if (n.Group == model.GroupStorage || n.Group == model.GroupServices) && !res.Allowed[n.ID] {
			t.Errorf("small group node %s was crowded out", n.ID)
		}
	}
}

func TestApplySelectedBeyondCapStillCounts(t *testing.T) {
	nodes := testNodes(map[string]int{model.GroupOpenFiles: 10})
	selected := "openfiles:9"
	res := Apply(nodes, 4, selected, nil)
	if !res.Allowed[selected] || res.Shown != 4 || res.Hidden != 6 || !res.Limited {
		t.Fatalf("result = %+v", res)
	}
}

func TestNextLimit(t *testing.T) {
	if got := NextLimit(0, 500); got != DefaultLimit+Step {
		t.Errorf("NextLimit(default) = %d", got)
	}
	if got := NextLimit(DefaultLimit, 200); got != -1 {
		t.Errorf("NextLimit(covering total) = %d, want -1", got)
	}
	if got := NextLimit(-1, 500); got != -1 {
		t.Errorf("NextLimit(unlimited) = %d", got)
	}
}
