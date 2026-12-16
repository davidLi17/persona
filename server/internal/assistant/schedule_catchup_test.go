package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// Exercise the local scheduler, which has not moved into the upstream schedule package.
func TestCalendarCatchUpRunsLatestOnce(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 45, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, repeat, cron string
		window, hour       int
		wantRun            bool
	}{
		{"daily default skips", repeatDaily, "", 0, 9, false},
		{"daily twelve hours", repeatDaily, "", 720, 9, true},
		{"daily outside six hours", repeatDaily, "", 360, 9, false},
		{"cron default skips", repeatCron, "0 * * * *", 0, 20, false},
		{"cron latest only", repeatCron, "0 * * * *", 120, 20, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := readyHub()
			f.settings = &Settings{Timezone: "UTC"}
			s := newStorelessService(t, f)
			task := Task{ID: "catchup", Title: "Brief", Prompt: "Summarize", Repeat: tc.repeat, Time: "09:00",
				Cron: tc.cron, Enabled: true, LastRun: now.Add(-35 * time.Hour), CatchUpMinutes: tc.window}
			setTasks(s, task)
			s.runDue(context.Background(), now)
			s.sched.inflight.Wait()
			runs := waitRuns(t, s, 1)
			wantDue := time.Date(2026, 12, 15, tc.hour, 0, 0, 0, time.UTC)
			if len(runs) != 1 || !runs[0].Due.Equal(wantDue) || (runs[0].Status != runSkipped) != tc.wantRun {
				t.Fatalf("latest occurrence: %+v, want due %v, run %v", runs, wantDue, tc.wantRun)
			}
			s.runDue(context.Background(), now.Add(time.Minute))
			s.sched.inflight.Wait()
			_, runs = scheduleState(s)
			if len(runs) != 1 {
				t.Fatalf("replayed backlog: %+v", runs)
			}
		})
	}
}

func TestCatchUpToolsAndConsent(t *testing.T) {
	f := newFakeHub()
	s := newStorelessService(t, f)
	attestScheduleOwner(t, s, "server", "s1")
	_, err := s.toolScheduleRoutine(t.Context(), "server", "s1", json.RawMessage(`{"title":"早报","prompt":"总结","time":"09:00","catch_up_window_minutes":720,"user_requested":true}`))
	if err != nil {
		t.Fatal(err)
	}
	sc := s.loadSchedule(t.Context())
	sc.mu.Lock()
	task := sc.tasks[len(sc.tasks)-1]
	sc.mu.Unlock()
	if task.CatchUpMinutes != 720 || !strings.Contains(ruleText(task, time.UTC), "720m") {
		t.Fatalf("saved: %+v", task)
	}
	before := canonicalTaskDefinition(task)
	task.CatchUpMinutes = 360
	if string(before) == string(canonicalTaskDefinition(task)) {
		t.Fatal("consent fingerprint ignored catch-up")
	}
	_, err = s.toolScheduleFollowup(t.Context(), "server", "s1", json.RawMessage(`{"prompt":"check","cron":"0 * * * *","catch_up_window_minutes":120,"user_requested":true}`))
	if err != nil {
		t.Fatal(err)
	}
	sc.mu.Lock()
	task = sc.tasks[len(sc.tasks)-1]
	sc.mu.Unlock()
	if task.CatchUpMinutes != 120 {
		t.Fatalf("followup: %+v", task)
	}
}

func TestCatchUpPendingDispatchAfterRestart(t *testing.T) {
	now := time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)
	due, admitted := now.Add(-11*time.Hour), now.Add(-10*time.Hour)
	for _, window := range []int{0, 360, 720} {
		f := readyHub()
		f.settings = &Settings{Timezone: "UTC"}
		s := newStorelessService(t, f)
		task := dailyCatchUpTask(window)
		task.LastRun = admitted
		setTasks(s, task)
		plan, err := s.scheduledDispatchDecision(t.Context(), delayedWait{Dispatch: &scheduledRunDispatch{
			TaskID: task.ID, Repeat: repeatDaily, Due: due, StartedAt: admitted,
		}}, now)
		if err != nil || plan.run != (window == 720) || plan.skip != (window != 720) {
			t.Fatalf("window %d: plan %+v, error %v", window, plan, err)
		}
	}
}

func dailyCatchUpTask(window int) Task {
	return Task{
		ID: "daily-brief", Title: "Morning brief", Prompt: "Summarize", Repeat: repeatDaily, Time: "09:00",
		Enabled: true, LastRun: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC), CatchUpMinutes: window,
	}
}

func TestCatchUpWindowValidationAndEditPreservation(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	for _, n := range []int{-1, 1, 29, 1441} {
		task := dailyCatchUpTask(n)
		if err := checkTask(&task, now); err == nil {
			t.Fatalf("window %d accepted, want a range error", n)
		}
	}
	for _, n := range []int{0, 30, 720, 1440} {
		task := dailyCatchUpTask(n)
		task.Title, task.Prompt = "Brief", "Summarize"
		if err := checkTask(&task, now); err != nil {
			t.Fatalf("window %d rejected: %v", n, err)
		}
	}
	for _, repeat := range []string{repeatOnce, repeatInterval} {
		task := dailyCatchUpTask(120)
		task.Repeat = repeat
		if repeat == repeatOnce {
			task.At = now.Add(time.Hour)
		} else {
			task.EveryMinutes = 30
		}
		if err := checkCatchUpWindow(&task); err == nil {
			t.Fatalf("%s accepted a calendar-only catch-up window", repeat)
		}
	}

	old := dailyCatchUpTask(720)
	raw := map[string]json.RawMessage{}
	in, err := decodeTaskEdit(raw, old)
	if err != nil {
		t.Fatal(err)
	}
	if got := editTask(old, in, now).CatchUpMinutes; got != 720 {
		t.Fatalf("omitted field changed the stored window to %d", got)
	}
	raw["catch_up_window_minutes"] = json.RawMessage(`180`)
	in, err = decodeTaskEdit(raw, old)
	if err != nil {
		t.Fatal(err)
	}
	if got := editTask(old, in, now).CatchUpMinutes; got != 180 {
		t.Fatalf("sent field saved %d, want 180", got)
	}

	// An older client changing the rule to an interval cannot send the new field; the edit still works and drops
	// the calendar-only setting instead of failing validation.
	raw = map[string]json.RawMessage{
		"repeat":        json.RawMessage(`"interval"`),
		"every_minutes": json.RawMessage(`30`),
	}
	in, err = decodeTaskEdit(raw, old)
	if err != nil {
		t.Fatal(err)
	}
	if in.CatchUpMinutes != 0 {
		t.Fatalf("interval conversion kept catch-up window %d", in.CatchUpMinutes)
	}
}

func TestCatchUpWindowBoundary(t *testing.T) {
	due := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		window int
		age    time.Duration
		want   bool
	}{
		{window: 0, age: 29 * time.Minute, want: true},
		{window: 0, age: 30 * time.Minute, want: false},
		{window: 120, age: 119 * time.Minute, want: true},
		{window: 120, age: 120 * time.Minute, want: false},
	} {
		task := Task{CatchUpMinutes: tc.window}
		if got := task.withinCatchUp(due, due.Add(tc.age)); got != tc.want {
			t.Fatalf("window=%d age=%v: within=%v want %v", tc.window, tc.age, got, tc.want)
		}
	}
}
