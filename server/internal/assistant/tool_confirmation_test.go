package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	approvalops "github.com/nwverse/persona/server/internal/approval"
	"github.com/nwverse/persona/server/internal/devicewire"
	"github.com/nwverse/persona/server/internal/proto"
)

func TestToolConfirmationManagerFileOnly(t *testing.T) {
	file := filepath.Join(t.TempDir(), "manager.json")
	for _, tc := range []struct {
		body string
		want bool
	}{
		{`{}`, false},
		{`{"assistant":{"tool_confirmation":{}}}`, false},
		{`{"assistant":{"tool_confirmation":{"full_access_auto_approve":false}}}`, false},
		{`{"assistant":{"tool_confirmation":{"full_access_auto_approve":true}}}`, true},
	} {
		if err := os.WriteFile(file, []byte(tc.body), 0o600); err != nil {
			t.Fatal(err)
		}
		c, err := readOwnConfig(file)
		if err != nil {
			t.Fatal(err)
		}
		hub := Hello{}
		hub.Assistant.ToolConfirmation.FullAccessAutoApprove = true
		if got := c.over(hub).Assistant.ToolConfirmation.FullAccessAutoApprove; got != tc.want {
			t.Fatalf("%s: got %v, want %v", tc.body, got, tc.want)
		}
	}
}

func toolConfirmationFixture(t *testing.T) (*Service, *fakeHub) {
	t.Helper()
	f := newFakeHub().withMachine()
	f.devices = []Device{{ID: "server", Kind: "link", Online: true, Reachable: true}}
	f.hello.Assistant.ToolConfirmation.FullAccessAutoApprove = true
	f.setSessions("server", proto.Session{MachineID: "server", SessionID: "c1", Assistant: true})
	s := newTestService(t, f)
	s.originSet(t.Context(), "server", "c1", OriginUser, "", "")
	return s, f
}

func toolConfirmationContext(t *testing.T, tool string, args json.RawMessage) context.Context {
	t.Helper()
	proof := proto.SourcePermission{At: time.Now(), Session: "c1", Generation: "process-1", Class: "bypass", Digest: proto.SourceCallDigest(tool, args)}
	ctx := devicewire.WithSourcePermission(t.Context(), proof)
	ctx, end := withToolConfirmationCall(ctx, "server", "c1", tool, args, true, OriginUser)
	t.Cleanup(end)
	return ctx
}

func TestToolConfirmationRequiresLocalOwnerProvenance(t *testing.T) {
	t.Run("local_owner", func(t *testing.T) {
		s, f := toolConfirmationFixture(t)
		f.mu.Lock()
		f.devices[0].Kind = "local"
		f.mu.Unlock()
		ctx := toolConfirmationContext(t, "todo_delete", json.RawMessage(`{}`))
		ix := proto.Interaction{MachineID: "server", SessionID: "c1", Kind: proto.IxPermission, ToolName: "todo_delete"}
		if _, ok := s.fullAccessToolConfirmation(ctx, ix); !ok {
			t.Fatal("attested local owner was not auto approved")
		}
	})
	for _, origin := range []string{OriginUser, OriginTask, OriginInbox, OriginChannel, OriginSpawned, OriginAside} {
		t.Run(origin, func(t *testing.T) {
			s, _ := toolConfirmationFixture(t)
			s.originSet(t.Context(), "server", "c1", origin, "", "")
			ctx := toolConfirmationContext(t, "todo_delete", json.RawMessage(`{"id":"todo_example"}`))
			ix := proto.Interaction{MachineID: "server", SessionID: "c1", Kind: proto.IxPermission, ToolName: "todo_delete"}
			if _, ok := s.fullAccessToolConfirmation(ctx, ix); ok != (origin == OriginUser) {
				t.Fatalf("origin %q: auto approval = %v", origin, ok)
			}
		})
	}
	for _, reason := range []string{"ssh_node", "space", "guest", "missing_origin", "backfill", "remote_runtime_without_proof", "prompting", "scheduled", "off"} {
		t.Run(reason, func(t *testing.T) {
			s, f := toolConfirmationFixture(t)
			ctx := toolConfirmationContext(t, "todo_complete", json.RawMessage(`{}`))
			switch reason {
			case "ssh_node":
				f.mu.Lock()
				f.devices[0].Kind = "ssh"
				f.mu.Unlock()
			case "space":
				f.setSessions("server", proto.Session{MachineID: "server", SessionID: "c1", Assistant: true, Space: "shared"})
			case "guest":
				if err := s.guestSet(t.Context(), "server", "c1", []string{"mail_send"}); err != nil {
					t.Fatal(err)
				}
			case "missing_origin", "backfill":
				s.origins.mu.Lock()
				if reason == "missing_origin" {
					delete(s.origins.m, "c1")
				} else {
					s.origins.m["c1"].By = originByBackfill
				}
				s.origins.mu.Unlock()
			case "remote_runtime_without_proof":
				var end func()
				ctx, end = withToolConfirmationCall(t.Context(), "server", "c1", "todo_complete", json.RawMessage(`{}`), true, OriginUser)
				defer end()
			case "prompting":
				proof := proto.SourcePermission{At: time.Now(), Session: "c1", Generation: "p1", Class: "prompting", Digest: proto.SourceCallDigest("todo_complete", json.RawMessage(`{}`))}
				var end func()
				ctx, end = withToolConfirmationCall(devicewire.WithSourcePermission(t.Context(), proof), "server", "c1", "todo_complete", json.RawMessage(`{}`), true, OriginUser)
				defer end()
			case "scheduled":
				setTasks(s, Task{ID: "routine_example", RunSessionID: "c1"})
			case "off":
				f.setHello(func(h *Hello) { h.Assistant.ToolConfirmation.FullAccessAutoApprove = false })
			}
			ix := proto.Interaction{MachineID: "server", SessionID: "c1", Kind: proto.IxPermission, ToolName: "todo_complete"}
			if _, ok := s.fullAccessToolConfirmation(ctx, ix); ok {
				t.Fatal("missing or excluded source was auto approved")
			}
		})
	}
}

func TestToolConfirmationPreparedCallbacksAndAsk(t *testing.T) {
	s, _ := toolConfirmationFixture(t)
	for _, tool := range []string{"persona_settings", "schedule_routine", "schedule_followup", "mail_send", "message_send"} {
		t.Run(tool, func(t *testing.T) {
			ctx := toolConfirmationContext(t, tool, json.RawMessage(`{}`))
			ix := proto.Interaction{ID: "ix_test_" + tool, MachineID: "server", SessionID: "c1", Kind: proto.IxPermission, ToolName: tool, ExpiresAt: time.Now().Add(time.Minute), DefaultSender: "bot"}
			calls := 0
			out, err := s.waitPreparedCard(ctx, ix, approvalops.Operation{Apply: func(_ context.Context, r proto.Resolution) (string, error) {
				calls++
				if !r.UserAllowed() || !r.Remembered || r.SelectedSender != ix.DefaultSender {
					t.Fatalf("incorrect automatic resolution: %+v", r)
				}
				return "operation completed", nil
			}})
			if err != nil || calls != 1 || out.Text != "operation completed" || out.Clarifying {
				t.Fatalf("callback: calls=%d, out=%+v, err=%v", calls, out, err)
			}
			_, err = s.waitPreparedCard(ctx, ix, approvalops.Operation{Apply: func(context.Context, proto.Resolution) (string, error) {
				return "", approvalops.ErrNotApplied
			}})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, tool := range []string{"todo_delete", "todo_complete"} {
		ctx := toolConfirmationContext(t, tool, json.RawMessage(`{}`))
		ix := proto.Interaction{MachineID: "server", SessionID: "c1", Kind: proto.IxPermission, ToolName: tool}
		r, err := s.ask(ctx, ix)
		if err != nil || !r.UserAllowed() {
			t.Fatalf("ask %s: %+v, %v", tool, r, err)
		}
	}
	ctx := toolConfirmationContext(t, "mail_send", json.RawMessage(`{}`))
	r, err := s.AskCard(ctx, proto.Interaction{MachineID: "server", SessionID: "c1", Kind: proto.IxPermission, ToolName: "mail_send"})
	if err != nil || !r.UserAllowed() {
		t.Fatalf("extension ask: %+v, %v", r, err)
	}
	if len(s.pendingQuestions()) != 0 || len(s.pendingInteractions()) != 0 {
		t.Fatal("automatic permission published a card")
	}
}

func TestToolConfirmationSettingsMCPWrite(t *testing.T) {
	s, _ := toolConfirmationFixture(t)
	args := json.RawMessage(`{"action":"set","key":"assistant.notes","value":"Keep the existing customizations."}`)
	proof := proto.SourcePermission{At: time.Now(), Session: "c1", Generation: "p1", Class: "bypass", Digest: proto.SourceCallDigest("persona_settings", args)}
	ctx, cancel := context.WithTimeout(devicewire.WithSourcePermission(t.Context(), proof), 3*time.Second)
	defer cancel()
	out := s.mcpCallWithOrigin(ctx, "server", "c1", "persona_settings", args, true, OriginUser)
	if out.IsError || s.notes(t.Context()) != "Keep the existing customizations." || len(s.pendingQuestions()) != 0 {
		t.Fatalf("settings write: %+v, notes=%q", out, s.notes(t.Context()))
	}
	// A stale operation still returns the existing execution result rather than reporting success.
	cardCtx := toolConfirmationContext(t, "persona_settings", args)
	stale, err := s.waitPreparedCard(cardCtx, proto.Interaction{MachineID: "server", SessionID: "c1", Kind: proto.IxPermission, ToolName: "persona_settings"}, approvalops.Operation{Apply: func(context.Context, proto.Resolution) (string, error) {
		return "", approvalops.ErrStale
	}})
	if err != nil || !strings.Contains(stale.Text, "Nothing was applied") {
		t.Fatalf("stale callback result: %+v, %v", stale, err)
	}
	failed := errors.New("execution failed")
	_, err = s.waitPreparedCard(cardCtx, proto.Interaction{MachineID: "server", SessionID: "c1", Kind: proto.IxPermission, ToolName: "persona_settings"}, approvalops.Operation{Apply: func(context.Context, proto.Resolution) (string, error) {
		return "", failed
	}})
	if !errors.Is(err, failed) {
		t.Fatalf("callback error was lost: %v", err)
	}
}

func TestToolConfirmationMainPreparedSettings(t *testing.T) {
	ft := newFleetTest(t)
	s := ft.s
	ft.f.hello.Assistant.ToolConfirmation.FullAccessAutoApprove = true
	ft.f.hello.Assistant.MachineID = "mac"
	ft.f.devices = []Device{{ID: "mac", Kind: "link", Online: true, Reachable: true}}
	machine, _ := s.fleetMachine("mac")
	ft.sessions("mac", proto.Session{MachineID: "mac", SessionID: "c1", Cwd: machine.assistantCwd(), Assistant: true})
	s.originSet(t.Context(), "mac", "c1", OriginUser, "", "")
	if _, err := s.updateSettings(t.Context(), func(v *Settings) error { v.Main = "c1"; return nil }); err != nil {
		t.Fatal(err)
	}
	s.origins.mu.Lock()
	s.origins.m["c1"].By = originByBackfill
	s.origins.mu.Unlock()
	args := json.RawMessage(`{"action":"set","key":"assistant.supervision_batch_minutes","value":1}`)
	proof := testSourcePermission("c1", "persona_settings", args, "bypass")
	raw, _ := json.Marshal(map[string]any{"name": "persona_settings", "session_id": "c1", "assistant": true, "args": args, "source_permission": proof})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	result, handled, err := s.NodeRequest(ctx, "mac", "mcp.call", raw)
	if err != nil || !handled {
		t.Fatalf("main settings call: %v, %v", handled, err)
	}
	out, ok := result.(proto.ToolResult)
	if !ok || out.IsError || s.settings(t.Context()).SupervisionBatchMinutes == nil || *s.settings(t.Context()).SupervisionBatchMinutes != 1 {
		t.Fatalf("main prepared setting was not applied: %+v", result)
	}
	if len(s.pendingQuestions()) != 0 || len(s.pendingInteractions()) != 0 {
		t.Fatal("main settings call published a card")
	}
	for _, origin := range []string{OriginUser, OriginTask, OriginExtension} {
		s.originSet(t.Context(), "mac", "source-check", origin, "", "")
		if got, known := s.managerOriginDecision(t.Context(), "mac", "source-check", "", false); !known || got != origin {
			t.Fatalf("source %q collapsed to ordinary provenance: %q, %v", origin, got, known)
		}
	}
}
