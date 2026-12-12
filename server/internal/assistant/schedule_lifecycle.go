package assistant

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/prompts"
	"github.com/nwverse/persona/server/internal/proto"
	"github.com/nwverse/persona/server/internal/transcript"
)

// Keep the existing status for old managers and retry
// decisions. Only the phase records a confirmed successful execution.
func recordedPhase(r ScheduleRun, status string) assistantwire.ScheduleRunPhase {
	switch {
	case status == runSkipped:
		return assistantwire.ScheduleSkipped
	case status == runUnknown || r.DeliveryUnknown || r.Phase == assistantwire.ScheduleUnconfirmed:
		return assistantwire.ScheduleUnconfirmed
	case status == runFailed:
		return assistantwire.ScheduleFailed
	default:
		return r.Phase
	}
}

// A stale CAS writer must not reopen a confirmed result or a watch that
// already expired. The same rule applies to the row and its task summary.
func phaseOvertaken(base, target, fresh assistantwire.ScheduleRunPhase) bool {
	if fresh == base || fresh == "" || target == fresh {
		return false
	}
	return !fresh.Unresolved() || fresh == assistantwire.ScheduleUnconfirmed && target == assistantwire.ScheduleRunning
}

// Run history is newest first. Never feed an old reader a receipt as a green
// check, or an unfamiliar status it would draw as a failure. The complete list
// is necessary only while a row cannot be represented in the old vocabulary.
func historyResponse(runs []ScheduleRun) map[string]any {
	final := make([]ScheduleRun, 0, len(runs))
	for i := range runs {
		runs[i].Of = time.Time{}
		if !runs[i].Phase.Unresolved() && !runs[i].DeliveryUnknown {
			final = append(final, runs[i])
		}
	}
	body := map[string]any{"runs": final}
	if len(final) != len(runs) {
		body["run_states"] = runs
	}
	return body
}

// The direct Run now and non-dispatch retry paths also need a restartable
// observation. This record is born claimed with its run ID, never sendable.
func (c *Service) keepRunWatch(t Task, run ScheduleRun, m Device, d *scheduledDispatchTracker) {
	w := newScheduledDispatchWait(t, run.Due, run.Of, run.At)
	w.ID, w.Claim = "watch_"+run.ID, randomHex(16)
	w.Dispatch.setWatching(run, m.Name, t.promptRunID, t.quietOK, t.stateRunKey, t.StateNote.revision())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.persistScheduledDispatches(ctx, []delayedWait{w}); err != nil {
		c.logf("save scheduled watch %s: %v", run.ID, err)
		return
	}
	d.waitID, d.token = w.ID, w.Claim
}

// Only the exact injected input can settle an attempt. A later message or
// another scheduled turn in this same conversation is not that input.
func runInput(items []proto.Item) string {
	if len(items) == 0 {
		return ""
	}
	it := items[0]
	if it.Role != "user" || it.Kind != proto.KindText || it.Queued || it.From != "" || it.ClientMsgID != "" {
		return ""
	}
	src := prompts.ItemSource(it)
	if src == nil || (src.Kind != proto.SourcePatrol && src.Kind != proto.SourceFollowup) {
		return ""
	}
	for _, next := range items[1:] {
		if next.Role == "user" && (next.Kind == proto.KindText || next.Kind == proto.KindImage && next.ToolUseID == "") {
			return ""
		}
	}
	return src.ScheduleRunID
}

// A recurring prompt also carries its unique state key. Some older nodes
// return a source without a run ID even when the prompt kept that key.
func matchesRun(items []proto.Item, r ScheduleRun, key string) bool {
	if id := runInput(items); id != "" {
		return id == r.ID
	}
	if key == "" || len(items) == 0 || items[0].Queued || items[0].From != "" || items[0].ClientMsgID != "" {
		return false
	}
	src := prompts.ItemSource(items[0])
	return src != nil && src.ScheduleRunID == "" && runKeyIn(items[0]) == key && currentTaskStateRun(items, key)
}

func (c *Service) runSucceeded(ctx context.Context, run ScheduleRun, s proto.Session, key string) bool {
	items, ok := c.lastTurnItems(ctx, run.MachineID, run.SessionID)
	return ok && scheduledTurnError(s) == "" && turnAPIError(items) == "" && matchesRun(items, run, key) && closedRun(s, items) &&
		runOutput(items) && c.stillEnded(ctx, run.MachineID, run.SessionID, items)
}

func (c *Service) markRunWorking(ctx context.Context, run ScheduleRun, key string) bool {
	items, read := c.lastTurnItems(ctx, run.MachineID, run.SessionID)
	if !read || !matchesRun(items, run, key) {
		return false
	}
	sc, err := c.lockedSchedule(ctx)
	if err != nil {
		return false
	}
	i := slices.IndexFunc(sc.runs, func(r ScheduleRun) bool { return r.ID == run.ID })
	if i < 0 || sc.runs[i].Phase != assistantwire.ScheduleAccepted {
		sc.mu.Unlock()
		return false
	}
	sc.runs[i].Phase = assistantwire.ScheduleRunning
	if j := sc.indexLocked(run.RefID); j >= 0 && sc.tasks[j].StatusRun.Equal(run.Of) && sc.tasks[j].LastPhase == assistantwire.ScheduleAccepted {
		sc.tasks[j].LastPhase = assistantwire.ScheduleRunning
	}
	if err := c.saveRunStateLocked(sc); err != nil {
		c.logf("save scheduled execution %s: %v", run.ID, err)
	}
	sc.mu.Unlock()
	c.snapshotOld()
	c.broadcastSchedule()
	return true
}

func (c *Service) saveRunStateLocked(sc *schedule) error {
	// The production store can publish a run and its task summary together.
	if cas, ok := c.store().(settingBatchRevisionCAS); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return c.saveTasksAndRunsCASLocked(ctx, sc, cas, sc.tasks, nil, true)
	}
	err := c.saveLocked(sc, sc.tasks)
	if c.store() != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if e := c.saveRunsLocked(ctx, sc); e != nil && err == nil {
			err = e
		}
	}
	return err
}

// A watch may return for an input request, a stop or a short idle period.
// Require a closed turn and actual output, and never count a report file,
// narration, or the mere absence of an API error as success.
func closedRun(s proto.Session, items []proto.Item) bool {
	if s.Status == proto.StatusOffline || s.Status == proto.StatusInterrupted || s.State == proto.StateNeedsYou ||
		s.BackgroundWorking || backgroundRunning(s) || s.AwaitsReply || s.Starting || s.Status == proto.StatusWorking || s.State == proto.StateWorking || len(s.Queued) > 0 {
		return false
	}
	if _, key := latestRunPrompt(items); key != "" && runBackground(items, key) > 0 {
		return false
	}
	if key, _ := transcript.LastTurnEndForSession(s, items); key == "" {
		return false
	}
	for _, it := range items {
		if it.Kind == proto.KindNotice && it.Text == transcript.InterruptedNotice {
			return false
		}
	}
	return true
}

func runOutput(items []proto.Item) bool {
	return slices.ContainsFunc(items, func(it proto.Item) bool {
		return it.Role == "assistant" && !it.Narration && (it.Kind == proto.KindToolUse || it.Kind == proto.KindImage ||
			it.Kind == proto.KindText && strings.TrimSpace(it.Text) != "")
	})
}

// reconcileRun is driven by turn-end events, including an end first seen on
// reconnect. There is no timer and no dispatch, retry, grant or draft replay.
func (c *Service) reconcileRun(ctx context.Context, machine, sid string) {
	sc := &c.sched
	sc.mu.Lock()
	candidates := make([]ScheduleRun, 0)
	for _, r := range sc.runs {
		if r.Phase != assistantwire.ScheduleUnconfirmed || r.ID == "" || sid == "" || machine == "" {
			continue
		}
		if r.DeliveryUnknown {
			// A recovered provider retry still refers to the earlier failed
			// attempt. Its transcript cannot confirm that the retry ran.
			if r.SessionID != "" {
				continue
			}
			r.MachineID, r.SessionID = r.OriginMachineID, r.OriginSessionID
		}
		if r.MachineID == machine && r.SessionID == sid {
			candidates = append(candidates, r)
		}
	}
	sc.mu.Unlock()
	if len(candidates) == 0 {
		return
	}
	s, ok := c.ownSession(ctx, machine, sid)
	if !ok {
		return
	}
	items, read := c.lastTurnItems(ctx, machine, sid)
	if !read || !closedRun(s, items) {
		return
	}
	id := runInput(items)
	for _, r := range candidates {
		if r.ID != id {
			continue
		}
		text := scheduledTurnError(s)
		if text == "" {
			text = turnAPIError(items)
		}
		if !c.stillEnded(ctx, machine, sid, items) {
			return
		}
		r.DeliveryUnknown = false // the exact injected prompt and its end prove delivery
		switch {
		case text != "":
			r.Phase = assistantwire.ScheduleFailed
			c.updateRun(r, runFailed, clip(oneLine(text), 300), true)
		case runOutput(items):
			r.Phase = assistantwire.ScheduleSucceeded
			c.updateRun(r, runOK, "", true)
		}
		return
	}
}

func schedulePhaseText(phase assistantwire.ScheduleRunPhase, status string) string {
	if phase != "" {
		return string(phase)
	}
	if status == runFailed || status == runSkipped {
		return status
	}
	return runUnknown
}
