package node

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/host"
	"github.com/nwverse/persona/server/internal/proto"
)

const workerWarning = "Falling back from WebSockets to HTTPS transport."

type workerSocketTest struct {
	n        *Node
	c        *codexRemote
	f        *remoteFixture
	hc       *fakeHC
	id, pane string
	notices  chan string
}

func newWorkerSocketTest(t *testing.T, fault string) *workerSocketTest {
	t.Helper()
	n := remoteTestNode(t)
	home := t.TempDir()
	hc := nativeFakeHC(t)
	h := hcHost(hc)
	h.listProcs = func(context.Context) (map[int]proc, error) {
		return map[int]proc{51: {cmd: "codex.exe", ppid: 50}}, nil
	}
	n.hosts = host.NewRegistry(h)
	n.eng.name = proto.EngineHerdrCore
	n.bin = filepath.Join(n.dir, "personad.exe")
	if err := os.MkdirAll(n.dir, 0700); err != nil {
		t.Fatal(err)
	}
	notices := make(chan string, 8)
	peer, closePeer := fakeRuntimePeer(t, func(method string, params json.RawMessage) (any, error) {
		if method == "notify" {
			var p map[string]string
			_ = json.Unmarshal(params, &p)
			notices <- p["session_id"]
		}
		return map[string]bool{"sent": true}, nil
	})
	t.Cleanup(closePeer)
	n.peer = peer
	path := writeCodexAppRollout(t, home, remoteRaw, "codex_cli_rs", home)
	f, c := connectRemoteFixture(t, n, home, "worker", remoteRaw, remoteOther)
	id := n.registerCodex(home, remoteRaw, path)
	pane := host.PaneRef{Kind: host.HerdrCore, ID: "t7"}.String()
	n.state.put(id, sessionState{SupervisedTask: true, Launcher: "codex", Cwd: home, Pane: pane, TaskID: "task", WorkspaceID: "space", Model: "test-model", ModelEffort: "high", AppMode: proto.ModeBypass, TaskInstructionChannel: "codex", TaskInstructions: "task rules"})
	n.mu.Lock()
	n.agents[id] = host.Agent{PaneID: pane, Agent: "codex", AgentStatus: proto.StatusDone}
	n.mu.Unlock()
	client := hcTerminal("t7", "codex", "done", 50, "personad.exe", home, "space", "tab", "")
	client["argv"] = []string{"pwsh.exe", "-NoExit", "-File", "start.ps1"}
	hc.setTerminals(client)
	hc.setScreen("t7", cxReady)
	hc.handle("terminal.keys", func(p map[string]any) any {
		if p["terminal"] != "t7" || str(p["keys"].([]any)[0]) != "ctrl+d" {
			t.Errorf("unexpected keys: %v", p)
		}
		shell := hcTerminal("t7", "", "", 49, "pwsh.exe", home, "space", "tab", "")
		shell["pid"] = 49
		hc.setTerminals(shell)
		return map[string]any{}
	})
	argv := []string{"codex.exe", "--remote", c.spec.Endpoint, "resume", remoteRaw}
	hc.handle("terminal.send", func(p map[string]any) any {
		if p["terminal"] != "t7" || !strings.Contains(str(p["text"]), "agent-start-") {
			t.Errorf("unexpected command: %v", p)
		}
		files, _ := filepath.Glob(filepath.Join(n.dir, "codex-start-*", "start.json"))
		if len(files) != 1 {
			t.Errorf("start files %v", files)
			return nil
		}
		data, err := claimCodexStartFile(files[0])
		var start codexStartFile
		if err != nil || json.Unmarshal(data, &start) != nil || start.Prompt != "" || start.Dir != home || !slices.Equal(start.Argv, argv) {
			t.Errorf("invalid reattach: %v %s", err, data)
		}
		hc.setTerminals(client)
		return map[string]any{}
	})
	original := processArgv
	t.Cleanup(func() { processArgv = original })
	processArgv = func(pid int) ([]string, error) {
		switch pid {
		case 51:
			if fault == "other-client" {
				return []string{"codex.exe", "--remote", c.spec.Endpoint, "resume", remoteOther}, nil
			}
			return argv, nil
		case 42:
			return []string{"codex.exe", "app-server", "--listen", "unix://", "--managed-daemon"}, nil
		}
		return nil, os.ErrNotExist
	}
	dir := mkdir(t, filepath.Join(home, "app-server-daemon"))
	if err := os.WriteFile(filepath.Join(dir, "daemon.pid"), []byte(`{"pid":42}`), 0600); err != nil {
		t.Fatal(err)
	}
	spec := proto.CodexServer{Home: home, Endpoint: codexControlEndpoint(home)}
	if workerDaemonPID(spec) != 42 || workerDaemonPID(c.spec) != 0 {
		t.Fatal("daemon identity")
	}
	c.mu.Lock()
	c.workerPID = 42 // the test WebSocket stands in for the local control socket
	th := c.threads[remoteRaw]
	th.path = path
	th.joined = true
	c.threads[remoteRaw] = th
	c.mu.Unlock()
	f.mu.Lock()
	f.response = func(method string, p map[string]any) (any, bool) {
		if p["threadId"] != remoteRaw {
			return nil, false
		}
		switch method {
		case "thread/queue/add":
			return map[string]any{"queuedSubmission": map[string]string{"id": "queue-1"}}, true
		case "thread/read":
			status := "idle"
			if fault == "running" {
				status = "active"
			}
			return map[string]any{"thread": map[string]any{"id": remoteRaw, "cwd": home, "path": path, "status": map[string]any{"type": status}}}, true
		case "thread/queue/list":
			if fault == "queued" {
				return map[string]any{"data": []any{map[string]string{"id": "existing"}}}, true
			}
			return map[string]any{"data": []any{}}, true
		case "thread/backgroundTerminals/list":
			if fault == "background" {
				return map[string]any{"data": []any{map[string]string{"processId": "tool"}}}, true
			}
		case "thread/unsubscribe":
			return map[string]string{"status": "unsubscribed"}, true
		case "thread/resume":
			if p["config"] != nil {
				if fault == "reject" {
					return &codexError{Code: -32602, Message: "refused"}, true
				}
				if fault != "subscribed" {
					for _, status := range []string{"notLoaded", "idle"} {
						f.push(map[string]any{"method": "thread/status/changed", "params": map[string]any{"threadId": remoteRaw, "status": map[string]string{"type": status}}})
					}
				}
				if fault == "wrong-thread" {
					return map[string]any{"thread": map[string]string{"id": remoteOther}}, true
				}
			}
		}
		return nil, false
	}
	f.mu.Unlock()
	return &workerSocketTest{n, c, f, hc, id, pane, notices}
}

func (x *workerSocketTest) event(method, turn, msg string) {
	x.c.message(codexMessage{Method: method, Params: rawJSON(map[string]any{"threadId": remoteRaw, "message": msg, "turn": map[string]string{"id": turn, "status": "completed"}})})
}
func (x *workerSocketTest) fallback(turn string) {
	x.event("turn/started", turn, "")
	x.event("warning", "", workerWarning)
	x.event("turn/completed", turn, "")
}
func (x *workerSocketTest) state() workerTransport {
	x.c.mu.Lock()
	defer x.c.mu.Unlock()
	return x.c.threads[remoteRaw].transport
}

func TestWorkerTransportHerdrFollowup(t *testing.T) {
	x := newWorkerSocketTest(t, "")
	x.fallback("initial")
	if !x.state().pending || len(x.notices) != 0 || len(x.hc.trace("terminal.keys")) != 0 || x.f.count("thread/unsubscribe") != 0 {
		t.Fatal("first fallback must only mark")
	}
	ctx := withSessionRoute(t.Context(), proto.SessionRouteRef{Kind: proto.SessionRouteTerminal, ID: terminalRouteID(x.pane)})
	for i, turn := range []string{"turn-1", "turn-2"} {
		if err := x.n.send(ctx, x.id, "next "+turn, nil, sendOpts{}); err != nil {
			t.Fatal(err)
		}
		resumes, starts := x.f.sent("thread/resume"), x.f.sent("turn/start")
		if len(resumes) != i+1 || len(starts) != i+1 || resumes[i]["threadId"] != remoteRaw || resumes[i]["config"] == nil || resumes[i]["input"] != nil || resumes[i]["developerInstructions"] != "task rules" || inputText(starts[i]) != "next "+turn || starts[i]["threadId"] != remoteRaw {
			t.Fatalf("resume %v start %v transport %+v", resumes, starts, x.state())
		}
		if x.state().pending || x.state().generation != uint64(i+1) {
			t.Fatalf("client not replaced: %+v", x.state())
		}
		x.fallback(turn)
		if i == 0 {
			select {
			case id := <-x.notices:
				if id != x.id {
					t.Fatal(id)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("no persistent warning")
			}
		}
	}
	st, _ := x.n.state.get(x.id)
	if st.TaskID != "task" || st.WorkspaceID != "space" || st.Pane != x.pane || st.Model != "test-model" || st.ModelEffort != "high" || st.AppMode != proto.ModeBypass {
		t.Fatalf("changed state %+v", st)
	}
	if len(x.hc.trace("terminal.keys")) != 2 || len(x.hc.trace("terminal.send")) != 2 || len(x.hc.trace("terminal.kill")) != 0 || x.f.count("turn/interrupt") != 0 || x.f.count("thread/start") != 0 || x.f.count("turn/steer") != 0 {
		t.Fatal("unexpected lifecycle")
	}
	select {
	case <-x.notices:
		t.Fatal("duplicate warning")
	case <-time.After(50 * time.Millisecond):
	}
}

func TestWorkerTransportGenerationNeedsSameThread(t *testing.T) {
	for _, fault := range []string{"success", "reject", "subscribed", "wrong-thread"} {
		t.Run(fault, func(t *testing.T) {
			x := newWorkerSocketTest(t, fault)
			x.fallback("initial")
			if err := x.n.send(t.Context(), x.id, "follow up", nil, sendOpts{}); err != nil {
				t.Fatal(err)
			}
			if starts := x.f.sent("turn/start"); len(starts) != 1 || starts[0]["threadId"] != remoteRaw || inputText(starts[0]) != "follow up" {
				t.Fatalf("delivery %+v", starts)
			}
			x.event("turn/started", "turn-1", "")
			want := uint64(0)
			if fault == "success" {
				want = 1
			}
			turn := x.state().turn
			if turn.PID != 42 || turn.ThreadID != remoteRaw || turn.Generation != want {
				t.Fatalf("worker turn %+v, want daemon PID 42 and generation %d", turn, want)
			}
			x.c.mu.Lock()
			other := x.c.threads[remoteOther].transport
			x.c.mu.Unlock()
			if other.generation != 0 || other.pending {
				t.Fatalf("another thread changed: %+v", other)
			}
		})
	}
}

func TestWorkerTransportInitialTurnAndBusyQueue(t *testing.T) {
	x := newWorkerSocketTest(t, "")
	// startCodex delivers a prepared thread's first input with sendCodex.
	if err := x.n.sendCodex(t.Context(), x.id, "initial", nil); err != nil {
		t.Fatal(err)
	}
	x.event("turn/started", "turn-1", "")
	x.event("warning", "", "prewarm timeout")
	x.event("item/completed", "", workerWarning)
	if x.state().warned {
		t.Fatal("non-fallback event marked")
	}
	x.event("warning", "", workerWarning)
	if !x.state().warned || x.state().pending {
		t.Fatal("acted before completion")
	}
	ctx := withSessionRoute(t.Context(), proto.SessionRouteRef{Kind: proto.SessionRouteTerminal, ID: terminalRouteID(x.pane)})
	ctx, queued := withSendQueued(ctx)
	if err := x.n.send(ctx, x.id, "busy followup", nil, sendOpts{}); err != nil || !*queued {
		t.Fatalf("queue: %v %v", *queued, err)
	}
	x.event("turn/completed", "turn-1", "")
	if !x.state().pending || x.f.count("turn/start") != 1 || x.f.count("thread/queue/add") != 1 || x.f.count("thread/unsubscribe") != 0 || len(x.hc.trace("terminal.keys")) != 0 {
		t.Fatal("busy turn disturbed")
	}
}

func TestWorkerTransportDefersUnsafeOrUnconfirmed(t *testing.T) {
	for _, fault := range []string{"working", "approval", "queued", "background", "running", "draft", "other-client", "ordinary", "subscribed", "reject"} {
		t.Run(fault, func(t *testing.T) {
			x := newWorkerSocketTest(t, fault)
			if fault == "ordinary" {
				x.n.state.update(x.id, func(st *sessionState) bool { st.ExternalResume = true; return true })
			}
			x.fallback("initial")
			switch fault {
			case "working":
				x.event("turn/started", "busy", "")
			case "approval":
				x.c.mu.Lock()
				x.c.asks["ask"] = &remoteAsk{thread: remoteRaw, cancel: func() {}}
				x.c.mu.Unlock()
			case "draft":
				x.hc.setScreen("t7", strings.ReplaceAll(cxReady, "Ask Codex to do anything", "draft"))
			}
			if fault == "reject" || fault == "subscribed" {
				if err := x.n.send(t.Context(), x.id, "once", nil, sendOpts{}); err != nil {
					t.Fatal(err)
				}
				if x.f.count("thread/unsubscribe") != 1 || x.f.count("turn/start") != 1 || !x.state().pending || x.state().generation != 0 {
					t.Fatalf("unconfirmed %+v", x.state())
				}
				return
			}
			if x.n.reconnectWorker(t.Context(), x.id) != nil || len(x.hc.trace("terminal.keys", "terminal.send", "terminal.kill")) > 0 || x.f.count("thread/unsubscribe") != 0 {
				t.Fatal("unsafe handoff")
			}
			if fault == "ordinary" && x.state().pending {
				t.Fatal("foreign task marked")
			}
		})
	}
}
