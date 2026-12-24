package render

import (
	"strings"
	"testing"

	"wire/internal/model"
)

func TestTextSocketsSection(t *testing.T) {
	g := model.New()
	g.AddNode(&model.Node{ID: "sock:tcp:1", Kind: "netsocket", Group: model.GroupSockets, Label: "tcp 127.0.0.1:8080",
		Status: "listen", Attrs: map[string]string{"protocol": "tcp", "state": "LISTEN", "local_port": "8080", "user": "root", "owner_processes": "sshd[100]"}})
	g.AddNode(&model.Node{ID: "sock:unix:2", Kind: "netsocket", Group: model.GroupSockets, Label: "unix /run/demo.sock",
		Status: "listen", Attrs: map[string]string{"protocol": "unix", "state": "LISTEN", "socket_type": "stream"}})
	g.Finalize()

	out := Text(g, TextOptions{Width: 140, Sections: []string{"sockets"}})
	for _, want := range []string{"NETWORK SOCKETS", "tcp 127.0.0.1:8080", "LISTEN", "root", "sshd[100]", "unix /run/demo.sock"} {
		if !strings.Contains(out, want) {
			t.Errorf("sockets section missing %q:\n%s", want, out)
		}
	}
	// synonym accepted
	short := Text(g, TextOptions{Width: 140, Sections: []string{"sock"}})
	if !strings.Contains(short, "NETWORK SOCKETS") {
		t.Errorf("sock section alias did not render sockets:\n%s", short)
	}
}
