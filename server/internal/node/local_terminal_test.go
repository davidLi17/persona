package node

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nwverse/persona/server/internal/host"
	"github.com/nwverse/persona/server/internal/proto"
)

func terminalNodeFixture(t *testing.T) (*Node, func() string) {
	t.Helper()
	n, _ := testNode(t)
	const id = "terminal-one"
	n.state.authorityLoaded = true
	n.agents[id] = host.Agent{Agent: "codex", PaneID: "w1:p1", ForegroundPID: 3100}
	n.panes = map[string]string{"w1:p1": id}
	n.codices = newCodexRegistry()
	path := filepath.Join(t.TempDir(), "rollout-terminal-one.jsonl")
	n.codices.threads[id] = codexSource{path: path, thread: "thread-one"}
	n.codexPanePIDs = map[string]codexPanePID{"w1:p1": {pid: 3100, start: "process-one"}}
	h, _ := methodHerdr(t, func(method string, params map[string]any) any {
		return map[string]any{"process_info": map[string]any{"foreground_processes": []any{map[string]any{"pid": 3100, "name": "codex", "argv0": "codex"}}}}
	})
	n.hosts = herdrHosts(h)
	oldLine, oldMark, oldOpen := nodeLineage, procStartMarkOf, terminalOpenRollouts
	t.Cleanup(func() { nodeLineage, procStartMarkOf, terminalOpenRollouts = oldLine, oldMark, oldOpen })
	nodeLineage = func() []int { return nil }
	mark := "process-one"
	procStartMarkOf = func(pid int) string {
		if pid == 3100 {
			return mark
		}
		return ""
	}
	terminalOpenRollouts = func([]codexProcess) (map[int][]string, bool) { return map[int][]string{3100: {path}}, true }
	return n, func() string { return mark }
}

func TestLocalTerminalCallerRequiresVerifiedProcessAndSession(t *testing.T) {
	n, _ := terminalNodeFixture(t)
	id, instance := n.localTerminalOf(t.Context(), []int{3101, 3100}, "terminal-one", "w1:p1")
	if id != "terminal-one" || len(instance) != 64 {
		t.Fatalf("caller=%q instance=%q", id, instance)
	}
	for _, tc := range []struct {
		name, claimed, pane string
		line                []int
	}{
		{"foreign_process", "terminal-one", "w1:p1", []int{9999}},
		{"forged_session", "someone-else", "w1:p1", []int{3101, 3100}},
		{"forged_pane", "terminal-one", "w9:p9", []int{3101, 3100}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if id, _ := n.localTerminalOf(t.Context(), tc.line, tc.claimed, tc.pane); id != "" {
				t.Fatalf("forged caller became %s", id)
			}
		})
	}
	procStartMarkOf = func(int) string { return "reused-pid" }
	if id, _ := n.localTerminalOf(t.Context(), []int{3100}, "", ""); id != "" {
		t.Fatal("reused PID accepted")
	}
}

func TestSupervisedTerminalProvenancePrecedesMCPAndSurvivesRestart(t *testing.T) {
	for _, reason := range []string{"supervised", "subagent", "pending_start", "unknown_start", "state_loading", "state_load_failed", "host_child"} {
		t.Run(reason, func(t *testing.T) {
			n, _ := terminalNodeFixture(t)
			switch reason {
			case "supervised":
				n.state.put("terminal-one", sessionState{SupervisedTask: true})
				n.state.put("terminal-one", sessionState{})
				data, err := json.Marshal(n.state.Sessions)
				if err != nil {
					t.Fatal(err)
				}
				restored := map[string]sessionState{}
				if err := json.Unmarshal(data, &restored); err != nil {
					t.Fatal(err)
				}
				n.state = &stateFile{Sessions: restored, authorityLoaded: true}
			case "subagent":
				n.state.put("terminal-one", sessionState{IsSubagent: true})
			case "pending_start":
				n.terminalTaskStarts.Add(1)
			case "unknown_start":
				n.state.put("unbound", sessionState{SupervisedTask: true, SupervisedPending: true})
			case "state_loading":
				n.state.beginLoad()
			case "state_load_failed":
				n.state.authorityLoaded = false
			case "host_child":
				a := n.agents["terminal-one"]
				a.ParentPaneID = "hc:parent"
				n.agents["terminal-one"] = a
			}
			if id, _ := n.localTerminalOf(t.Context(), []int{3100}, "", ""); id != "" {
				t.Fatalf("%s gained tools", reason)
			}
		})
	}
}

func TestTerminalDeliveryDoesNotResumeOrChangeSession(t *testing.T) {
	n, _ := terminalNodeFixture(t)
	instance := n.terminalInstance(t.Context(), "terminal-one")
	if len(instance) != 64 {
		t.Fatal("missing live instance")
	}
	a := n.agents["terminal-one"]
	a.AgentStatus = proto.StatusWorking
	n.agents["terminal-one"] = a
	if err := n.sendLocked(t.Context(), "terminal-one", "reminder", nil, sendOpts{TerminalInstance: instance}); rpcCode(err) != "terminal_instance_busy" {
		t.Fatalf("busy terminal not refused for queuing: %v", err)
	}
	n.mu.Lock()
	delete(n.agents, "terminal-one")
	n.mu.Unlock()
	err := n.send(context.Background(), "terminal-one", "a reminder", nil, sendOpts{TerminalInstance: instance})
	if err == nil || rpcCode(err) != "terminal_instance_unavailable" {
		t.Fatalf("closed terminal send: %v", err)
	}
	if len(n.state.Sessions) != 0 {
		t.Fatal("a replacement session was created")
	}
}

func TestSupervisedTerminalStartWaitsForDurableSource(t *testing.T) {
	n, hub := runtimeNode(t)
	n.state.put("worker", sessionState{SupervisedTask: true, Pane: "hc:worker"})
	for _, mode := range []string{"recorded", "missing", "wrong_pane"} {
		hub.mu.Lock()
		hub.answer = func(method string, _ json.RawMessage) (any, error, bool) {
			if method != "state.load" {
				return nil, nil, false
			}
			states := map[string]sessionState{}
			if mode != "missing" {
				st, _ := n.state.get("worker")
				if !st.SupervisedTask {
					t.Error("state load preceded provenance registration")
				}
				if mode == "wrong_pane" {
					st.Pane = "other"
				}
				states["worker"] = st
			}
			return map[string]any{"sessions": states}, nil, true
		}
		hub.mu.Unlock()
		err := n.confirmSupervisedDispatch(t.Context(), "worker")
		if (err == nil) != (mode == "recorded") {
			t.Fatalf("durable %s: %v", mode, err)
		}
	}
}

func TestSupervisedDispatchReservesBeforeAnyHCLaunch(t *testing.T) {
	n, hub := runtimeNode(t)
	n.state.authorityLoaded = true
	observed := false
	hub.mu.Lock()
	hub.answer = func(method string, _ json.RawMessage) (any, error, bool) {
		if method != "state.load" {
			return nil, nil, false
		}
		n.state.mu.Lock()
		defer n.state.mu.Unlock()
		for _, st := range n.state.Sessions {
			if st.SupervisedTask && st.SupervisedPending {
				observed = true
			}
		}
		return nil, errors.New("storage confirmation unavailable"), true
	}
	hub.mu.Unlock()
	raw := json.RawMessage(`{"supervised_task":true,"host":"herdr-core","launcher":"codex","cwd":"/work"}`)
	_, err := n.handleMethod(t.Context(), "session.start", raw)
	if err == nil || !observed {
		t.Fatalf("start passed the pre-launch persistence barrier: observed=%v err=%v", observed, err)
	}
	if n.terminalTaskStarts.Load() != 0 {
		t.Fatal("failed reservation leaked the running counter")
	}
	n.mu.Lock()
	agents := len(n.agents)
	n.mu.Unlock()
	if agents != 0 {
		t.Fatal("an agent launched before provenance confirmation")
	}
}

func TestOrdinaryTodoStartDoesNotRegisterWorker(t *testing.T) {
	n, h, cwd := herdrNode(t)
	startHerdr(h, "w1:p2", proto.StatusUnknown)
	h.reply("workspace.list", map[string]any{"workspaces": []any{map[string]any{"workspace_id": "w1", "label": "User todo", "cwd": cwd}}})
	raw, _ := json.Marshal(map[string]any{"cwd": cwd, "workspace_id": "w1", "task_id": "todo_0e1139f3974ded25", "launcher": "claude", "agent_type": "claude", "async": true})
	if _, err := n.handle(t.Context(), "session.start", raw); err != nil {
		t.Fatalf("ordinary todo start refused: %v", err)
	}
	waitCalls(t, h, "pane.send_input", 1)
	n.state.mu.Lock()
	defer n.state.mu.Unlock()
	if len(n.state.Sessions) == 0 {
		t.Fatal("ordinary start was not recorded")
	}
	for _, st := range n.state.Sessions {
		if st.SupervisedTask || st.SupervisedPending {
			t.Fatal("ordinary todo became a permanent Worker")
		}
		if st.TaskID != "todo_0e1139f3974ded25" {
			t.Fatalf("todo association lost: %q", st.TaskID)
		}
	}
}

func TestOrdinaryTodoAssociationKeepsVerifiedTerminalTools(t *testing.T) {
	n, _ := terminalNodeFixture(t)
	n.state.put("terminal-one", sessionState{TaskID: "todo_0e1139f3974ded25"})
	n.state.put("terminal-one", sessionState{TaskID: "todo_0e1139f3974ded25", Pane: "w1:p1"})
	st, _ := n.state.get("terminal-one")
	if st.SupervisedTask {
		t.Fatal("workspace association was promoted to formal provenance")
	}
	if id, proof := n.localTerminalOf(t.Context(), []int{3100}, "terminal-one", "w1:p1"); id != "terminal-one" || len(proof) != 64 {
		t.Fatalf("ordinary todo identity denied: %q %q", id, proof)
	}
	if id := n.terminalSessionBeforeAssistant([]int{3100}); id != "terminal-one" {
		t.Fatal("terminal could inherit an assistant ancestor")
	}
}

func TestOrdinaryClaudeTodoTerminalGetsVerifiedIdentity(t *testing.T) {
	n, home := testNode(t)
	const id = "73c83f1e-98fb-47ed-ae36-9d255793f2e6"
	pid := os.Getpid()
	writeClaudeSession(t, home, pid, id, "cli")
	n.state.authorityLoaded = true
	n.state.put(id, sessionState{TaskID: "todo_0e1139f3974ded25", Pane: "hc:t11t"})
	n.agents[id] = host.Agent{Agent: "claude", PaneID: "hc:t11t", ForegroundPID: pid}
	h, _ := methodHerdr(t, func(string, map[string]any) any {
		return map[string]any{"process_info": map[string]any{"foreground_processes": []any{map[string]any{"pid": pid, "name": "claude", "argv0": "claude"}}}}
	})
	n.hosts = herdrHosts(h)
	old := nodeLineage
	nodeLineage = func() []int { return nil }
	t.Cleanup(func() { nodeLineage = old })
	if got, proof := n.localTerminalOf(t.Context(), []int{pid}, id, "hc:t11t"); got != id || len(proof) != 64 {
		t.Fatalf("ordinary Claude todo refused: %q %q", got, proof)
	}
}
