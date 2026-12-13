//go:build !assistant_shard || assistant_inbox

package assistant

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	w "github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/connector"
	"github.com/nwverse/persona/server/internal/connectorwire"
)

func TestInboxAutoDraftRules(t *testing.T) {
	it := sampleAgentInboxItem(time.Now())
	it.Connector.Tags = append(it.Connector.Tags, connector.Tag{Key: "chat", Value: "team"}, connector.Tag{Key: "repo", Value: "org/repo"})
	c := &w.InboxAutoDraft{Enabled: true}
	if autoDraftMode(c, it) != "" {
		t.Fatal("without rules must stay manual")
	}
	for _, r := range []w.InboxDraftRule{
		{Source: it.Source, Tag: "repo", Value: "org/repo", Mode: "auto"},
		{Source: it.Source, Tag: "chat", Value: "team", Mode: "manual"},
		{Source: it.Source, Tag: "sender", Value: "user_alice", Mode: "auto"},
	} {
		c.Rules = append(c.Rules, r)
		if got := autoDraftMode(c, it); got != r.Mode {
			t.Fatalf("%v: %s", r, got)
		}
	}
	c.Enabled = false
	if autoDraftMode(c, it) != "" {
		t.Fatal("master switch must override rule")
	}
}

func TestInboxAutoDraftFlow(t *testing.T) {
	for _, scenario := range []string{"default", "manual", "simple", "replied", "complex"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			now := time.Now().UTC().Truncate(time.Second)
			it := sampleAgentInboxItem(now)
			it.ArrivedAt = now
			it.ArrivedOf, it.TriagedAt = it.Last, it.Last
			it.setResponseTier("agent_eligible")
			cfg := w.InboxConfig{}
			if scenario != "default" {
				mode := "auto"
				if scenario == "manual" {
					mode = "manual"
				}
				cfg.AutoDraft = &w.InboxAutoDraft{Enabled: true, DelaySeconds: 60, Since: now.Add(-time.Minute), Rules: []w.InboxDraftRule{{Source: it.Source, Tag: "sender", Value: "user_alice", Mode: mode}}}
			}
			svc, _, _, hub := newDraftAgentServiceHarness(t, "Alex", "en", cfg, "", it)
			if err := svc.inboxReady(ctx); err != nil {
				t.Fatal(err)
			}
			b := &svc.inbox
			defer b.autoDraftAlarm.Stop()
			svc.sweepAutoDrafts(ctx, cfg, now)
			b.mu.Lock()
			live := b.items[it.ID]
			live.Last = "m2"
			live.TriagedAt, live.ArrivedOf = "m2", "m2"
			live.UpdatedAt = now.Add(40 * time.Second)
			live.ArrivedAt = live.UpdatedAt
			live.Context += "\nAlice: Please investigate release logs as well."
			live.setResponseTier("agent_eligible")
			if scenario == "simple" {
				live.setResponseTier("direct_reply")
			}
			if scenario == "replied" {
				live.OwnerResponse = &connectorwire.OwnerResponse{Kind: connectorwire.OwnerResponseReply, Position: "m3"}
			}
			b.mu.Unlock()
			svc.sweepAutoDrafts(ctx, cfg, now.Add(65*time.Second))
			if len(hub.starts) != 0 || len(hub.notifications) != 0 {
				t.Fatal("second message must delay launch")
			}
			svc.sweepAutoDrafts(ctx, cfg, now.Add(105*time.Second))
			svc.sweepAutoDrafts(ctx, cfg, now.Add(110*time.Second))
			if scenario != "complex" {
				if len(hub.starts) != 0 || len(live.Handoffs) != 0 {
					t.Fatal("unexpected launch")
				}
				if scenario == "simple" {
					if len(hub.notifications) != 1 {
						t.Fatalf("want one notice, got %v", hub.notifications)
					}
				} else if len(hub.notifications) != 0 || live.AutoDraftOf != "" {
					t.Fatal("unexpected inbox change")
				}
				return
			}
			if len(hub.starts) != 1 || len(live.Handoffs) != 1 {
				t.Fatalf("starts=%d handoffs=%v offers=%v notifications=%v", len(hub.starts), live.Handoffs, itemOffers(live), hub.notifications)
			}
			text, _ := hub.starts[0].Params["text"].(string)
			for _, part := range []string{"Project Alpha", "investigate release logs", "NEVER send", "inbox_suggest"} {
				if !strings.Contains(text, part) {
					t.Fatalf("missing %s", part)
				}
			}
			sid := live.Handoffs[0].SessionID
			for _, name := range []string{"mail_send", "lark_send", "agent_start"} {
				if !svc.Tool(ctx, ToolCall{Name: name, Arguments: json.RawMessage("{}"), MachineID: "mac", SessionID: sid}).IsError {
					t.Fatalf("accepted %s", name)
				}
			}
			res := svc.Tool(ctx, ToolCall{Name: "inbox_suggest", Arguments: json.RawMessage(`{"item":"chatconn:item_alpha","kind":"reply","text":"Release checks are green."}`), MachineID: "mac", SessionID: sid})
			if res.IsError || live.Suggestion == nil || live.Suggestion.Text != "Release checks are green." || len(hub.replies) != 0 {
				t.Fatalf("review-only draft: %+v, sent=%v", res, hub.replies)
			}
			for _, n := range hub.notifications {
				if strings.HasPrefix(n.ID, "inbox-auto-agent-ready-") {
					return
				}
			}
			t.Fatalf("no ready push: %v", hub.notifications)
		})
	}
}
