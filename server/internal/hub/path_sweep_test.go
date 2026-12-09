package hub

import (
	"encoding/json"
	"testing"

	"github.com/nwverse/persona/server/internal/proto"
)

func TestHubWindowsDirectoryIdentity(t *testing.T) {
	m := &Machine{info: proto.NodeInfo{Home: `c:/Users/Me`, DataDir: `c:/Custom/State`}}
	if got := m.assistantCwdOf(""); got != `C:\Custom\State\assistant` {
		t.Fatal(got)
	}
	if !isAssistantOf(proto.Session{Cwd: `c:/custom/state/ASSISTANT/`}, m.assistantCwdOf(""), "") {
		t.Fatal("custom assistant directory spelling mismatch")
	}
	if !isMeetingRoomCwd(`C:\State\GUEST-MEETING\room`) || !m.isGuestCwd(`C:\custom\state\GUEST`) {
		t.Fatal("Windows guest directories were misclassified")
	}
}

func TestFsChangedWindowsPathIdentity(t *testing.T) {
	tn := newTermNode(t)
	h := tn.hub
	c := fsClient(h, roleFull)
	say(h, c, map[string]any{"type": "fs_watch", "machine_id": "m1", "cwd": `c:/Work/App`, "paths": []string{`c:/Work/App/src`}, "git": true})
	h.byID["m1"].onEvent("fs.changed", json.RawMessage(`{"dirs":["C:\\work\\app\\SRC"],"git":["C:\\WORK\\APP\\"]}`))
	m := nextFsChanged(c)
	if m == nil || m["cwd"] != `c:/Work/App` || m["git"] != true {
		t.Fatalf("change was not routed with the browser's spelling: %+v", m)
	}
	waitFSWatchIdle(t, tn.where)
}
