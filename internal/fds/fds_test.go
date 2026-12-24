package fds

import (
	"testing"

	"wire/internal/model"
)

func TestForNodeProcessServiceAndContainer(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "proc:100", Kind: "process", Group: model.GroupProcesses, Label: "demo"})
	g.AddNode(&model.Node{ID: "proc:101", Kind: "process", Group: model.GroupProcesses, Label: "child"})
	g.AddNode(&model.Node{ID: "fd:100:3", Kind: "fd", Group: model.GroupOpenFiles, Label: "fd 3 /a",
		Attrs: map[string]string{"fd": "3", "pid": "100", "path": "/a", "type": "regular file", "size": "1K"}})
	g.AddNode(&model.Node{ID: "fd:101:4", Kind: "fd", Group: model.GroupOpenFiles, Label: "fd 4 /b",
		Attrs: map[string]string{"fd": "4", "pid": "101", "path": "/b"}})
	g.AddNode(&model.Node{ID: "unit:demo.service", Kind: "service", Group: model.GroupServices, Label: "demo.service"})
	g.AddNode(&model.Node{ID: "ct:docker:web", Kind: "container", Group: model.GroupVirtualization, Label: "web"})
	g.AddEdge("proc:100", "fd:100:3", "holds open", model.ClassData, "process-fd")
	g.AddEdge("proc:100", "proc:101", "child", model.ClassData, "process-tree")
	g.AddEdge("proc:101", "fd:101:4", "holds open", model.ClassData, "process-fd")
	g.AddEdge("unit:demo.service", "proc:100", "runs", model.ClassData, "process-service")
	g.AddEdge("ct:docker:web", "proc:101", "runs", model.ClassData, "container-process")
	g.Finalize()

	procFDs := ForNode(g, g.Node("proc:100"))
	if len(procFDs) != 2 || procFDs[0].ID != "fd:100:3" || procFDs[1].ID != "fd:101:4" {
		t.Errorf("process fds = %+v", procFDs)
	}
	svcFDs := ForNode(g, g.Node("unit:demo.service"))
	if len(svcFDs) != 2 {
		t.Errorf("service fds = %+v", svcFDs)
	}
	ctFDs := ForNode(g, g.Node("ct:docker:web"))
	if len(ctFDs) != 1 || ctFDs[0].ID != "fd:101:4" {
		t.Errorf("container fds = %+v", ctFDs)
	}
	if got := Summary(procFDs[0]); got != "regular file · 1K" {
		t.Errorf("Summary = %q", got)
	}
}
