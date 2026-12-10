package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/rpc"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/db"
	"github.com/nwverse/persona/server/internal/devicewire"
	"github.com/nwverse/persona/server/internal/proto"
)

type terminalHistoryStore struct {
	*heldRestartStore
	states   map[string]db.NodeSession
	stateErr error
}

func (s *terminalHistoryStore) NodeSessions(context.Context, string) (map[string]db.NodeSession, error) {
	return s.states, s.stateErr
}

func terminalToolsFixture(t *testing.T) (*Service, *fleetDevs, *privacyHub, *terminalHistoryStore, context.Context) {
	t.Helper()
	s, d, f, _ := privacyService(t)
	st := &terminalHistoryStore{heldRestartStore: newHeldRestartStore(), states: map[string]db.NodeSession{}}
	s.setStore(func() Store { return st })
	f.mu.Lock()
	f.devices = []Device{{ID: "server", Kind: "link", Online: true, Reachable: true}}
	f.mu.Unlock()
	d.setSessions("server", []proto.Session{{MachineID: "server", SessionID: "terminal-one", Agent: "codex", PaneID: "pane-one", Status: proto.StatusIdle}})
	ctx := withLocalTerminal(t.Context(), "server", "terminal-one", strings.Repeat("a", 64))
	return s, d, f, st, ctx
}

func TestVerifiedLocalTerminalGetsAssistantToolsAndConnectors(t *testing.T) {
	s, _, _, _, ctx := terminalToolsFixture(t)
	if !s.localTerminalAllowed(ctx, "server", "terminal-one") {
		t.Fatal("verified ordinary terminal denied")
	}
	raw, _ := json.Marshal(map[string]any{"session_id": "terminal-one", "local_terminal": strings.Repeat("a", 64)})
	for _, method := range []string{"mcp.tools", "cli.tools"} {
		out, handled, err := s.NodeRequest(ctx, "server", method, raw)
		if err != nil || !handled {
			t.Fatalf("%s: %v", method, err)
		}
		tools := out.(map[string]any)["tools"].([]proto.Tool)
		for _, name := range []string{"todo_create", "schedule_followup", "schedule_routine", "notify_user", "ask_user", "kb_search", "task_plan", "agents_list", "agent_read", "lark_chats"} {
			if !slices.ContainsFunc(tools, func(p proto.Tool) bool { return p.Name == name }) {
				t.Errorf("%s missing %s", method, name)
			}
		}
	}
	raw, _ = json.Marshal(map[string]any{"session_id": "terminal-one", "local_terminal": strings.Repeat("a", 64), "name": "lark_chats", "args": map[string]any{}})
	out, _, err := s.NodeRequest(ctx, "server", "mcp.call", raw)
	if err != nil || out.(proto.ToolResult).IsError {
		t.Fatalf("connector direct call: %+v, %v", out, err)
	}
}

func TestHistoricalWorkerAndUnknownCallerCannotGainAssistantTools(t *testing.T) {
	for _, reason := range []string{"worker_released", "leader_done", "missing_history", "saved_dispatch", "pending_dispatch", "history_unavailable", "starting", "cross_machine", "missing_proof", "guest_row"} {
		t.Run(reason, func(t *testing.T) {
			s, d, _, st, ctx := terminalToolsFixture(t)
			switch reason {
			case "worker_released":
				now := time.Now()
				st.agents = []db.TodoAgentRow{{TodoID: "old", MachineID: "server", SessionID: "terminal-one", Source: sourceWorker, ReleasedAt: &now, DismissedAt: &now}}
			case "leader_done":
				st.agents = []db.TodoAgentRow{{TodoID: "done", MachineID: "server", SessionID: "terminal-one", Source: sourceLeader}}
			case "pending_dispatch":
				st.states["unbound"] = db.NodeSession{SupervisedTask: true, SupervisedPending: true}
			case "saved_dispatch":
				st.states["terminal-one"] = db.NodeSession{SupervisedTask: true}
			case "history_unavailable":
				st.stateErr = errors.New("history unavailable")
			case "missing_history":
				s.setStore(func() Store { return &memStore{} })
			case "starting":
				s.taskStarting.Add(1)
				defer s.taskStarting.Add(-1)
			case "cross_machine":
				ctx = withLocalTerminal(t.Context(), "other", "terminal-one", strings.Repeat("a", 64))
			case "missing_proof":
				ctx = t.Context()
			case "guest_row":
				d.setSessions("server", []proto.Session{{SessionID: "terminal-one", PaneID: "pane", IsSubagent: true}})
			}
			if s.localTerminalAllowed(ctx, "server", "terminal-one") {
				t.Fatal("unverified or supervised caller gained tools")
			}
		})
	}
}

func TestTerminalToolAccessKeepsPhoneConfirmation(t *testing.T) {
	s, _, f, _, ctx := terminalToolsFixture(t)
	f.mu.Lock()
	f.hello.Assistant.ToolConfirmation.FullAccessAutoApprove = true
	f.mu.Unlock()
	args := json.RawMessage(`{}`)
	proof := proto.SourcePermission{At: time.Now(), Session: "terminal-one", Generation: "process-1", Class: "bypass", Digest: proto.SourceCallDigest("todo_delete", args)}
	ctx = devicewire.WithSourcePermission(ctx, proof)
	ctx, end := withToolConfirmationCall(ctx, "server", "terminal-one", "todo_delete", args, false, OriginUser)
	defer end()
	if !s.localTerminalAllowed(ctx, "server", "terminal-one") {
		t.Fatal("fixture lost terminal tools")
	}
	ix := proto.Interaction{ID: "terminal-permission", MachineID: "server", SessionID: "terminal-one", Kind: proto.IxPermission, ToolName: "todo_delete", ExpiresAt: time.Now().Add(time.Minute)}
	if _, auto := s.fullAccessToolConfirmation(ctx, ix); auto {
		t.Fatal("new terminal bypassed phone permission")
	}
	// The existing card path is still entered rather than returning automatic approval.
	cardCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := s.ask(cardCtx, ix); done <- err }()
	waitFor(t, "terminal permission card", func() bool { return len(s.pendingInteractions()) > 0 || len(s.pendingQuestions()) > 0 })
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("permission card did not cancel")
	}
}

func terminalDeliveryFixture(t *testing.T) (*Service, *fleetDevs, *terminalHistoryStore, context.Context, func() []map[string]any, *bool) {
	t.Helper()
	s, d, _, st, ctx := terminalToolsFixture(t)
	var mu sync.Mutex
	var sends []map[string]any
	closed := false
	d.machines["server"].call = func(method string, raw json.RawMessage) (any, error) {
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		switch method {
		case assistantwire.DeviceTerminalInstance:
			if closed {
				return map[string]any{"instance": ""}, nil
			}
			row, ok := d.Session("server", "terminal-one")
			if !ok {
				return map[string]any{"instance": ""}, nil
			}
			return map[string]any{"instance": strings.Repeat("a", 64), "busy": row.Status == proto.StatusWorking}, nil
		case DeviceSessionSend:
			if closed {
				return nil, &rpc.Error{Code: "terminal_instance_unavailable", Message: "original closed", Data: json.RawMessage(`{"delivered":"none"}`)}
			}
			if p["session_id"] != "terminal-one" || p["terminal_instance"] != strings.Repeat("a", 64) {
				t.Errorf("wrong target: %v", p)
			}
			mu.Lock()
			sends = append(sends, p)
			mu.Unlock()
			return map[string]any{"ok": true}, nil
		case DeviceAssistantSend, DeviceSessionStart:
			t.Errorf("wrong dispatch method %s", method)
			return nil, errors.New("wrong method")
		case DeviceSessionGet:
			row, ok := d.Session("server", "terminal-one")
			return map[string]any{"ok": ok && !closed, "session": row}, nil
		case DeviceSessionsList:
			return map[string]any{"sessions": []proto.Session{}}, nil
		}
		return map[string]any{}, nil
	}
	return s, d, st, ctx, func() []map[string]any { mu.Lock(); defer mu.Unlock(); return slices.Clone(sends) }, &closed
}

func TestTerminalFollowupReturnsOnlyToOriginalSession(t *testing.T) {
	for _, phase := range []string{"idle", "busy", "closed"} {
		t.Run(phase, func(t *testing.T) {
			s, d, st, _, sent, closed := terminalDeliveryFixture(t)
			now := time.Now().UTC()
			task := Task{ID: "terminal-reminder", Title: "Reminder", Prompt: "Check the result", Repeat: repeatOnce, Enabled: true, MachineID: "server", SessionID: "terminal-one", TerminalInstance: strings.Repeat("a", 64)}
			setTasks(s, task)
			if phase == "busy" {
				d.setSessions("server", []proto.Session{{SessionID: "terminal-one", PaneID: "pane-one", Status: proto.StatusWorking}})
			}
			if phase == "closed" {
				*closed = true
				d.setSessions("server", nil)
			}
			result, err := s.runTerminalFollowup(t.Context(), task, ScheduleRun{Kind: task.kind(), RefID: task.ID, Status: runOK, At: now, Due: now}, now, now, false)
			if phase == "closed" {
				if err == nil {
					t.Fatal("closed instance reported success")
				}
				if len(sent()) != 0 {
					t.Fatal("closed instance received a message")
				}
				return
			}
			if err != nil || result.MachineID != "server" || result.SessionID != "terminal-one" {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			if phase == "idle" {
				if len(sent()) != 1 {
					t.Fatalf("idle sends=%d", len(sent()))
				}
				return
			}
			if len(sent()) != 0 || s.queuedFor("terminal-one") != 1 {
				t.Fatal("busy followup was not queued")
			}
			// The queue survives a manager restart and retains the original machine and instance.
			s2 := newServiceOn(t, newFakeHub().withMachine(), st)
			s2.devs = d
			s2.relays.mu.Lock()
			loaded := s2.relayLocked(t.Context())
			q := slices.Clone(s2.relays.st.Queue["terminal-one"])
			s2.relays.mu.Unlock()
			if !loaded || len(q) != 1 || q[0].TargetMachine != "server" || q[0].TerminalInstance != task.TerminalInstance {
				t.Fatalf("restored queue=%+v", q)
			}
			if _, _, err := s2.sendRelay(t.Context(), "other", "terminal-one", q[0]); err == nil {
				t.Fatal("queue crossed machines")
			}
			d.setSessions("server", []proto.Session{{SessionID: "terminal-one", PaneID: "pane-one", Status: proto.StatusIdle}})
			if _, _, err := s2.sendRelay(t.Context(), "server", "terminal-one", q[0]); err != nil {
				t.Fatal(err)
			}
			if len(sent()) != 1 {
				t.Fatal("restored followup did not return to original terminal")
			}
		})
	}
}

func TestTerminalAskUserAnswerNeverFallsBackToMain(t *testing.T) {
	for _, phase := range []string{"idle", "busy", "closed"} {
		t.Run(phase, func(t *testing.T) {
			s, d, _, ctx, sent, closed := terminalDeliveryFixture(t)
			_, err := s.toolAskUser(ctx, "server", "terminal-one", json.RawMessage(askLaterArgs))
			if err != nil {
				t.Fatal(err)
			}
			qs := s.pendingQuestions()
			if len(qs) != 1 {
				t.Fatal("question not raised")
			}
			ix := qs[0]
			if s.askTerminalInstance(ix.ID) != strings.Repeat("a", 64) {
				t.Fatal("async question did not retain its terminal instance")
			}
			if phase == "busy" {
				d.setSessions("server", []proto.Session{{SessionID: "terminal-one", PaneID: "pane-one", Status: proto.StatusWorking}})
			}
			if phase == "closed" {
				*closed = true
				d.setSessions("server", nil)
			}
			// Resolve through the real asynchronous answer path.
			_, err = s.Action(t.Context(), Action{Op: "answer", InteractionID: ix.ID, Answer: json.RawMessage(`{"answers":{"Merge the release PR now?":"Wait"}}`)})
			if err != nil {
				t.Fatal(err)
			}
			if phase == "idle" {
				if len(sent()) != 1 || !strings.Contains(sent()[0]["text"].(string), "Wait") {
					t.Fatalf("idle answer=%v", sent())
				}
				return
			}
			if len(sent()) != 0 || s.queuedFor("terminal-one") != 1 {
				t.Fatal("answer did not remain at its original target")
			}
			if phase == "closed" {
				return
			}
			s.relays.mu.Lock()
			q := slices.Clone(s.relays.st.Queue["terminal-one"])
			s.relays.mu.Unlock()
			d.setSessions("server", []proto.Session{{SessionID: "terminal-one", PaneID: "pane-one", Status: proto.StatusIdle}})
			if _, _, err := s.sendRelay(t.Context(), "server", "terminal-one", q[0]); err != nil {
				t.Fatal(err)
			}
			if len(sent()) != 1 {
				t.Fatal("busy answer did not return to original terminal")
			}
		})
	}
}

func TestTerminalDeliveryRejectsNodesWithoutInstanceCheck(t *testing.T) {
	s, d, _, _, ctx := terminalToolsFixture(t)
	sends := 0
	d.machines["server"].call = func(method string, _ json.RawMessage) (any, error) {
		if method == assistantwire.DeviceTerminalInstance {
			return nil, errors.New("unknown method")
		}
		if method == DeviceSessionSend || method == DeviceAssistantSend {
			sends++
		}
		return map[string]any{}, nil
	}
	if err := s.sendTerminal(ctx, "server", "terminal-one", strings.Repeat("a", 64), "reminder", "once", nil); err == nil || sends != 0 {
		t.Fatalf("older node received unsafe dispatch: sends=%d err=%v", sends, err)
	}
}

func TestOrdinaryTodoHistoryDoesNotImplySupervision(t *testing.T) {
	for _, formal := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary_todo", true: "historical_formal_task"}[formal], func(t *testing.T) {
			s, _, _, st, ctx := terminalToolsFixture(t)
			const id = "todo_0e1139f3974ded25"
			origin := ""
			if formal {
				origin = "supervisor-conversation"
			}
			st.todos[id] = db.TodoRow{ID: id, Title: "User terminal", Origin: origin}
			ended := time.Now()
			st.agents = []db.TodoAgentRow{{TodoID: id, MachineID: "server", SessionID: "terminal-one", Source: "manual", ReleasedAt: &ended}}
			if allowed := s.localTerminalAllowed(ctx, "server", "terminal-one"); allowed == formal {
				t.Fatalf("formal=%v allowed=%v", formal, allowed)
			}
		})
	}
}

func TestTaskStartMarksOnlyFormalSupervision(t *testing.T) {
	for _, formal := range []bool{false, true} {
		t.Run(map[bool]string{false: "ordinary_todo", true: "task_plan"}[formal], func(t *testing.T) {
			s, f := newTaskService(t)
			ctx := t.Context()
			origin := ""
			if formal {
				origin = "conv1"
			}
			todo, err := s.createTaskTodo(ctx, "User terminal", "Open agent", origin, "", "")
			if err != nil {
				t.Fatal(err)
			}
			observed := false
			f.nodes = map[string]nodeAnswer{DeviceSessionStart: func(_ string, raw json.RawMessage) (any, error) {
				var p struct {
					Supervised bool `json:"supervised_task"`
				}
				if err := json.Unmarshal(raw, &p); err != nil {
					t.Fatal(err)
				}
				observed = true
				if p.Supervised != formal {
					t.Errorf("ordinary/formal start conflated: got=%v want=%v", p.Supervised, formal)
				}
				return map[string]any{"session": proto.Session{MachineID: "box", SessionID: "new-terminal", Starting: true}}, nil
			}}
			if _, _, err = s.startTaskAgent(ctx, &PlanTask{TodoID: todo.ID, Machine: "box", Cwd: "/work"}, false); err != nil {
				t.Fatal(err)
			}
			if !observed {
				t.Fatal("start did not reach node")
			}
			for _, task := range []PlanTask{{TodoID: todo.ID, Parent: "leader-task"}, {TodoID: todo.ID, Role: roleLeader}} {
				marked, err := s.supervisedTaskStart(ctx, &task)
				if err != nil || !marked {
					t.Fatalf("formal source became ordinary: %v", err)
				}
			}
			if _, err := s.supervisedTaskStart(ctx, &PlanTask{TodoID: "missing"}); err == nil {
				t.Fatal("unknown source was allowed to launch")
			}
		})
	}
}
