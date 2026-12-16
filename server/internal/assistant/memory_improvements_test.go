package assistant

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
)

const panelPath = "/api/v1/assistant/memory/improvements"

func improvementExample(t *testing.T) (*Service, *fakeHub, OwnerDecision, Todo) {
	t.Helper()
	ctx := t.Context()
	at := time.Now().UTC().Add(-time.Hour)
	d := OwnerDecision{ID: "version-2", Topic: "post_merge_verification", Choice: "self_test", Conversation: "aside", MessageID: "send",
		Quote: "以后合并后不用另派验收，开发者自测就够了", Replaces: "合并后另派验收", At: at}
	f := newFakeHub().withMachine()
	f.sessions["server"] = []proto.Session{
		{SessionID: "main", Assistant: true, Status: proto.StatusIdle, UpdatedAt: at},
		{SessionID: "aside", Assistant: true, Status: proto.StatusDone, UpdatedAt: at},
		{SessionID: "private", Assistant: true, Space: "health", Status: proto.StatusDone, UpdatedAt: at},
		{SessionID: "developer", Cwd: "/work", Status: proto.StatusDone},
	}
	f.sentItems = map[string][]proto.Item{
		"main": {
			{ID: "old", Seq: 1, Role: "assistant", Kind: proto.KindText, Text: "发布清单\n- [ ] 合并后另派验收"},
			{ID: "notice", Seq: 2, Role: "user", Kind: proto.KindText, Text: "- 合并后另派验收", Injected: &proto.Injected{Kind: proto.InjectedFollowup}},
		},
		"aside": {{ID: "original", Seq: 3, Role: "user", ClientMsgID: "send", Kind: proto.KindText, Text: d.Quote}},
		"developer": {
			{Kind: proto.KindToolUse, TS: at.Add(5 * time.Minute), ToolName: "Bash", ToolUseID: "run", ToolInput: json.RawMessage(`{"command":"go test ./parser"}`)},
			{Kind: proto.KindToolResult, TS: at.Add(6 * time.Minute), ToolUseID: "run", Outcome: &proto.ToolOutcome{Status: proto.OutcomeOK}},
		},
	}
	st := &memStore{}
	s := withSettings(t, f, New(Options{Hub: f, Store: func() Store { return st }, Logf: testLogf(t)}))
	setSettings(t, s, func(v *Settings) {
		v.MachineID, v.MainMachineID, v.Main = "server", "server", "main"
		v.MemoryDreaming = new(bool)
	})
	s.originSet(ctx, "server", "aside", OriginAside, "main", "")
	s.originSet(ctx, "server", "private", OriginAside, "main", "")
	if err := s.ensureTodosLoaded(ctx); err != nil {
		t.Fatal(err)
	}
	done := at.Add(10 * time.Minute)
	task := Todo{ID: "task", Title: "修复解析器", Origin: "main", CreatedAt: at.Add(time.Minute), UpdatedAt: done, DoneAt: &done,
		Agents: []TodoAgent{{MachineID: "server", SessionID: "developer", LinkedAt: at.Add(2 * time.Minute), Source: "manual", Cwd: "/work"}},
		PRURL:  "https://example.org/repo/pull/42"}
	task.PRStatus = &TodoPRStatus{URL: task.PRURL, State: "merged", CheckedAt: at.Add(7 * time.Minute)}
	b, err := s.putTaskBrief(ctx, briefRecord{StartedBy: briefByOwner, Conversation: "main", Goal: task.Title, DoneWhen: []string{"解析器通过测试"}}, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	result := briefResultOf(b, []ReviewCheck{{Criterion: b.Criteria[0], Met: true, Evidence: "go test ./parser"}}, nil, task.ID, "", reviewAccepted, done)
	if _, _, err := s.changeBrief(ctx, b.ID, func(tb *taskBrief) bool { tb.st.Result = &result; return true }); err != nil {
		t.Fatal(err)
	}
	return s, f, d, task
}

func putImprovementTask(s *Service, task Todo) {
	s.todos.mu.Lock()
	defer s.todos.mu.Unlock()
	s.todos.todos[task.ID] = &task
}

func TestMemoryImprovementsPanel(t *testing.T) {
	s, f, d, task := improvementExample(t)
	ctx := t.Context()
	if err := s.recordOwnerDecision(ctx, "server", d.Conversation, d.MessageID, d.Quote, d.At); err != nil {
		t.Fatal(err)
	}
	read := func(want string) improvement {
		t.Helper()
		w := serveAs(s, roleFull, http.MethodGet, panelPath, "")
		var out struct{ Items []improvement }
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Items) != 1 || out.Items[0].Status != want {
			t.Fatalf("want %s, got %d %s", want, w.Code, w.Body.String())
		}
		return out.Items[0]
	}
	if before := read("pending"); before.Quote != d.Quote || before.Change == "" || len(before.Conflicts) != 0 {
		t.Fatalf("decision before scan: %+v", before)
	}
	putImprovementTask(s, task)
	s.memoryReviewTick(ctx)
	a := read("applied")
	if len(a.Conflicts) != 1 || a.Conflicts[0].Item != "old" || a.Source == nil || a.Source.Item != "original" ||
		len(a.Evidence) != 1 || a.Evidence[0].Todo != task.ID || f.judged != 0 {
		t.Fatalf("incomplete panel: %+v", a)
	}
	task.Agents = append(task.Agents, TodoAgent{MachineID: "server", SessionID: "reviewer", Source: sourceReview, Cwd: "/work", LinkedAt: *task.DoneAt})
	putImprovementTask(s, task)
	read("recurred")
	if err := s.guestSet(ctx, "server", d.Conversation, nil); err != nil {
		t.Fatal(err)
	}
	s.memoryReviewTick(ctx)
	if after := read("recurred"); after.Source != nil && after.Source.Item != "" {
		t.Fatal("stale guest message location")
	}
}

func TestMemoryImprovementsIdle(t *testing.T) {
	s, f, d, task := improvementExample(t)
	ctx := t.Context()
	old := Todo{ID: "old", Title: "旧清单", Origin: "main", CreatedAt: d.At.Add(-time.Hour), UpdatedAt: d.At, Notes: "先合并\n合并后另派验收\n不用合并后另派验收\n项目要求合并后另派验收\n> 合并后另派验收"}
	putImprovementTask(s, old)
	for _, v := range []Todo{{ID: "different", Project: "other", Origin: "main"}, {ID: "secret", Origin: "private"}} {
		v.Notes = old.Notes
		putImprovementTask(s, v)
	}
	read := func(scan bool) improvement {
		t.Helper()
		items := s.improvements(ctx, []OwnerDecision{d}, scan)
		if len(items) != 1 {
			t.Fatalf("items: %+v", items)
		}
		return items[0]
	}
	if row := read(false); row.Status != "pending" || len(row.Conflicts) != 0 || row.Quote != d.Quote {
		t.Fatalf("before: %+v", row)
	}
	if s.memoryDreaming(ctx) {
		t.Fatal("dreaming enabled")
	}
	read(true)
	row := read(false)
	if row.Source == nil || row.Source.Item != "original" || len(row.Conflicts) != 2 || row.Conflicts[0].Item != "old" ||
		row.Conflicts[1].Todo != old.ID || !strings.Contains(row.Conflicts[1].Label, "第 2 行") || row.Previous != d.Replaces {
		t.Fatalf("idle: %+v", row)
	}
	putImprovementTask(s, task)
	if row := read(false); row.Status != "pending" {
		t.Fatalf("no tool evidence: %+v", row)
	}
	read(true)
	read(true)
	if row := read(false); row.Status != "applied" || len(row.Evidence) != 1 || row.Evidence[0].Todo != task.ID || row.Evidence[0].Excerpt != "go test" {
		t.Fatalf("delivery: %+v", row)
	}
	f.mu.Lock()
	reads := map[string]int{}
	for _, call := range f.calls {
		if call.Method != DeviceSessionItems {
			continue
		}
		var p struct {
			ID string `json:"session_id"`
		}
		_ = json.Unmarshal(call.Params, &p)
		reads[p.ID]++
	}
	judged := f.judged
	f.mu.Unlock()
	if len(reads) != 3 || reads["main"] != 1 || reads["aside"] != 1 || reads["developer"] != 1 || judged != 0 {
		t.Fatalf("reads=%v judged=%d", reads, judged)
	}
	old.Notes = "已改成自测"
	old.UpdatedAt = time.Now()
	putImprovementTask(s, old)
	if row := read(true); len(row.Conflicts) != 1 {
		t.Fatalf("stale checklist: %+v", row)
	}
	task.Agents = append(task.Agents, TodoAgent{MachineID: "server", SessionID: "reviewer", Source: sourceReview, Cwd: "/work", LinkedAt: d.At.Add(8 * time.Minute)})
	putImprovementTask(s, task)
	if row := read(false); row.Status != "recurred" || row.Evidence[0].Todo != task.ID {
		t.Fatalf("real dispatch: %+v", row)
	}
	task.Supervision = &Supervision{}
	task.Supervision.recordOwnerInstruction("server", "developer", "app", "msg", "这次单独派人验收", d.At.Add(4*time.Minute))
	putImprovementTask(s, task)
	if row := read(false); row.Status != "pending" || len(row.Evidence) != 0 {
		t.Fatalf("exception: %+v", row)
	}
	for _, tc := range []struct{ role, suffix string }{{roleExtension, ""}, {"answer", ""}, {roleFull, "?manager=other"}, {roleFull, "?space=health"}} {
		if w := serveAs(s, tc.role, http.MethodGet, panelPath+tc.suffix, ""); w.Code != 403 || strings.Contains(w.Body.String(), d.Quote) {
			t.Fatalf("access %+v: %d %s", tc, w.Code, w.Body.String())
		}
	}
}

func TestMemoryImprovementsDelivery(t *testing.T) {
	s, f, d, task := improvementExample(t)
	read := func(task Todo, want string) improvement {
		t.Helper()
		putImprovementTask(s, task)
		row := s.improvements(t.Context(), []OwnerDecision{d}, true)[0]
		if row.Status != want {
			t.Fatalf("want %s, got %+v", want, row)
		}
		return row
	}
	for _, change := range []func(*Todo){
		func(x *Todo) { x.CreatedAt = d.At.Add(-time.Hour) },
		func(x *Todo) { x.Project = "another" },
		func(x *Todo) { x.DoneAt = nil },
		func(x *Todo) { x.PRStatus = nil; x.DoneReason = "已合并，自测通过" },
		func(x *Todo) { x.Agents = nil },
		func(x *Todo) { x.CancelledAt = x.DoneAt },
	} {
		x := task
		change(&x)
		read(x, "pending")
	}
	missing := task
	missing.ID = "no-brief"
	missing.DoneReason = "我已自测"
	read(missing, "pending")
	s.todos.mu.Lock()
	delete(s.todos.todos, missing.ID)
	s.todos.mu.Unlock()
	f.sentItems["developer"][1].Outcome.Status = proto.OutcomeFailed
	read(task, "pending")
	x := Todo{ID: "follow", Title: "合并后独立验收", Origin: "main", CreatedAt: d.At.Add(11 * time.Minute), After: []string{task.ID}}
	putImprovementTask(s, x)
	read(task, "pending")
	x.Agents = []TodoAgent{{MachineID: "server", SessionID: "other", LinkedAt: x.CreatedAt, Cwd: "/work", Source: "manual"}}
	putImprovementTask(s, x)
	row := read(task, "recurred")
	if len(row.Evidence) != 2 || row.Evidence[1].Todo != x.ID {
		t.Fatalf("follow-up missing: %+v", row)
	}
}
