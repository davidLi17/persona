package knowledge

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/knowledgeuihost"
)

type historyLoopProbe struct {
	Host
	on            bool
	reads, rounds int
}
type historyUIProbe struct{ knowledgeuihost.Layer }

func (p *historyLoopProbe) UI() knowledgeuihost.Layer { return historyUIProbe{} }
func (p *historyLoopProbe) Connected() bool           { p.rounds++; return false }
func (p *historyLoopProbe) Hello(context.Context) assistantwire.Hello {
	p.reads++
	return assistantwire.Hello{KB: &assistantwire.KBSettings{History: &assistantwire.KBHistory{Enabled: p.on}}}
}
func TestHistoryTenToggles(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		p := &historyLoopProbe{}
		c := New(p, Options{Dir: "unused"})
		go c.HistoryLoop(ctx)
		synctest.Wait()
		for i := 1; i <= 10; i++ {
			p.on = true
			c.HistorySettingsChanged()
			synctest.Wait()
			if p.rounds != 2*i-1 {
				t.Fatal(i, p.rounds)
			}
			time.Sleep(kbHistoryPoll)
			synctest.Wait()
			if p.rounds != 2*i {
				t.Fatal(i, p.rounds)
			}
			p.on = false
			c.HistorySettingsChanged()
			synctest.Wait()
			n := p.reads
			time.Sleep(3 * kbHistoryPoll)
			synctest.Wait()
			if p.reads != n || p.rounds != 2*i {
				t.Fatal("disabled history woke", i, p.reads, p.rounds)
			}
		}
	})
}
