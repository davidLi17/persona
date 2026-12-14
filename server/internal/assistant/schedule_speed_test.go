package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestRoutineCodexStartSpeed(t *testing.T) {
	s, f, _ := healthExecutionService(t)
	ctx := context.Background()
	const caller = "main-0000-0000"
	attestScheduleOwner(t, s, "server", caller)
	save := func(args string) {
		t.Helper()
		if _, err := s.runTool(ctx, "server", caller, "schedule_routine", json.RawMessage(args)); err != nil {
			t.Fatal(err)
		}
	}
	save(`{"title":"Check","prompt":"Check","time":"09:00","launcher":"codex","model":"test-model","effort":"high","fresh_each_run":true,"user_requested":true}`)
	tasks := s.tasksView(ctx, func(task Task) bool { return task.Title == "Check" })
	if len(tasks) != 1 {
		t.Fatalf("expected one routine, got %d", len(tasks))
	}
	id := tasks[0].ID
	check := func(speed, tier string) {
		t.Helper()
		task, ok := s.taskView(ctx, id)
		if !ok || task.Speed != speed || !task.startsFresh() {
			t.Fatalf("saved routine: %+v", task)
		}
		list, err := s.runTool(ctx, "server", caller, "list_followups", json.RawMessage(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		_, tail, found := strings.Cut(list, "- "+id+" ")
		line, _, _ := strings.Cut(tail, "\n")
		if !found || !strings.Contains(line, "launcher=codex, model=test-model, effort=high") ||
			strings.Contains(line, "speed=") != (speed != "") || speed != "" && !strings.Contains(line, "speed="+speed) {
			t.Fatalf("list_followups for speed %q: %s", speed, line)
		}
		now := time.Now()
		if _, err := s.runTask(task, now, now, true, false); err != nil {
			t.Fatal(err)
		}
		p := f.lastSend(t)
		got, present := p["service_tier"]
		if present != (tier != "") || present && got != tier || p["launcher"] != "codex" || p["model"] != "test-model" || p["effort"] != "high" {
			t.Fatalf("speed %q: unexpected start parameters: %v", speed, p)
		}
		s.updateRun(lastRunOf(t, s, id), runOK, "") // the next manual run requires a finished turn
	}
	check("", "")
	save(`{"id":"` + id + `","speed":"standard","user_requested":true}`)
	save(`{"id":"` + id + `","time":"09:10","user_requested":true}`)
	check("standard", "default")
	save(`{"id":"` + id + `","speed":"","user_requested":true}`)
	check("", "")
}
