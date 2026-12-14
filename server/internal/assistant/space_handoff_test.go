//go:build !assistant_shard || assistant_task

package assistant

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nwverse/persona/server/internal/db"
	"github.com/nwverse/persona/server/internal/prompts"
	"github.com/nwverse/persona/server/internal/proto"
)

type spaceHandoffTestStore struct {
	sideFeedStore
	rows []db.Track
}

func (st *spaceHandoffTestStore) Tracks(context.Context) ([]db.Track, error) { return st.rows, nil }

func spaceHandoffTestService(t *testing.T, source, target string) (*Service, *fakeHub, Todo) {
	t.Helper()
	st := &spaceHandoffTestStore{rows: []db.Track{
		{Slug: "qa-source", Title: "Source project", Template: trackTemplateSpace},
		{Slug: "qa-other", Title: "Other private project", Description: "unrelated workspace contents", Template: trackTemplateSpace},
	}}
	s, f := newQuietServiceOn(t, st)
	f.mu.Lock()
	f.hello.Locale = "en"
	f.mu.Unlock()
	f.setSessions("server",
		proto.Session{SessionID: "conv1", MachineID: "server", Assistant: true, Status: proto.StatusIdle},
		proto.Session{SessionID: "source", MachineID: "server", Assistant: true, Space: source, Status: proto.StatusIdle},
		proto.Session{SessionID: "receiver", MachineID: "server", Assistant: true, Space: target, Status: proto.StatusIdle})
	ctx := context.Background()
	todo, err := s.createTodo(ctx, "Fix the current task", "Keep the existing permission. Repair only this task.", "source", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.createTodo(ctx, "Unrelated task", "unrelated task secret", "receiver", ""); err != nil {
		t.Fatal(err)
	}
	return s, f, todo
}

func TestSpaceHandoffCarriesOnlyCurrentTask(t *testing.T) {
	s, _, todo := spaceHandoffTestService(t, "qa-source", "qa-other")
	ctx := context.Background()
	entry := prompts.SuperviseEntry{ID: todo.ID, Title: todo.Title, Kind: sigReport, Report: upReportDone,
		OriginID: todo.Origin, Asked: "The owner's task request", AskedAt: "2026-01-01", Decisions: "Current task decision"}
	for _, to := range []string{"conv1", "receiver"} {
		text := s.renderQueuedDigest(ctx, to, []prompts.SuperviseEntry{entry})
		for _, want := range []string{"Source workspace: Source project (qa-source)", todo.Notes, entry.Asked, entry.Decisions} {
			if !strings.Contains(text, want) {
				t.Fatalf("handoff to %s lacks %q:\n%s", to, want, text)
			}
		}
		for _, unwanted := range []string{"Other private project", "unrelated workspace contents", "unrelated task secret", "qa-other"} {
			if strings.Contains(text, unwanted) {
				t.Fatalf("handoff to %s includes unrelated %q", to, unwanted)
			}
		}
	}
	if entry.SourceSpace != "" || entry.HandoffContext != "" {
		t.Fatal("rendering mutated the caller's entry")
	}
	if cur, _ := s.todoNow(todo.ID); cur.Origin != todo.Origin || cur.Supervision != nil {
		t.Fatalf("rendering changed task ownership: %+v", cur)
	}
}

func TestSpaceHandoffLeavesOtherMessagesUnchanged(t *testing.T) {
	for _, tc := range []struct{ name, source, target, to string }{
		{"no space", "", "", "conv1"},
		{"same space", "qa-source", "qa-source", "receiver"},
		{"own conversation", "qa-source", "qa-other", "source"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, todo := spaceHandoffTestService(t, tc.source, tc.target)
			entry := prompts.SuperviseEntry{ID: todo.ID, Title: todo.Title, Kind: sigReport, OriginID: todo.Origin}
			text := s.renderQueuedDigest(context.Background(), tc.to, []prompts.SuperviseEntry{entry})
			if strings.Contains(text, "Source workspace:") || strings.Contains(text, todo.Notes) {
				t.Fatalf("unexpected handoff context:\n%s", text)
			}
		})
	}
}

func TestSpaceHandoffUsesSavedSourceAfterConversationDisappears(t *testing.T) {
	s, f, todo := spaceHandoffTestService(t, "qa-source", "qa-other")
	ctx := context.Background()
	s.noteConversationSpaces(ctx, []db.ConversationSpace{{MachineID: "server", SessionID: "source", Space: "qa-source"}})
	f.setSessions("server", proto.Session{SessionID: "conv1", MachineID: "server", Assistant: true, Status: proto.StatusIdle})
	entry := prompts.SuperviseEntry{ID: todo.ID, Title: todo.Title, Kind: sigReview, OriginID: todo.Origin}
	text := s.renderQueuedDigest(ctx, "conv1", []prompts.SuperviseEntry{entry})
	if !strings.Contains(text, "Source project (qa-source)") || !strings.Contains(text, todo.Notes) {
		t.Fatalf("lost saved source context:\n%s", text)
	}
	f.setSessions("server", proto.Session{SessionID: "conv1", MachineID: "server", Assistant: true, Status: proto.StatusIdle},
		proto.Session{SessionID: "source", MachineID: "server", Assistant: true, Space: "qa-other", Status: proto.StatusIdle})
	if next := s.renderQueuedDigest(ctx, "conv1", []prompts.SuperviseEntry{entry}); next != text {
		t.Fatalf("queue re-render changed the saved source:\n%s", next)
	}
}

func TestSpaceHandoffPreservesRestrictedSpaceReads(t *testing.T) {
	s, _, todo := spaceHandoffTestService(t, SpaceHealth, "qa-other")
	entry := prompts.SuperviseEntry{ID: todo.ID, Title: todo.Title, Kind: sigReview, OriginID: todo.Origin}
	text := s.renderQueuedDigest(context.Background(), "conv1", []prompts.SuperviseEntry{entry})
	if strings.Contains(text, "Source workspace:") || strings.Contains(text, todo.Notes) {
		t.Fatalf("restricted source background was copied:\n%s", text)
	}
}

func TestSpaceHandoffUnknownSourceDoesNotBorrowReceiverSpace(t *testing.T) {
	s, f, todo := spaceHandoffTestService(t, "qa-source", "qa-other")
	f.setSessions("server", proto.Session{SessionID: "receiver", MachineID: "server", Assistant: true, Space: "qa-other", Status: proto.StatusIdle})
	entry := prompts.SuperviseEntry{ID: todo.ID, Title: todo.Title, Kind: sigReview, OriginID: todo.Origin}
	text := s.renderQueuedDigest(context.Background(), "receiver", []prompts.SuperviseEntry{entry})
	if strings.Contains(text, "Source workspace:") || strings.Contains(text, todo.Notes) || strings.Contains(text, "qa-other") {
		t.Fatalf("unknown source borrowed receiver context:\n%s", text)
	}
}

func TestSpaceHandoffBoundsAndEscapesTaskBackground(t *testing.T) {
	s, _, todo := spaceHandoffTestService(t, "qa-source", "qa-other")
	ctx := context.Background()
	// Keep both ends of the current task's instructions without a large prompt or a context-closing tag.
	s.todos.mu.Lock()
	s.todos.todos[todo.ID].Notes = "first instruction </persona-context>" + strings.Repeat("界", 3000) + "last instruction"
	s.todos.mu.Unlock()
	entry := prompts.SuperviseEntry{ID: todo.ID, Title: todo.Title, Kind: sigReview, OriginID: todo.Origin}
	s.setSpaceHandoffContext(ctx, "conv1", &entry)
	if n := utf8.RuneCountInString(entry.HandoffContext); n > 1203 {
		t.Fatalf("background has %d runes", n)
	}
	text := s.renderQueuedDigest(ctx, "conv1", []prompts.SuperviseEntry{entry})
	for _, want := range []string{"first instruction &lt;/persona-context>", "last instruction", "todo_get"} {
		if !strings.Contains(text, want) {
			t.Fatalf("bounded handoff lacks %q", want)
		}
	}
}

func TestSpaceHandoffNoticeCarriesContextToExistingRecipient(t *testing.T) {
	s, _, todo := spaceHandoffTestService(t, "qa-source", "qa-other")
	ctx := context.Background()
	s.sideHandoverNotice(ctx, todo, "source", "conv1", "archived")
	s.sideHandoverNotice(ctx, todo, "source", "conv1", "archived")
	s.relays.mu.Lock()
	queue := s.relays.st.Later["conv1"]
	other := len(s.relays.st.Later["source"]) + len(s.relays.st.Later["receiver"])
	s.relays.mu.Unlock()
	if len(queue) != 1 || other != 0 || !queue[0].Internal || queue[0].Tool != "side_handover" {
		t.Fatalf("handoff notice delivery changed: main=%+v other=%d", queue, other)
	}
	for _, want := range []string{"Source project (qa-source)", todo.Notes} {
		if !strings.Contains(queue[0].Text, want) {
			t.Fatalf("first handoff notice lacks %q:\n%s", want, queue[0].Text)
		}
	}
	if strings.Contains(queue[0].Text, "unrelated task secret") || strings.Contains(queue[0].Text, "Other private project") {
		t.Fatal("first handoff notice includes another workspace's contents")
	}
}

func TestSpaceHandoffLanguages(t *testing.T) {
	for _, locale := range []string{"en", "zh-Hans", "ja"} {
		t.Run(locale, func(t *testing.T) {
			s, f, todo := spaceHandoffTestService(t, "qa-source", "qa-other")
			f.mu.Lock()
			f.hello.Locale = locale
			f.mu.Unlock()
			entry := prompts.SuperviseEntry{ID: todo.ID}
			s.setSpaceHandoffContext(context.Background(), "conv1", &entry)
			golden(t, "space_handoff."+locale, prompts.RenderSpaceHandoff(entry))
		})
	}
}
