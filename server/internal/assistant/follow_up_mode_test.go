package assistant

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/devicewire"
	"github.com/nwverse/persona/server/internal/proto"
)

func TestFollowUpModeSettings(t *testing.T) {
	s, _ := newReversibleSettingService(t, false)
	ctx := t.Context()
	if got := s.view(ctx, false).FollowUpMode; got != "legacy" {
		t.Fatal(got)
	}
	w, view := permissionSettingsRequest(t, s, "PUT", "/api/v1/assistant", "assistant", "full", `{"follow_up_mode":"queue"}`)
	if w.Code != 200 || view.FollowUpMode != "queue" {
		t.Fatal(w.Code, w.Body)
	}
	done := make(chan proto.ToolResult, 1)
	go func() { done <- callReversibleSetting(ctx, s, "assistant.follow_up_mode", `"steer"`) }()
	card, ok := awaitCard(s)
	if !ok {
		t.Fatal("missing settings confirmation")
	}
	if _, err := s.Action(ctx, Action{Op: "answer", InteractionID: card.ID, Answer: []byte(`{"allow":true}`)}); err != nil {
		t.Fatal(err)
	}
	if r := <-done; r.IsError || s.view(ctx, false).FollowUpMode != "steer" {
		t.Fatal(r)
	}
}

func TestFollowUpModeFullAccess(t *testing.T) {
	s, _ := toolConfirmationFixture(t)
	args := json.RawMessage(`{"action":"set","key":"assistant.follow_up_mode","value":"queue"}`)
	proof := testSourcePermission("c1", "persona_settings", args, "bypass")
	ctx, cancel := context.WithTimeout(devicewire.WithSourcePermission(t.Context(), proof), 3*time.Second)
	defer cancel()
	out := s.mcpCallWithOrigin(ctx, "server", "c1", "persona_settings", args, true, OriginUser)
	if out.IsError || s.view(ctx, false).FollowUpMode != "queue" || len(s.pendingQuestions()) != 0 || len(s.pendingInteractions()) != 0 {
		t.Fatalf("full access setting: %+v", out)
	}
}
