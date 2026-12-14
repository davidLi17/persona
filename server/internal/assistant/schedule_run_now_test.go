package assistant

import (
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/prompts"
)

func TestRoutineRunNowDuringScheduledTurn(t *testing.T) {
	s, f, _ := scheduleStorageFixture(t)
	if _, err := runNow(t, s, "once"); err != nil {
		t.Fatal(err)
	}
	_, before := scheduleState(s)
	if _, err := s.runTaskNow(t.Context(), "once", time.Now()); !errors.Is(err, errTaskBusy) {
		t.Fatalf("manual run while the timed run is active: %v", err)
	}
	if _, after := scheduleState(s); len(after) != len(before) || scheduleSendCount(f) != 1 {
		t.Fatalf("refusal wrote another run: %+v", after)
	}
}

func TestRoutineRunNowFailureAndRetry(t *testing.T) {
	f := readyHub()
	s := newStorelessService(t, f)
	task := Task{ID: "manual", Title: "Test", Repeat: repeatDaily, Time: "08:00", Prompt: "Test"}
	setTasks(s, task)
	f.failAssistant = errors.New("machine is offline")
	if _, err := s.runTaskNow(t.Context(), task.ID, time.Now()); err == nil {
		t.Fatal("expected dispatch failure")
	}
	if pushed := f.pushed(); len(pushed) != 1 || pushed[0].Body != "machine is offline" {
		t.Fatalf("failure notification: %+v", pushed)
	}
	f.failAssistant = nil
	if _, err := s.runTaskNow(t.Context(), task.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	if history := s.describeSchedule(t.Context(), ""); !strings.Contains(history, "machine is offline") ||
		strings.Count(history, "manual=true") != 2 {
		t.Fatalf("manual history missing: %s", history)
	}
}

func TestRoutineRunNowTool(t *testing.T) {
	if tool := prompts.Tool("routine_run_now"); !strings.Contains(tool.Description, "把早报现在跑一次") {
		t.Fatalf("missing tool example: %s", tool.Description)
	}
	now := time.Now().UTC().Truncate(time.Second)
	for _, task := range []Task{
		{ID: "off", Repeat: repeatDaily, Time: "08:00", Weekdays: []int{1}, DisabledAt: now.Add(-time.Hour), LastRun: now.Add(-24 * time.Hour)},
		{ID: "daily", Enabled: true, Repeat: repeatDaily, Time: "09:00", LastRun: now.Add(-time.Hour)},
		{ID: "interval", Enabled: true, Repeat: repeatInterval, EveryMinutes: 30, At: now.Add(time.Hour)},
		{ID: "once", Enabled: true, Repeat: repeatOnce, At: now.Add(time.Hour)},
		{ID: "paused-once", Repeat: repeatOnce, At: now.Add(time.Hour)},
	} {
		t.Run(task.ID, func(t *testing.T) {
			f := readyHub()
			s := newTestService(t, f)
			task.Title, task.Prompt = "Test", "Reply with run now test"
			task.FailureBackoffUntil, task.DeterministicFails = now.Add(2*time.Hour), 3
			setTasks(s, task)
			args := map[string]any{"id": task.ID}
			if _, err := callToolText(s, "server", "main", "routine_run_now", args); err != nil {
				t.Fatal(err)
			}
			got, ok := taskByID(s, task.ID)
			if !ok || got.done() || got.Enabled != task.Enabled || !got.DisabledAt.Equal(task.DisabledAt) ||
				!got.At.Equal(task.At) || !got.LastRun.Equal(task.LastRun) || !got.next(now, time.UTC).Equal(task.next(now, time.UTC)) ||
				!got.FailureBackoffUntil.Equal(task.FailureBackoffUntil) || got.DeterministicFails != task.DeterministicFails {
				t.Fatalf("manual run changed schedule: %+v", got)
			}
			_, runs := scheduleState(s)
			if len(runs) != 1 || !runs[0].Manual || runs[0].RefID != task.ID || runs[0].SessionID == "" {
				t.Fatalf("history: %+v", runs)
			}
			history, err := callToolText(s, "server", "main", "list_followups", nil)
			if err != nil || !strings.Contains(history, runs[0].ID) || !strings.Contains(history, "manual=true") {
				t.Fatalf("list_followups: %s %v", history, err)
			}
			if w := scheduleRequest(s, "POST", "tasks/"+task.ID+"/run", ""); w.Code != http.StatusConflict || w.Body.Len() == 0 {
				t.Fatalf("active task: %d %s", w.Code, w.Body)
			}
			if _, err := callToolText(s, "server", "main", "routine_run_now", args); err == nil {
				t.Fatal("tool accepted duplicate")
			}
			if _, history := scheduleState(s); len(history) != 1 || scheduleSendCount(f) != 1 {
				t.Fatalf("duplicate dispatched or overwrote history: %+v", history)
			}
		})
	}
}
