package filter

import (
	"testing"

	"wire/internal/model"
)

func TestFilterMatchWhitelistBlacklist(t *testing.T) {
	listen := &model.Node{ID: "sock:1", Kind: "netsocket", Group: model.GroupSockets, Status: "listen",
		Attrs: map[string]string{"state": "LISTEN", "protocol": "tcp"}}
	est := &model.Node{ID: "sock:2", Kind: "netsocket", Group: model.GroupSockets, Status: "established",
		Attrs: map[string]string{"state": "ESTABLISHED", "protocol": "tcp"}}
	disk := &model.Node{ID: "blk:sda", Kind: "disk", Group: model.GroupStorage}

	f := FromAttr("state", "LISTEN", true)
	if !f.Match(listen) || f.Match(est) || f.Match(disk) {
		t.Errorf("attr whitelist match failed: f=%+v", f)
	}
	if !Allowed([]Filter{f}, listen) || Allowed([]Filter{f}, est) || Allowed([]Filter{f}, disk) {
		t.Errorf("whitelist Allowed failed")
	}
	if !Allowed([]Filter{FromField("kind", "Kind", "disk", false)}, listen) {
		t.Errorf("blacklist should allow non-matching object")
	}
	if Allowed([]Filter{FromAttr("state", "LISTEN", false)}, listen) {
		t.Errorf("blacklist should reject matching object")
	}
	// Value match is case-insensitive/trimmed.
	if !Allowed([]Filter{FromAttr("state", " listen ", true)}, listen) {
		t.Errorf("case-insensitive match failed")
	}
	if got := (Filter{Display: "State", Value: "LISTEN", Whitelist: false}).Describe(); got != "blacklist State = LISTEN" {
		t.Errorf("Describe = %q", got)
	}
	add := Add(nil, f)
	add = Add(add, f)
	if len(add) != 1 {
		t.Errorf("dedupe Add len = %d", len(add))
	}
	add = ToggleMode(add, 0)
	if add[0].Whitelist {
		t.Errorf("ToggleMode failed")
	}
	if len(Remove(add, 0)) != 0 {
		t.Errorf("Remove failed")
	}
	if Signature([]Filter{f}) == "" {
		t.Errorf("empty signature")
	}
}
