package node

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"

	"github.com/nwverse/persona/server/internal/codexws"
	"github.com/nwverse/persona/server/internal/host"
	"github.com/nwverse/persona/server/internal/proto"
	"github.com/nwverse/persona/server/internal/screen"
)

// On Windows a prepared task has two subscribers: the Herdr TUI and the
// node. The model client lives in the shared daemon, not in either of them.
type workerTransport struct {
	turn                 codexws.Turn
	warned, pending      bool
	rebuilding, unloaded bool
	generation           uint64
}

func workerDaemonPID(spec proto.CodexServer) int {
	if runtime.GOOS != "windows" || spec.Home == "" || spec.Endpoint != codexControlEndpoint(spec.Home) {
		return 0
	}
	return workerProcessPID(spec.Home)
}

func workerProcessPID(home string) int {
	data, err := os.ReadFile(filepath.Join(home, "app-server-daemon", "daemon.pid"))
	var record struct{ PID int }
	if err != nil || json.Unmarshal(data, &record) != nil || record.PID <= 0 {
		return 0
	}
	argv, err := processArgv(record.PID)
	if err != nil || len(argv) < 4 || progName(argv[0]) != "codex" || argv[1] != "app-server" ||
		argv[2] != "--listen" || argv[3] != "unix://" || !slices.Contains(argv, "--managed-daemon") {
		return 0
	}
	return record.PID
}

func (n *Node) codexWorkerState(id string) (sessionState, bool) {
	if n.state == nil {
		return sessionState{}, false
	}
	st, ok := n.state.get(id)
	return st, ok && st.SupervisedTask && !st.ExternalResume && !st.RuntimeAssistant && !st.SegmentRetired &&
		st.Launcher != "" && st.Cwd != "" && host.ParsePane(st.Pane).Kind == host.HerdrCore
}

// Called in wire order under delivery, outside mu. No RPC from this reader.
// Only an observed unload during our own resume establishes a new client.
func (c *codexRemote) workerEvent(t remoteThread, method, turn, status, state string, params json.RawMessage) {
	w := t.transport
	switch method {
	case "thread/status/changed":
		if !w.rebuilding || state != "notLoaded" {
			return
		}
		w.unloaded = true
	case "turn/started":
		if turn == "" || turn == w.turn.TurnID {
			return
		}
		if _, ok := c.n.codexWorkerState(t.publicID); !ok {
			return
		}
		w.turn = codexws.Turn{Home: c.spec.Home, ThreadID: t.id, TurnID: turn, Started: time.Now(), PID: c.workerPID, Generation: w.generation}
		w.warned = false
	case "warning":
		var warning struct{ Message string }
		if t.turn == "" || t.turn != w.turn.TurnID || json.Unmarshal(params, &warning) != nil || !w.turn.IsFallbackWarning(t.id, warning.Message) {
			return
		}
		w.warned = true
	case "turn/completed":
		if turn == "" || turn != t.ended || turn != w.turn.TurnID || t.turn != "" {
			return
		}
		fallback := w.warned
		var err error
		if !fallback {
			fallback, err = codexws.Detect(w.turn)
		}
		if err == nil && (fallback || status == "completed") {
			w.pending = w.pending || fallback
			if c.n.codices.workerFallback.Record(w.turn, fallback) {
				go c.n.warnWorkerTransport(t.publicID)
			}
		}
		w.turn, w.warned = codexws.Turn{}, false
	}
	c.mu.Lock()
	if current, ok := c.threads[t.id]; ok {
		current.transport = w
		c.threads[t.id] = current
	}
	c.mu.Unlock()
}

func (n *Node) warnWorkerTransport(id string) {
	st, ok := n.codexWorkerState(id)
	if !ok || n.peer == nil || n.sessionBlocked(id, st.Cwd) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
	defer cancel()
	_ = n.peer.Call(ctx, "notify", map[string]any{
		"session_id": id, "level": "active", "title": "Codex 任务连接持续不稳定",
		"body": "重新连接后仍在使用备用连接，任务可以继续，流量可能增加。",
	}, nil)
}

func (c *codexRemote) workerIdle(t remoteThread) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	cur, ok := c.threads[t.id]
	if !ok || !c.ready || !cur.joined || cur.provisional || cur.revision != t.revision ||
		cur.turn != "" || cur.transport.turn.TurnID != "" || cur.startingPersonaTurn || cur.plan != nil || cur.parent != "" ||
		cur.status != proto.StatusDone && cur.status != proto.StatusIdle {
		return false
	}
	for _, a := range c.asks {
		if a.thread == t.id {
			return false
		}
	}
	for _, child := range c.threads {
		if child.parent == t.id && (child.turn != "" || child.status == proto.StatusWorking || child.status == proto.StatusBlocked) {
			return false
		}
	}
	return true
}

func (c *codexRemote) workerQuiescent(ctx context.Context, t remoteThread) bool {
	if !c.workerIdle(t) || c.n.cx.hasApproval(t.publicID) || c.n.cx.hasOutsideAsk(t.publicID) || c.n.cx.hasBlockingAsk(t.publicID, t.path) {
		return false
	}
	if count, _, err := observeUpdateBackground(ctx, c.wire, t.id); err != nil || count != 0 {
		return false
	}
	page, err := codexQueueList(ctx, c, t.id, "")
	if err != nil || page.Data == nil || len(page.Data) != 0 || page.NextCursor != "" {
		return false
	}
	var read struct{ Thread remoteThreadData }
	if c.wire.call(ctx, "thread/read", map[string]any{"threadId": t.id, "includeTurns": false}, &read) != nil {
		return false
	}
	d := read.Thread
	return d.ID == t.id && !d.Ephemeral && d.Status.Type == "idle" && len(d.Status.ActiveFlags) == 0 &&
		d.ParentThreadID == "" && codexRolloutExists(d.Path) && sameDir(d.Cwd, t.cwd) && c.workerIdle(t)
}

// reconnectWorker runs under the session input lock, never on answers,
// queue drains or the initial send. Once the TUI might have detached, keep
// delivery on this joined thread. Neither resume ever carries user input.
func (n *Node) reconnectWorker(ctx context.Context, id string) *codexRemote {
	if runtime.GOOS != "windows" || n.codices == nil {
		return nil
	}
	st, ok := n.codexWorkerState(id)
	if !ok || st.PendingSwitch != nil {
		return nil
	}
	c, t, err := n.codexOwnerCtx(ctx, id)
	if err != nil || c.workerPID == 0 {
		return nil
	}
	// Serialize with a just-finished turn's log lookup, but never hold
	// delivery while waiting for a response on the same connection.
	c.delivery.Lock()
	c.mu.Lock()
	t = c.threads[t.id]
	c.mu.Unlock()
	c.delivery.Unlock()
	if !t.transport.pending || t.transport.rebuilding || t.publicID != id || !sameDir(st.Cwd, t.cwd) ||
		!c.workerIdle(t) || n.pendingSwitch(id) != nil {
		return nil
	}
	if route, ok := sessionRouteFrom(ctx); ok && route.Kind != proto.SessionRouteAppServer &&
		(route.Kind != proto.SessionRouteTerminal || route.ID != terminalRouteID(st.Pane)) {
		return nil
	}
	a, ok := n.agent(id)
	if !ok || a.PaneID != st.Pane || a.Agent != "codex" || a.AgentStatus != proto.StatusDone && a.AgentStatus != proto.StatusIdle {
		return nil
	}
	h, ok := n.hosts.Get(host.HerdrCore).(*herdrCoreHost)
	if !ok || workerProcessPID(c.spec.Home) != c.workerPID {
		return nil
	}
	ref := host.ParsePane(st.Pane)
	check, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	if !c.workerQuiescent(check, t) {
		return nil
	}
	box, err := n.codexScreen(check, st.Pane)
	if err != nil || box.View != screen.CodexComposer || box.Working || box.Compacting || box.AsyncReady || box.Draft != "" || len(box.Queued) > 0 {
		return nil
	}
	term, err := h.get(check, ref.ID)
	if err != nil || term.State != "live" || term.Remote() || term.Foreground == nil || term.Pid <= 0 ||
		len(term.Argv) == 0 || progName(term.Argv[0]) != "pwsh" || !slices.Contains(term.Argv, "-NoExit") ||
		term.Status == nil || term.Status.App != "codex" || term.Status.State != "idle" && term.Status.State != "done" {
		return nil
	}
	argv, err := processArgv(term.Foreground.Pid)
	if err != nil || len(argv) < 5 || progName(argv[0]) != "codex" || argv[1] != "--remote" || argv[2] != c.spec.Endpoint ||
		!slices.Equal(slices.DeleteFunc(slices.Clone(argv[3:]), func(s string) bool { return s == "--no-alt-screen" }), []string{"resume", t.id}) {
		return nil
	}

	// Prepare the prompt-free reattach before releasing the terminal. The
	// original -NoExit PowerShell remains in this pane after Ctrl+D.
	dir, err := os.MkdirTemp(n.dir, "codex-start-")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "start.json")
	start := codexStartFile{Argv: argv, Dir: st.Cwd, Source: sourceSession(st.ModelSource, id), SourceHosts: sourceHostsFor(st.ModelSource)}
	body, err := json.Marshal(start)
	if err != nil || os.WriteFile(file, body, 0600) != nil {
		return nil
	}
	cmd := n.agentStartCommand(localInvocation(n.bin, powerShellQuote)+" codex-start "+powerShellQuote(file), powerShellQuote, windowsPowerShellPane)
	script, _, err := writeStartScriptContent(n.dir, cmd, "", windowsPowerShellPane)
	if err != nil {
		return nil
	}
	defer os.Remove(script)
	defer c.joins.lock(id)()
	last, err := h.get(check, ref.ID)
	if err != nil || last.Foreground == nil || last.Foreground.Pid != term.Foreground.Pid || last.Pid != term.Pid || last.Turn != term.Turn ||
		last.Status == nil || *last.Status != *term.Status || !c.workerIdle(t) || check.Err() != nil {
		return nil
	}
	// No interrupts, process kills or shared daemon restarts. Even a lost
	// key acknowledgement requires checking whether the shell returned.
	_ = h.SendKeys(check, ref, "ctrl+d")
	restore, done := context.WithTimeout(context.WithoutCancel(ctx), 12*time.Second)
	defer done()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		now, err := h.get(restore, ref.ID)
		if err == nil && now.Pid == term.Pid && now.Foreground != nil && now.Foreground.Pid == term.Pid && isShell(now.Foreground) {
			// Reserve time to restore the TUI even if the daemon stops replying.
			reload, stop := context.WithTimeout(restore, 5*time.Second)
			if c.workerQuiescent(reload, t) {
				c.reloadWorker(reload, t, st)
			}
			stop()
			if err := h.Run(restore, ref, localInvocation(script, powerShellQuote)); err == nil {
				for sleepCtx(restore, 50*time.Millisecond) {
					if _, err := os.Stat(file); os.IsNotExist(err) {
						break
					}
				}
			}
			break
		}
		if !sleepCtx(restore, 75*time.Millisecond) {
			break
		}
	}
	return c
}

// Codex 0.177 retains an unsubscribed thread in its idle cache. An explicit
// config (even empty) asks it to cold resume only if idle and subscriber-free.
// With another observer it can return the existing client instead.
func (c *codexRemote) reloadWorker(ctx context.Context, t remoteThread, st sessionState) {
	c.mu.Lock()
	cur := c.threads[t.id]
	if !c.ready || cur.revision != t.revision || cur.id != t.id || cur.turn != "" || cur.startingPersonaTurn {
		c.mu.Unlock()
		return
	}
	cur.transport.rebuilding = true
	cur.transport.unloaded = false
	cur.revision++
	c.threads[t.id] = cur
	c.mu.Unlock()
	params := map[string]any{"threadId": t.id}
	var unsub struct{ Status string }
	err := c.wire.call(ctx, "thread/unsubscribe", params, &unsub)
	reload := err == nil && unsub.Status == "unsubscribed"
	params["excludeTurns"] = true
	if reload {
		params["config"] = map[string]any{}
		if rules := codexKeptTaskInstructions(st); rules != "" {
			params["developerInstructions"] = rules
		}
	}
	var reply struct{ Thread remoteThreadData }
	err = c.wire.call(ctx, "thread/resume", params, &reply)
	if err != nil && reload {
		reload = false
		err = c.wire.call(ctx, "thread/resume", map[string]any{"threadId": t.id, "excludeTurns": true}, &reply)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cur = c.threads[t.id]
	cur.joined = err == nil && reply.Thread.ID == t.id
	if cur.joined && reload && cur.transport.unloaded {
		cur.transport.pending = false
		cur.transport.generation++
	}
	cur.transport.rebuilding = false
	cur.created = time.Now()
	cur.revision++
	c.threads[t.id] = cur
}
