package assistant

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
)

func TestScheduleDefaultDispatch(t *testing.T) {
	for _, tc := range []struct {
		name, tool, args string
		want             [4]any
	}{
		{"routine", "schedule_routine", `{"title":"Check","prompt":"Check","time":"09:00","user_requested":true}`, [4]any{"codex", "gpt-6.3-astra", "medium", "default"}},
		{"followup", "schedule_followup", `{"title":"Check","prompt":"Check","at":"30m","new_conversation":true}`, [4]any{"codex", "gpt-6.3-astra", "medium", "default"}},
		{"explicit launcher", "schedule_followup", `{"title":"Check","prompt":"Check","at":"30m","new_conversation":true,"launcher":"codex"}`, [4]any{"codex", nil, "", nil}},
		{"explicit model", "schedule_routine", `{"title":"Check","prompt":"Check","time":"09:00","model":"custom","effort":"high","user_requested":true}`, [4]any{"claude", "custom", "high", nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, f, _ := healthExecutionService(t)
			ctx := t.Context()
			const caller = "main-0000-0000"
			attestScheduleOwner(t, s, "server", caller)
			setModel(t, s, "assistant", ModelBinding{Provider: "launcher.claude"})
			if _, err := s.runTool(ctx, "server", caller, tc.tool, json.RawMessage(tc.args)); err != nil {
				t.Fatal(err)
			}
			tasks := s.tasksView(ctx, func(task Task) bool { return task.Title == "Check" })
			if len(tasks) != 1 {
				t.Fatalf("got %d tasks", len(tasks))
			}
			task := tasks[0]
			if task.Execution == nil || task.Execution.Launcher != tc.want[0] {
				t.Fatalf("preview: %+v", task.Execution)
			}
			if _, err := runNow(t, s, task.ID); err != nil {
				t.Fatal(err)
			}
			p := f.lastSend(t)
			if got := [4]any{p["launcher"], p["model"], p["effort"], p["service_tier"]}; got != tc.want {
				t.Fatalf("sent %v, want %v", got, tc.want)
			}
			if tc.want[3] != nil {
				stored, _ := taskByID(s, task.ID)
				if stored.Speed != "" || modelRecordOf(t, s, "task."+task.ID).Binding != (ModelBinding{}) {
					t.Fatal("run persisted defaults")
				}
			}
		})
	}
}

func TestScheduleDefaultExistingAndSettings(t *testing.T) {
	s, f, _ := healthExecutionService(t)
	ctx := t.Context()
	const caller = "main-0000-0000"
	task := Task{ID: "old", Title: "Old", Prompt: "Check", Repeat: repeatDaily, Time: "09:00", Enabled: true, RunMachineID: "server", RunSessionID: "previous", RunLauncher: "claude", PermissionMode: "plan"}
	setTasks(s, task)
	get := func(tool, args string) string {
		t.Helper()
		out := s.Tool(ctx, ToolCall{Name: tool, MachineID: "server", SessionID: caller, Arguments: json.RawMessage(args)})
		if out.IsError || len(out.Content) == 0 {
			t.Fatalf("%s: %+v", tool, out)
		}
		return out.Content[0].Text
	}
	check := func(want string) {
		t.Helper()
		if got := get("persona_settings", `{"action":"get","key":"assistant.schedule_default_model"}`); got != want {
			t.Fatalf("get = %s", got)
		}
		if list := get("list_followups", `{}`); !strings.Contains(list, want) || !strings.Contains(list, "uses schedule default") {
			t.Fatalf("list: %s", list)
		}
	}
	check(`{"launcher":"codex","model":"gpt-6.3-astra","effort":"medium","speed":"standard"}`)
	blocked := Readiness{Mode: ReadinessSetup, Machine: &ReadinessMachine{ID: "server"}, Launcher: "claude",
		Steps: []ReadinessStep{{ID: StepModel, State: StepProblem, Launcher: "claude", Code: proto.TurnErrorAuthFailed}}}
	if ok, _ := s.readyFor(ctx, task, blocked); !ok {
		t.Fatal("a Claude login failure blocked the default Codex task")
	}
	if _, err := runNow(t, s, task.ID); err != nil {
		t.Fatal(err)
	}
	if p := f.lastSend(t); p["launcher"] != "codex" || p["model"] != "gpt-6.3-astra" || p["permission_mode"] != "plan" || p["service_tier"] != "default" {
		t.Fatalf("existing task: %v", sentModel(t, f))
	}
	const value = `{"launcher":"claude","model":"other","effort":"low","speed":""}`
	call := ToolCall{Name: "persona_settings", MachineID: "server", SessionID: caller, Arguments: json.RawMessage(`{"action":"set","key":"assistant.schedule_default_model","value":` + value + `}`)}
	if out := runSpeedTool11141(t, s, f, call, true); out.result.IsError || out.card == nil {
		t.Fatalf("set: %+v", out.result)
	}
	check(value)
	if ok, _ := s.readyFor(ctx, task, blocked); ok {
		t.Fatal("readiness ignored the new Claude default")
	}
	if _, err := runNow(t, s, task.ID); err != nil {
		t.Fatal(err)
	}
	if p := f.lastSend(t); p["launcher"] != "claude" || p["model"] != "other" || p["effort"] != "low" || p["service_tier"] != nil {
		t.Fatalf("updated: %v", sentModel(t, f))
	}
	for _, bad := range []string{`{}`, `{"launcher":"codex","speed":"fast"}`, `{"launcher":"codex","effort":"invalid"}`, `{"launcher":"codex","model":"bad id"}`, `{"inherit_main":true,"launcher":"claude"}`} {
		if _, err := s.setScheduleDefault(ctx, json.RawMessage(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	check(value)
}

// Tests of the previous inheritance and recovery policy opt into it explicitly.
func followMainForSchedules(t *testing.T, s *Service) {
	t.Helper()
	setSettings(t, s, func(v *Settings) { v.ScheduleDefaultModel = &scheduleModel{InheritMain: true} })
}

func TestScheduleDefaultKeepsConversation(t *testing.T) {
	f := readyHub()
	const id = "source-chat"
	f.sessions["server"] = []proto.Session{{SessionID: id, Assistant: true, Launcher: "claude", State: proto.StateIdle}}
	f.known[id] = true
	s := newTestService(t, f)
	setTasks(s, Task{ID: "followup", Title: "Check", Prompt: "Check", Repeat: repeatOnce, At: time.Now(), Enabled: true, MachineID: "server", SessionID: id})
	sess, err := runNow(t, s, "followup")
	if err != nil || sess.SessionID != id {
		t.Fatalf("source: %+v %v", sess, err)
	}
	if p := f.lastSend(t); p["launcher"] != "claude" || p["session_id"] != id || p["service_tier"] != nil || p["model"] == "gpt-6.3-astra" {
		t.Fatalf("source send: %v", sentModel(t, f))
	}
}
