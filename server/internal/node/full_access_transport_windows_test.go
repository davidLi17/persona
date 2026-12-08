//go:build windows

package node

import (
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
)

// Exercise the real Windows AF_UNIX socket, rather than injecting a process
// lineage directly into sourcePermissionIn.
func TestOwnerFullAccessWindowsMCPTransport(t *testing.T) {
	n, hub := runtimeNode(t)
	p, _ := fakeAssistant(n, sidA, proto.ModeBypass)
	p.cmd = &exec.Cmd{Process: &os.Process{Pid: os.Getpid()}}
	p.born = time.Now()
	n.state.put(sidA, sessionState{Origin: "user", OriginKnown: true, RuntimeAssistant: true, IsMain: true, Cwd: t.TempDir(), AppMode: proto.ModeBypass})
	ask := mcpRelay(t, n, hub)
	args := json.RawMessage(`{"action":"set","key":"assistant.supervision_batch_minutes","value":1}`)
	request := map[string]any{"kind": "mcp.call", "name": "persona_settings", "session_id": sidA, "assistant": true, "args": args}
	got := ask(request)
	raw, _ := json.Marshal(got["source_permission"])
	var proof proto.SourcePermission
	if err := json.Unmarshal(raw, &proof); err != nil || !proof.Matches(sidA, "persona_settings", args) || proof.Class != peerModeBypass {
		t.Fatalf("Windows socket lost the print-mode process proof: %+v, %v", proof, err)
	}
	// A task must not get this extra tool proof, even if it runs in bypass mode.
	n.state.update(sidA, func(st *sessionState) bool { st.Origin, st.IsMain = "task", false; return true })
	if got := ask(request); got["source_permission"] != nil {
		t.Fatal("task inherited the owner's tool proof")
	}
}
