package assistant

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/proto"
)

func TestNotificationsLogRecordsNotifyUserAndAcks(t *testing.T) {
	hub := newFakeHub()
	hub.sessions = map[string][]proto.Session{
		"mac": {{MachineID: "mac", SessionID: "chat-1", Title: "Release notes", Assistant: true}},
	}
	s := newTestService(t, hub)
	ctx := context.Background()

	// Record a notify_user tool call.
	res := s.Tool(ctx, ToolCall{
		Name:      "notify_user",
		Arguments: json.RawMessage(`{"title":"Build green","body":"Canary deployment finished"}`),
		MachineID: "mac",
		SessionID: "chat-1",
	})
	if res.IsError {
		t.Fatalf("notify_user failed: %+v", res)
	}

	// Extension tokens must be denied access.
	extReq := httptest.NewRequest(http.MethodGet, "/api/v1/assistant/notifications", nil)
	extReq.Header.Set(RoleHeader, roleExtension)
	extRec := httptest.NewRecorder()
	s.ServeHTTP(extRec, extReq)
	if extRec.Code != http.StatusForbidden {
		t.Fatalf("extension GET status = %d, want 403", extRec.Code)
	}

	// Full-access client reads the persisted notification.
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/notifications", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET notifications status = %d body=%s", rec.Code, rec.Body.String())
	}
	var list assistantwire.NotificationsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(list.Notifications) != 1 {
		t.Fatalf("got %d notifications, want 1: %+v", len(list.Notifications), list.Notifications)
	}
	got := list.Notifications[0]
	if got.Kind != assistantwire.NotificationKindNotifyUser || got.Title != "Build green" || got.Body != "Canary deployment finished" {
		t.Fatalf("unexpected notification: %+v", got)
	}
	if string(got.MachineID) != "mac" || string(got.SessionID) != "chat-1" || got.ConversationTitle != "Release notes" {
		t.Fatalf("unexpected link metadata: %+v", got)
	}
	if got.AckedAt != nil {
		t.Fatalf("new notification should start unhandled, got acked_at=%v", got.AckedAt)
	}

	// Acknowledge it (default handled=true), verify persistence across a fresh in-memory cache reload.
	ackRec := httptest.NewRecorder()
	s.ServeHTTP(ackRec, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/notifications/"+string(got.ID)+"/ack", nil))
	if ackRec.Code != http.StatusOK {
		t.Fatalf("POST ack status = %d body=%s", ackRec.Code, ackRec.Body.String())
	}
	var ackResp assistantwire.NotificationAckResponse
	if err := json.Unmarshal(ackRec.Body.Bytes(), &ackResp); err != nil {
		t.Fatalf("decode ack: %v", err)
	}
	if ackResp.Notification.AckedAt == nil {
		t.Fatal("expected acked_at to be set after ack")
	}

	// Clear in-memory cache to prove state is loaded from the persistent store.
	s.notifs.mu.Lock()
	s.notifs.loaded = false
	s.notifs.items = nil
	s.notifs.mu.Unlock()

	rec2 := httptest.NewRecorder()
	s.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/notifications", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("GET after reload status = %d", rec2.Code)
	}
	var list2 assistantwire.NotificationsResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &list2); err != nil {
		t.Fatalf("decode reloaded list: %v", err)
	}
	if len(list2.Notifications) != 1 || list2.Notifications[0].AckedAt == nil {
		t.Fatalf("persisted ack lost after reload: %+v", list2.Notifications)
	}

	// Reopen (handled=false) clears acked_at.
	unackRec := httptest.NewRecorder()
	s.ServeHTTP(unackRec, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/notifications/"+string(got.ID)+"/ack", strings.NewReader(`{"handled":false}`)))
	if unackRec.Code != http.StatusOK {
		t.Fatalf("POST unack status = %d body=%s", unackRec.Code, unackRec.Body.String())
	}
	var unackResp assistantwire.NotificationAckResponse
	if err := json.Unmarshal(unackRec.Body.Bytes(), &unackResp); err != nil {
		t.Fatalf("decode unack: %v", err)
	}
	if unackResp.Notification.AckedAt != nil {
		t.Fatalf("expected acked_at nil after handled=false, got %v", unackResp.Notification.AckedAt)
	}
}

func TestNotificationsLogMergesAndDeduplicatesScheduledRuns(t *testing.T) {
	hub := newFakeHub()
	s := newTestService(t, hub)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)

	sc, err := s.lockedSchedule(ctx)
	if err != nil {
		t.Fatalf("lockedSchedule: %v", err)
	}
	sc.tasks = []Task{
		{ID: "job-1", Title: "Morning digest", RunMachineID: "mac", RunSessionID: "sess-job-1"},
		{ID: "job-2", Title: "Nightly check", RunMachineID: "mac", RunSessionID: "sess-job-2"},
		{ID: "page-job", Title: "Dashboard refresh", PageID: "page-1", RunMachineID: "mac", RunSessionID: "sess-page"},
	}
	sc.runs = []ScheduleRun{
		// Covered by a recorded notify_user in the same session window: must not duplicate.
		{ID: "r1", Kind: "routine", RefID: "job-1", Title: "Morning digest", At: now.Add(-2 * time.Minute), Status: runOK, MachineID: "mac", SessionID: "sess-job-1"},
		// Standalone historical run: must appear as routine_push and be ackable via run:r2.
		{ID: "r2", Kind: "routine", RefID: "job-2", Title: "Nightly check", At: now.Add(-15 * time.Minute), Status: runFailed, Error: "upstream timeout", MachineID: "mac", SessionID: "sess-job-2"},
		// Dashboard routine run: never pushes, must be excluded.
		{ID: "r3", Kind: "routine", RefID: "page-job", Title: "Dashboard refresh", At: now.Add(-5 * time.Minute), Status: runOK, MachineID: "mac", SessionID: "sess-page"},
		// Owner-skipped run: must be excluded.
		{ID: "r4", Kind: "routine", RefID: "job-2", Title: "Nightly check", At: now.Add(-20 * time.Minute), Status: runSkipped, OwnerSkipped: true, MachineID: "mac", SessionID: "sess-job-2"},
	}
	sc.mu.Unlock()

	s.recordNotification(ctx, notificationEntry{
		id:        "ntf_morning",
		kind:      assistantwire.NotificationKindNotifyUser,
		source:    cardNotifyUser,
		title:     "Morning digest ready",
		body:      "3 items need review",
		at:        now.Add(-1 * time.Minute),
		machineID: "mac",
		sessionID: "sess-job-1",
	})

	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/notifications", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET notifications status = %d body=%s", rec.Code, rec.Body.String())
	}
	var list assistantwire.NotificationsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(list.Notifications) != 2 {
		t.Fatalf("got %d notifications, want 2 (deduped r1, excluded r3/r4): %+v", len(list.Notifications), list.Notifications)
	}
	if string(list.Notifications[0].ID) != "ntf_morning" || string(list.Notifications[0].TaskID) != "job-1" || list.Notifications[0].TaskTitle != "Morning digest" {
		t.Fatalf("first item should be newest notify_user enriched with task metadata: %+v", list.Notifications[0])
	}
	if string(list.Notifications[1].ID) != "run:r2" || list.Notifications[1].Kind != assistantwire.NotificationKindRoutinePush || list.Notifications[1].Body != "upstream timeout" {
		t.Fatalf("second item should be fallback run:r2: %+v", list.Notifications[1])
	}

	// Acking a fallback run notification persists and reflects on subsequent reads.
	ackRec := httptest.NewRecorder()
	s.ServeHTTP(ackRec, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/notifications/run:r2/ack", nil))
	if ackRec.Code != http.StatusOK {
		t.Fatalf("ack run:r2 status = %d body=%s", ackRec.Code, ackRec.Body.String())
	}
	rec2 := httptest.NewRecorder()
	s.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/notifications", nil))
	var list2 assistantwire.NotificationsResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &list2); err != nil {
		t.Fatalf("decode2: %v", err)
	}
	if string(list2.Notifications[1].ID) != "run:r2" || list2.Notifications[1].AckedAt == nil {
		t.Fatalf("expected run:r2 to stay acked: %+v", list2.Notifications[1])
	}
}
