//go:build !assistant_shard || assistant_conversation

package assistant

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
)

const editFixtureQuote = "请把那条 3D 决定的理由里手感改成首版"
const editFixtureReason = "首版的配色需要调整"

func ownerToolFixture(t *testing.T) (*Service, *fakeHub, OwnerDecision) {
	t.Helper()
	f := newFakeHub().withMachine()
	devices := newFleetDevs()
	devices.add("server", "Server")
	s := newServiceOnOpts(t, f, newFleetMem(), Options{Devices: devices})
	machine, ok := s.fleetMachine("server")
	if !ok {
		t.Fatal("missing test device")
	}
	var sessions []proto.Session
	for _, id := range []string{"main1", "side1", "ord1", "inbox1", "health1"} {
		row := proto.Session{SessionID: id, MachineID: "server", Cwd: machine.assistantCwd(), Assistant: true, Status: proto.StatusIdle}
		if id == "health1" {
			row.Space = SpaceHealth
		}
		sessions = append(sessions, row)
	}
	devices.setSessions("server", sessions)
	f.setSessions("server", sessions...)
	setSettings(t, s, func(v *Settings) { v.MachineID, v.Main = "server", "main1" })
	s.originSet(t.Context(), "server", "side1", OriginAside, "main1", "")
	s.originSet(t.Context(), "server", "inbox1", OriginInbox, "inbox", "")
	catalog, status, syncWiki := ownerWikiCatalog, ownerWikiStatus, syncOwnerWiki
	ownerWikiCatalog, ownerWikiStatus, syncOwnerWiki = nil, nil, nil
	t.Cleanup(func() {
		s.tasks.outcomeRuns.Wait()
		ownerWikiCatalog, ownerWikiStatus, syncOwnerWiki = catalog, status, syncWiki
	})
	f.judge = `{"changes":[]}`
	d := OwnerDecision{ID: "od_example", Topic: "model_color", Kind: "decision", Scope: "personal", Choice: "3D 模型先试色",
		Quote: "做模型先试色，手感的配色需要调整", Reason: "手感的配色需要调整", Condition: "渲染前", Alternative: "改用灰模", ReviewWhen: "换材质后",
		Conversation: "main1", MessageID: "original", At: time.Now().UTC().Add(-time.Hour)}
	if err := s.store().PutSetting(t.Context(), ownerDecisionsKey, []OwnerDecision{d}); err != nil {
		t.Fatal(err)
	}
	return s, f, d
}

func ownerToolCall(t *testing.T, s *Service, session, name string, args any) proto.ToolResult {
	t.Helper()
	return privacyRequest(t, s, "server", "mcp.call", map[string]any{"session_id": session, "assistant": true, "name": name, "args": args}).(proto.ToolResult)
}

func ownerToolPatch(id, quote, reason string) map[string]any {
	return map[string]any{"id": id, "owner_quote": quote, "patch": map[string]string{"reason": reason}}
}

func TestOwnerDecisionToolPanelAndEdit(t *testing.T) {
	for _, session := range []string{"main1", "side1"} {
		t.Run(session, func(t *testing.T) {
			s, _, base := ownerToolFixture(t)
			ctx := t.Context()
			catalog := privacyRequest(t, s, "server", "cli.tools", map[string]any{"session_id": session, "assistant": true}).(map[string]any)["tools"].([]proto.Tool)
			resident := privacyTools(t, s, "server", session, true)
			for _, name := range []string{ownerDecisionsQuery, ownerDecisionEdit} {
				if !toolListed(catalog, name) || !toolListed(s.ToolsFor(ctx, "server", session), name) || slices.Contains(resident, name) {
					t.Fatalf("incorrect on-demand discovery of %s", name)
				}
			}
			check := func(q map[string]string, want OwnerDecision) {
				t.Helper()
				res := ownerToolCall(t, s, session, ownerDecisionsQuery, q)
				var out struct{ Items []OwnerDecisionView }
				if res.IsError || json.Unmarshal([]byte(toolText(res)), &out) != nil || len(out.Items) != 1 || out.Items[0] != want.view() {
					t.Fatalf("query: %s", toolText(res))
				}
				panel := serveAs(s, roleFull, http.MethodGet, panelPath, "")
				var rows struct{ Items []improvement }
				if panel.Code != 200 || json.Unmarshal(panel.Body.Bytes(), &rows) != nil || len(rows.Items) != 1 ||
					rows.Items[0].ID != want.ID || rows.Items[0].Reason != want.Reason || rows.Items[0].Quote != base.Quote {
					t.Fatalf("panel: %s", panel.Body)
				}
			}
			check(map[string]string{"query": "3d"}, base)
			sendDecision(t, s, session, "correction", editFixtureQuote, true, "")
			args := ownerToolPatch(base.ID, editFixtureQuote, editFixtureReason)
			res := ownerToolCall(t, s, session, ownerDecisionEdit, args)
			var reply struct {
				Item    OwnerDecisionView
				Changes map[string]map[string]string
			}
			if res.IsError || json.Unmarshal([]byte(toolText(res)), &reply) != nil || len(reply.Changes) != 1 ||
				reply.Changes["reason"]["from"] != base.Reason || reply.Changes["reason"]["to"] != editFixtureReason {
				t.Fatalf("edit: %s", toolText(res))
			}
			got := onlyOwnerDecision(t, s)
			if reply.Item != got.view() || got.ID == base.ID || got.ReplacesID != base.ID || got.Choice != base.Choice || got.Reason != editFixtureReason ||
				got.Condition != base.Condition || got.Alternative != base.Alternative || got.ReviewWhen != base.ReviewWhen ||
				got.Quote != base.Quote || got.MessageID != base.MessageID || got.Correction != editFixtureQuote ||
				got.CorrectionMessageID != "correction" || got.CorrectionConversation != session {
				t.Fatalf("unexpected revision: %+v", got)
			}
			check(map[string]string{"id": got.ID}, got)
			if res := ownerToolCall(t, s, session, ownerDecisionEdit, args); res.IsError || !strings.Contains(toolText(res), `"changes":{}`) {
				t.Fatalf("repeat: %s", toolText(res))
			}
			const clear = "清空试色的理由"
			sendDecision(t, s, session, "clear", clear, true, "")
			if res := ownerToolCall(t, s, session, ownerDecisionEdit, ownerToolPatch(base.ID, clear, "")); !res.IsError || !strings.Contains(toolText(res), "re-read") {
				t.Fatalf("stale edit: %s", toolText(res))
			}
			if res := ownerToolCall(t, s, session, ownerDecisionEdit, ownerToolPatch(got.ID, clear, "")); res.IsError || onlyOwnerDecision(t, s).Reason != "" {
				t.Fatalf("clear: %s", toolText(res))
			}
			history, err := s.ownerHistory(ctx)
			if err != nil || len(history) != 3 || history[0] != base {
				t.Fatalf("history: %+v %v", history, err)
			}
		})
	}
}

func TestOwnerDecisionToolSourceAndAccess(t *testing.T) {
	s, _, base := ownerToolFixture(t)
	ctx := t.Context()
	args := ownerToolPatch(base.ID, editFixtureQuote, editFixtureReason)
	refuse := func(id string, p any) {
		t.Helper()
		if res := ownerToolCall(t, s, id, ownerDecisionEdit, p); !res.IsError {
			t.Fatalf("accepted %s: %s", id, toolText(res))
		}
	}
	sendDecision(t, s, "main1", "relay", editFixtureQuote, false, "")
	sendDecision(t, s, "main1", "forward", editFixtureQuote, true, "share")
	refuse("main1", args)
	sendDecision(t, s, "side1", "side", editFixtureQuote, true, "")
	refuse("main1", args)
	refuse("side1", ownerToolPatch(base.ID, "手感改成首版", editFixtureReason))
	spoof := ownerToolPatch(base.ID, editFixtureQuote, editFixtureReason)
	spoof["panel"] = true
	refuse("side1", spoof)
	spoof = ownerToolPatch(base.ID, editFixtureQuote, editFixtureReason)
	spoof["patch"].(map[string]string)["project"] = "different"
	refuse("side1", spoof)
	sendDecision(t, s, "side1", "share", editFixtureQuote, true, "share")
	refuse("side1", args)
	sendDecision(t, s, "side1", "again", editFixtureQuote, true, "")
	sendDecision(t, s, "side1", "later", "先别动了", true, "")
	refuse("side1", args)
	if err := s.guestSet(ctx, "server", "main1", nil); err != nil {
		t.Fatal(err)
	}
	for _, caller := range []struct {
		machine, id string
		assistant   bool
	}{
		{"server", "main1", true}, {"server", "side1", true}, {"server", "inbox1", true}, {"server", "ord1", true},
		{"server", "health1", true}, {"other", "main1", true}, {"server", "main1", false},
	} {
		for _, name := range []string{ownerDecisionsQuery, ownerDecisionEdit} {
			if toolListed(s.sessionMCPTools(ctx, caller.machine, caller.id, caller.assistant, false), name) ||
				!s.mcpCall(ctx, caller.machine, caller.id, name, json.RawMessage(`{}`), caller.assistant).IsError {
				t.Fatalf("exposed %s to %+v", name, caller)
			}
		}
	}
	if got := onlyOwnerDecision(t, s); got != base {
		t.Fatalf("unauthorized edit: %+v", got)
	}
}

func TestOwnerDecisionToolAutomaticExtraction(t *testing.T) {
	for _, first := range []string{"tool", "extraction"} {
		t.Run(first, func(t *testing.T) {
			s, f, d := ownerToolFixture(t)
			// Exercise the real extraction queue and settings transaction. Only
			// the model transport is a fixture, with a deliberately late answer.
			entered := make(chan struct{})
			if first == "tool" {
				f.judgeDelay = 500 * time.Millisecond
			}
			f.judgeBy = func(_ string) string {
				close(entered)
				reason := editFixtureReason
				if first == "tool" {
					reason = "过时的理由"
				}
				raw, _ := json.Marshal(map[string]any{"changes": []ownerChange{{
					Source: "owner", Safe: true, Durable: true, Evidence: editFixtureQuote, Kind: d.Kind, Topic: d.Topic, Scope: d.Scope,
					Relation: "replace", ReplacesID: d.ID, Choice: d.Choice, Condition: d.Condition, Alternative: d.Alternative, ReviewWhen: d.ReviewWhen,
					Reason: reason, Score: new(80), ScoreReason: "便于下次试色",
				}}})
				return string(raw)
			}
			sendDecision(t, s, "main1", "fix", editFixtureQuote, true, "")
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("missing extraction")
			}
			if first == "extraction" {
				s.tasks.outcomeRuns.Wait()
				if got := onlyOwnerDecision(t, s); got.ID == d.ID || got.MessageID != "fix" {
					t.Fatalf("missing automatic edit: %+v", got)
				}
			}
			res := ownerToolCall(t, s, "main1", ownerDecisionEdit, ownerToolPatch(d.ID, editFixtureQuote, editFixtureReason))
			s.tasks.outcomeRuns.Wait()
			history, err := s.ownerHistory(t.Context())
			got := onlyOwnerDecision(t, s)
			if res.IsError || err != nil || len(history) != 2 || got.Reason != editFixtureReason || got.ReplacesID != d.ID ||
				first == "tool" && got.CorrectionMessageID != "fix" {
				t.Fatalf("racing result: %s history: %+v err: %v", toolText(res), history, err)
			}
		})
	}
}
