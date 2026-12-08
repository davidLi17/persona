//go:build windows

package node

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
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

// Match the installed print-mode chain: pwsh launcher -> Claude -> personad
// MCP. Only the launcher is registered in n.procs, and print mode need not
// write Claude's interactive sessions/<pid>.json registry.
func TestOwnerFullAccessWindowsPwshWrapper(t *testing.T) {
	shell, err := exec.LookPath("pwsh")
	if err != nil {
		t.Fatal(err)
	}
	n := assistantNode(t)
	p, _ := fakeAssistant(n, sidA, proto.ModeBypass)
	n.state.put(sidA, sessionState{Origin: "user", OriginKnown: true, RuntimeAssistant: true, IsMain: true, Cwd: t.TempDir(), AppMode: proto.ModeBypass})
	dir, err := os.MkdirTemp("/tmp", "pwsh-mcp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "s"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	_ = ln.SetDeadline(time.Now().Add(15 * time.Second))
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	// Pass the executable as an argument rather than interpolating a shell path.
	cmd := exec.CommandContext(ctx, shell, "-NoProfile", "-Command", "& $env:PERSONA_PROOF_TEST_EXE '-test.run=^TestOwnerFullAccessWindowsMCPHelper$'")
	cmd.Env = append(os.Environ(), "PERSONA_PROOF_TEST_ROLE=claude", "PERSONA_PROOF_TEST_SOCKET="+ln.Addr().String(), "PERSONA_PROOF_TEST_EXE="+os.Args[0])
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	p.cmd, p.born, p.pidStart = cmd, time.Now(), assistantPIDStart(cmd)
	waited := false
	defer func() {
		cancel()
		if !waited {
			_ = cmd.Wait()
		}
	}()
	c, err := ln.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	var request struct {
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	}
	if err := json.NewDecoder(c).Decode(&request); err != nil {
		t.Fatal(err)
	}
	peer, err := ccPluginPeerPID(c)
	if err != nil {
		t.Fatal(err)
	}
	pids := lineage(peer, parentPID)
	proof := n.sourcePermission(c, sidA, request.Name, request.Args)
	if err := json.NewEncoder(c).Encode(proof); err != nil {
		t.Fatal(err)
	}
	if !proof.Matches(sidA, request.Name, request.Args) || proof.Class != peerModeBypass {
		t.Fatalf("pwsh launcher %d, real peer lineage %v: %+v", cmd.Process.Pid, pids, proof)
	}
	if len(pids) < 3 || pids[2] != cmd.Process.Pid {
		t.Fatalf("expected MCP -> Claude -> pwsh %d, got %v", cmd.Process.Pid, pids)
	}
	err = cmd.Wait()
	waited = true
	if err != nil {
		t.Fatalf("wrapper: %v: %s", err, output.String())
	}
	t.Logf("real Windows socket: peer lineage=%v launcher=%d class=%s valid=%t", pids, cmd.Process.Pid, proof.Class, proof.Valid())
}

func TestOwnerFullAccessWindowsMCPHelper(t *testing.T) {
	switch os.Getenv("PERSONA_PROOF_TEST_ROLE") {
	case "claude":
		cmd := exec.Command(os.Args[0], "-test.run=^TestOwnerFullAccessWindowsMCPHelper$")
		cmd.Env = append(os.Environ(), "PERSONA_PROOF_TEST_ROLE=mcp")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("MCP child: %v: %s", err, output)
		}
	case "mcp":
		c, err := net.DialTimeout("unix", os.Getenv("PERSONA_PROOF_TEST_SOCKET"), 10*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(10 * time.Second))
		request := map[string]any{"name": "persona_settings", "args": map[string]any{"action": "set", "key": "assistant.supervision_batch_minutes", "value": 1}}
		if err := json.NewEncoder(c).Encode(request); err != nil {
			t.Fatal(err)
		}
		var proof proto.SourcePermission
		if err := json.NewDecoder(c).Decode(&proof); err != nil || !proof.Valid() {
			t.Fatalf("proof=%+v error=%v", proof, err)
		}
	}
}
