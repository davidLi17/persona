package node

import (
	"context"
	"time"

	"github.com/nwverse/persona/server/internal/codexws"
	"github.com/nwverse/persona/server/internal/i18n"
)

// Protected by codexConn.mu. A fallback sticks to this app-server, even if
// background work keeps it alive for several more turns.
type assistantCodexWS struct {
	home            string
	pid             int
	started         time.Time
	lang            i18n.Lang
	warned, restart bool
}

func (w assistantCodexWS) turn(thread, turn string) codexws.Turn {
	return codexws.Turn{Home: w.home, ThreadID: thread, TurnID: turn, PID: w.pid, Started: w.started}
}

// Arm before turn/start: a short turn may complete before the reply is read.
// turn/steer never replaces the start time of the running turn.
func (c *codexConn) beginAssistantWSTurn(ctx context.Context) time.Time {
	p := c.p
	if p.agent != "codex" {
		return time.Now()
	}
	c.mu.Lock()
	pid, home := c.ws.pid, c.ws.home
	c.mu.Unlock()
	if pid == 0 && p.cmd != nil && p.cmd.Process != nil && p.attributable() {
		pid = assistantCodexPID(p.cmd.Process.Pid, c.key)
	}
	if home == "" {
		home = p.ownerOr(c.n).codexHomeOf(p.id)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ws.pid, c.ws.home = pid, home
	c.ws.started, c.ws.warned, c.ws.lang = time.Now(), false, i18n.From(ctx)
	return c.ws.started
}

func (c *codexConn) finishAssistantWSTurn(id string, completed bool) {
	c.mu.Lock()
	if c.ws.started.IsZero() || id == "" || id == c.endedTurnID || c.turnID != "" && id != c.turnID {
		c.mu.Unlock()
		return
	}
	t := c.ws.turn(c.threadID, id)
	fallback, lang := c.ws.warned, c.ws.lang
	c.ws.started = time.Time{}
	c.mu.Unlock()
	if !fallback {
		var err error
		fallback, err = codexws.Detect(t)
		if err != nil || !fallback && !completed {
			return
		}
	}
	if fallback {
		c.mu.Lock()
		c.ws.restart = true
		c.mu.Unlock()
	}
	n := c.p.ownerOr(c.n)
	// The public session ID also distinguishes equal raw thread IDs in different homes.
	t.ThreadID = c.p.id
	if n.assistantWS.Record(t, fallback) {
		go n.notifyAssistantCodexFallback(c.p.id, lang)
	}
}

// Use the device notification route directly. It never inserts a chat message.
func (n *Node) notifyAssistantCodexFallback(id string, lang i18n.Lang) {
	if n.peer == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
	defer cancel()
	err := n.peer.Call(ctx, "notify", map[string]string{
		"session_id": id, "level": "active",
		"title": i18n.T(lang, "node-codex-assistant.connection_title"),
		"body":  i18n.T(lang, "node-codex-assistant.connection_body"),
	}, nil)
	if err != nil {
		n.logf("assistant codex %s: transport notice: %v", short(id), err)
	}
}

// assistantLife serializes sends and compactions. Keep the old process registered
// until a second app-server has resumed the same thread. Neither receives user
// input here: the single deliver call in assistantSend owns that decision.
func (n *Node) reconnectAssistantCodex(ctx context.Context, old *assistantProc, execution modelExecution) *assistantProc {
	c := old.cx
	c.mu.Lock()
	ready := c.ws.restart && !c.closed && c.turnID == "" && len(c.asks) == 0
	thread, tier := c.threadID, c.serviceTier
	c.mu.Unlock()
	if !ready || !old.attributable() || ctx.Err() != nil {
		return old
	}
	// Reserve time for the ordinary send if the optional handshake stalls.
	budget := 15 * time.Second
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)/2)
	}
	attempt, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	old.refreshIdleCodexTasks(attempt, true)
	old.mu.Lock()
	revision := old.tasksRevision
	idle := !old.workingLocked() && !old.releaseCompaction && old.tasksEmptyLocked() && !old.taskStopPending && old.tasksCleaning == 0
	old.mu.Unlock()
	if !idle || attempt.Err() != nil {
		return old
	}
	done, err := n.reload.enter()
	if err != nil {
		return old
	}
	defer done()
	// The spare flag keeps the candidate out of n.procs until the atomic swap.
	next, err := n.spawnAssistantAppServerContext(attempt, "codex", old.id, old.cwd, old.launcher, true, true, "", execution)
	if err != nil {
		n.logf("assistant codex %s: reconnect failed, retaining current process", short(old.id))
		return old
	}
	next.cx.mu.Lock()
	sameThread, nextTier := next.cx.threadID == thread, next.cx.serviceTier
	next.cx.mu.Unlock()
	if !sameThread || next.id != old.id || tier != "" && tier != nextTier && next.cx.setSpeed(attempt, tier) != nil {
		next.stop()
		return old
	}
	n.mu.Lock()
	swap := attempt.Err() == nil && next.attributable() && !next.stopped.Load() &&
		n.detachAssistantForRestartLocked(old, &revision, false)
	if swap {
		n.procs[old.id] = next
	}
	n.mu.Unlock()
	if !swap {
		next.stop()
		return old
	}
	old.stop()
	return next
}
