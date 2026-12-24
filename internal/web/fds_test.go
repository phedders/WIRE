package web

import (
	"encoding/json"
	"strings"
	"testing"

	"wire/internal/model"
)

func TestWebOpenFilesGroupAndInspectorSupport(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "proc:100", Kind: "process", Group: model.GroupProcesses, Label: "demo"})
	g.AddNode(&model.Node{ID: "fd:100:3", Kind: "fd", Group: model.GroupOpenFiles, Label: "fd 3 /var/log/demo.log",
		Attrs: map[string]string{"fd": "3", "path": "/var/log/demo.log", "size": "1.2K"}})
	g.AddEdge("proc:100", "fd:100:3", "holds open", model.ClassData, "process-fd")
	g.Finalize()
	s, err := New(g, Options{})
	if err != nil {
		t.Fatal(err)
	}
	var meta meta
	if err := json.Unmarshal(s.metaJSON, &meta); err != nil {
		t.Fatal(err)
	}
	if meta.DefaultGroups[model.GroupOpenFiles] || meta.DefaultGroups[model.GroupProcesses] {
		t.Errorf("openfiles/processes should default off: %+v", meta.DefaultGroups)
	}
	found := false
	for _, grp := range meta.Groups {
		if grp.ID == model.GroupOpenFiles && grp.Title == "Open Files" && grp.Count == 1 {
			found = true
		}
	}
	if !found {
		t.Errorf("openfiles group metadata missing: %+v", meta.Groups)
	}
	js := string(appJS)
	for _, want := range []string{"Open file descriptors", "openFDNodesForNode", "process-fd"} {
		if !strings.Contains(js, want) {
			t.Errorf("app.js missing %q", want)
		}
	}
}
