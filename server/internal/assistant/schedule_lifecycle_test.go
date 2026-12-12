package assistant

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
)

func TestRunHistoryMixedVersions(t *testing.T) {
	for _, tc := range []struct{ phase, want string }{
		{"accepted", "accepted"}, {"running", "running"}, {"unconfirmed", "unconfirmed"}, {"future", "future"},
	} {
		var rows []ScheduleRun
		if err := json.Unmarshal([]byte(`[{"id":"pending","phase":"`+tc.phase+`","status":"ok"},{"id":"legacy","status":"ok"}]`), &rows); err != nil {
			t.Fatal(err)
		}
		reply := historyResponse(rows)
		legacy := reply["runs"].([]ScheduleRun)
		full := reply["run_states"].([]ScheduleRun)
		if len(legacy) != 1 || legacy[0].ID != "legacy" || len(full) != 2 || string(full[0].Phase) != tc.want {
			t.Fatal(reply)
		}
		if counted(full[0]) {
			t.Fatalf("%s changed the failure streak", tc.phase)
		}
	}
}

func TestConfirmedRunWinsOverStaleProgress(t *testing.T) {
	at := time.Now().UTC()
	base := ScheduleRun{ID: "run", RefID: "job", Phase: "accepted", Status: runOK, Of: at}
	working, done := base, base
	working.Phase = "running"
	done.Phase, done.Status = "failed", runFailed
	merged := mergeRunsDelta([]ScheduleRun{base}, []ScheduleRun{working}, []ScheduleRun{done}, nil)
	if len(merged) != 1 || merged[0].Phase != "failed" {
		t.Fatal(merged)
	}
	task := Task{ID: "job", LastPhase: "accepted", LastStatus: runOK, LastRun: at, StatusRun: at}
	active, final := task, task
	active.LastPhase = "running"
	final.LastPhase, final.LastStatus = "failed", runFailed
	tasks := mergeTasksDelta([]Task{task}, []Task{active}, []Task{final})
	if len(tasks) != 1 || tasks[0].LastPhase != "failed" || tasks[0].LastStatus != runFailed {
		t.Fatal(tasks)
	}
}

func testRunHistoryPhases(t *testing.T) {
	ctx := t.Context()
	f := readyHub()
	s := newStorelessService(t, f)
	s.turnPoll = 10 * time.Millisecond
	task := Task{ID: "job", Title: "Example", Prompt: "Check", Repeat: repeatDaily, Time: "10:00", Enabled: true}
	setTasks(s, task)
	at := time.Now().UTC()
	row := proto.Session{MachineID: "server", SessionID: "chat-1", Assistant: true, Status: proto.StatusWorking, State: proto.StateWorking}
	f.setSessions("server", row)
	run := ScheduleRun{ID: "run-1", RefID: task.ID, At: at, Of: at, MachineID: row.MachineID, SessionID: row.SessionID}
	s.startScheduledRun(run, task, &Device{ID: "server"})
	check := func(want string) {
		t.Helper()
		waitFor(t, want, func() bool { return string(runByID(t, s, run.ID).Phase) == want })
		rows := taskExecutionRunHistory(t, s)
		if len(rows) != 1 || rows[0]["phase"] != want || rows[0]["session_id"] != row.SessionID || rows[0]["id"] != run.ID {
			t.Fatal(rows)
		}
		if list, failed := spaceTool(t, s, row.SessionID, "list_followups", "{}"); failed || !strings.Contains(list, "run-1 "+want+" session=chat-1") {
			t.Fatal(list)
		}
	}
	check("accepted")
	ask := proto.Item{ID: "ask", Role: "user", Kind: proto.KindText, Text: task.Prompt, Source: &proto.MessageSource{Kind: proto.SourcePatrol, ScheduleRunID: run.ID}}
	f.setItems(ask)
	row.Rev++
	f.setSessions("server", row)
	check("running")
	answer := proto.Item{ID: "reply", Role: "assistant", Kind: proto.KindText, Text: "Result"}
	f.setItems(ask, answer)
	row.Status, row.State = proto.StatusDone, proto.StateIdle
	f.setSessions("server", row)
	check("unconfirmed")
	end := proto.Item{ID: "end", Kind: "turn_duration", Role: "assistant"}
	other := ask
	other.Source = &proto.MessageSource{Kind: proto.SourcePatrol, ScheduleRunID: "other"}
	f.setItems(other, answer, end)
	s.reconcileRun(ctx, row.MachineID, row.SessionID)
	check("unconfirmed")
	f.setItems(ask, answer, end)
	s.reconcileRun(ctx, row.MachineID, row.SessionID)
	check("succeeded")
}
