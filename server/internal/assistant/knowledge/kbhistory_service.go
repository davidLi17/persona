package knowledge

import (
	"context"
	"errors"
	"time"

	"github.com/nwverse/persona/server/internal/assistant/periodic"
)

// kbHistoryPoll is how often the import's loop looks for something to run (the module's kbhistory.Poll).
const kbHistoryPoll = time.Minute

// kbHistoryShared is the import's part of the Service: what the loop is woken by. The import itself is the
// knowledge-history module's (knowledge_ui.go).
type kbHistoryShared struct {
	wake, changed periodic.Signal
}

// ---- the Service's side ----

func (c *Component) kbHistoryInit() {
	c.kb.history.wake = make(periodic.Signal, 1)
	c.kb.history.changed = make(periodic.Signal, 1)
}

// HistoryWake has the loop look again now (a plan was approved, STOP removed).
func (c *Component) HistoryWake() {
	c.kb.history.wake.Notify()
}

func (c *Component) HistorySettingsChanged() { c.kb.history.changed.Notify() }

// HistoryLoop runs the import while ctx lasts, looking every minute (at once when woken). Without the knowledge-history
// module there is no import and it returns at once.
func (c *Component) HistoryLoop(ctx context.Context) {
	if c.kb.dir == "" || c.host.UI() == nil {
		return
	}
	periodic.Run(ctx, kbHistoryPoll, c.kb.history.changed, c.kb.history.wake, func() bool {
		set := c.Settings(ctx)
		return set != nil && !set.Off && !set.ReadOnly && set.History.On()
	}, func(time.Time) { c.guarded(ctx, func() { c.kbHistoryRound(ctx) }) })
}

// kbHistoryRound runs what is runnable now, if anything: only while connected, not a mesh member's standby, the
// knowledge base writable and kb.history enabled.
func (c *Component) kbHistoryRound(ctx context.Context) {
	if !c.Connected() || c.host.Hello(ctx).Assistant.Standby || !c.Writable(ctx) {
		return
	}
	if set := c.Settings(ctx); set == nil || !set.History.On() {
		return
	}
	e, err := c.Get(ctx)
	if err != nil || e.Store.ReadOnly() {
		return
	}
	if err := c.host.UI().RunOnce(ctx, e.Store.Dir); err != nil && !errors.Is(err, context.Canceled) {
		c.host.Logf("kb history: %v", err)
	}
}
