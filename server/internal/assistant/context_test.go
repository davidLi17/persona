//go:build !assistant_shard || assistant_conversation

package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/connector"
	"github.com/nwverse/persona/server/internal/prompts"
	"github.com/nwverse/persona/server/internal/proto"
)

// The snapshot goes with every message now: it says the time of the message, and a slow source doesn't hold the
// message up once there is an earlier snapshot to go on.
func TestSnapshotIsNowAndDoesNotWait(t *testing.T) {
	t.Setenv("PERSONA_ASSISTANT_AGGREGATE_SNAPSHOT", "1")
	f := newFakeHub()
	f.settings = &Settings{Timezone: "Asia/Shanghai"}
	f.slowSnapshots = 4 * time.Second
	s := newStorelessService(t, f)
	ctx := context.Background()
	loc := s.location(ctx)
	old := time.Now().Add(-10 * time.Minute).In(loc)
	s.live.snap = &prompts.Snapshot{Now: old, Zone: loc.String(), Chats: &prompts.SnapshotChats{AtMe: []prompts.SnapshotChat{{Name: "发布群", Unread: 2}}}}
	s.live.at = time.Now().Add(-10 * time.Minute)

	start := time.Now()
	got := s.contextSnapshot(ctx, "", false, nil)
	if d := time.Since(start); d > snapshotWait+time.Second {
		t.Fatalf("waited %v for a slow source", d)
	}
	now := time.Now().In(loc)
	if !strings.Contains(got, "- 现在："+now.Format("2006-01-02")+" ") || !strings.Contains(got, now.Format("15:04")+"（"+loc.String()+"）") {
		t.Fatalf("not the time now (%s):\n%s", now.Format("15:04"), got)
	}
	if !strings.Contains(got, "发布群（2 条）") {
		t.Fatalf("the earlier snapshot's chats are gone:\n%s", got)
	}
}

func TestSnapshotTaskListHintFollowsTaskKernel(t *testing.T) {
	e := newTodoEnv(t, nil)
	e.create("Review the plan")
	s := e.s
	cached := &prompts.Snapshot{OpenTodosLoaded: true, OpenTodosTotal: 2,
		OpenTodos: []prompts.SnapshotOpenTodo{{ID: "todo_first", Title: "Review the plan"}}}
	for _, tc := range []struct {
		name, heading, tool string
		setting             tasksKernelSetting
	}{
		{"default", "开放待办", "todo_list", tasksKernelSetting{}},
		{"enabled", "开放任务", "task_list", tasksKernelSetting{state: tasksKernelEnabled}},
		{"disabled", "开放待办", "todo_list", tasksKernelSetting{state: tasksKernelDisabled}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setSettings(t, s, func(cfg *Settings) { cfg.TasksKernel = tc.setting })
			s.live.mu.Lock()
			s.live.snap, s.live.at = cached, time.Now()
			s.live.mu.Unlock()
			ctx := t.Context()
			got := s.contextSnapshot(ctx, "", false, nil)
			hint := "（完整列表用 " + tc.tool + "）"
			if !strings.Contains(got, "- "+tc.heading+"：共 2 件"+hint+"\n") ||
				!strings.Contains(got, "；其余用 "+tc.tool+" 查\n") {
				t.Errorf("cached snapshot list hints:\n%s", got)
			}
			cleared := s.directionClearSnapshot(ctx, "server", "owner")
			if !strings.Contains(cleared, "- "+tc.heading+"：共 1 件"+hint+"\n") {
				t.Errorf("first snapshot after direction clear:\n%s", cleared)
			}
		})
	}
}

// A snapshot asks the connectors for their live state once and takes both the unread chats and the rest of today's
// meetings from that answer: each ask has every connector program build its whole state (#2885).
func TestSnapshotAsksTheConnectorsOnce(t *testing.T) {
	f := newFakeHub()
	f.settings = &Settings{Timezone: "Asia/Shanghai"}
	now := time.Now()
	f.liveStates = []any{connector.SnapshotData{
		Chats:    &connector.SnapshotChats{AtMe: []connector.SnapshotChat{{Name: "发布群", Unread: 2, Preview: "明天上线"}}},
		Meetings: []connector.SnapshotMeeting{{Start: now.Add(time.Hour), End: now.Add(2 * time.Hour), Title: "周会"}, {Start: now.Add(-2 * time.Hour), End: now.Add(-time.Hour), Title: "早会"}},
	}}
	s := newStorelessService(t, f)

	got := s.contextSnapshot(t.Context(), "", false, nil)
	f.mu.Lock()
	asks := f.snapshotAsks
	f.mu.Unlock()
	if asks != 1 {
		t.Fatalf("asked the connectors %d times for one snapshot, want 1", asks)
	}
	if !strings.Contains(got, "发布群（2 条）：明天上线") || !strings.Contains(got, "周会") || strings.Contains(got, "早会") {
		t.Fatalf("expected unread chat and only the upcoming meeting: %s", got)
	}
}

// The snapshot links agents to the hub's web app (public_url, its trailing slash dropped), and leaves the links out
// when the hub does not say where that is; the assistant's own conversations are not among the agents (#2194).
func TestSnapshotLinksAgentsToTheWebApp(t *testing.T) {
	agent := proto.Session{MachineID: "mac-a", SessionID: "b00502b8-82a3", State: proto.StateNeedsYou, Title: "修 CI", UpdatedAt: time.Now()}
	mine := proto.Session{MachineID: "mac-a", SessionID: "c0ffee00-0001", State: proto.StateNeedsYou, Assistant: true, UpdatedAt: time.Now()}
	snap := func(f *fakeHub) string {
		f.setSessions("mac-a", agent, mine)
		s := newStorelessService(t, f)
		done := make(chan struct{})
		s.takeSnapshot(done)
		return prompts.RenderSnapshot(*s.live.snap)
	}

	f := newFakeHub()
	f.answerApp(AppFeishu, FeishuStatusGet, func(json.RawMessage) (any, error) {
		return FeishuStatus{PublicURL: "https://hub.example.com/"}, nil
	})
	got := snap(f)
	if !strings.Contains(got, "链接 https://hub.example.com/s/mac-a/b00502b8-82a3）") {
		t.Fatalf("no link to the agent:\n%s", got)
	}
	if strings.Contains(got, "c0ffee00") {
		t.Fatalf("the assistant's own conversation is listed:\n%s", got)
	}

	f = newFakeHub()
	f.answerApp(AppFeishu, FeishuStatusGet, func(json.RawMessage) (any, error) { return nil, errors.New("no app") })
	if got := snap(f); strings.Contains(got, "链接") || !strings.Contains(got, "session_id=b00502b8") {
		t.Fatalf("a link without a web address, or the agent is gone:\n%s", got)
	}
}

// The assistant sees the same three states as clients, including working agents whose workflows need time.
func TestGoldenSnapshotAndAgentsListUltracode(t *testing.T) {
	on, off := true, false
	f := newFakeHub()
	f.setSessions("box",
		proto.Session{SessionID: "needson", Title: "审查方案", State: proto.StateNeedsYou, Ultracode: &on, UpdatedAt: time.Now()},
		proto.Session{SessionID: "doneoff", Title: "修复测试", State: proto.StateUnread, Ultracode: &off, UpdatedAt: time.Now()},
		proto.Session{SessionID: "unknown", Title: "读代码", State: proto.StateWorking},
		proto.Session{SessionID: "workingon", Title: "实现功能", State: proto.StateWorking, Ultracode: &on},
		proto.Session{SessionID: "assistant", Title: "主对话", State: proto.StateWorking, Assistant: true, Ultracode: &on})
	s := newStorelessService(t, f)
	snap := prompts.Snapshot{Now: time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC), Zone: "UTC"}
	snap.Needs, snap.Unread, snap.Awaiting, snap.Waiting, snap.Done, snap.Muted, snap.Working = s.snapshotAgents(context.Background(),
		[]Device{{ID: "box", Name: "电脑", Online: true}}, "")
	if len(snap.Needs) != 1 || snap.Needs[0].Ultracode != "on" || len(snap.Unread) != 1 || snap.Unread[0].Ultracode != "off" ||
		len(snap.Working) != 2 || snap.Working[0].Ultracode != "" || snap.Working[1].Ultracode != "on" {
		t.Fatalf("states changed in the snapshot: %+v", snap)
	}
	golden(t, "assistant_snapshot.ultracode", prompts.RenderSnapshot(snap))
	text := s.describeAgents(context.Background(), "all", "", "")
	for _, line := range strings.Split(text, "\n") {
		switch {
		case strings.Contains(line, "session_id=needson"), strings.Contains(line, "session_id=workingon"):
			if !strings.Contains(line, "ultracode=on") {
				t.Errorf("on missing: %s", line)
			}
		case strings.Contains(line, "session_id=doneoff"):
			if !strings.Contains(line, "ultracode=off") {
				t.Errorf("off missing: %s", line)
			}
		case strings.Contains(line, "session_id=unknown"):
			if strings.Contains(line, "ultracode=") {
				t.Errorf("unknown claimed a value: %s", line)
			}
		}
	}
	if strings.Contains(text, "session_id=assistant") || strings.Count(text, "ultracode=") != 3 {
		t.Fatalf("agents_list lost state or included the assistant:\n%s", text)
	}
}

func TestContextSnapshotIncludesDefaultCodingAgent(t *testing.T) {
	f := newFakeHub()
	f.settings = &Settings{Timezone: "Asia/Shanghai"}
	s := newServiceOn(t, f, &memStore{})
	ctx := context.Background()
	loc := s.location(ctx)
	s.live.snap = &prompts.Snapshot{Now: time.Now().In(loc), Zone: loc.String()}
	s.live.at = time.Now()

	setModel(t, s, "agent.new", ModelBinding{Provider: "launcher.claude", Model: "claude-sonnet-4-5", Effort: "high"})
	got := s.contextSnapshot(ctx, "", false, nil)
	wantClaude := "默认编程 Agent：Claude Code (claude) · claude-sonnet-4-5 · high（launcher 留空即走这里）"
	if !strings.Contains(got, wantClaude) {
		t.Fatalf("snapshot missing configured Claude Coding default %q:\n%s", wantClaude, got)
	}

	setModel(t, s, "agent.new", ModelBinding{Provider: "launcher.codex", Model: "gpt-5"})
	got = s.contextSnapshot(ctx, "", false, nil)
	wantCodex := "默认编程 Agent：Codex · gpt-5（launcher 留空即走这里）"
	if !strings.Contains(got, wantCodex) {
		t.Fatalf("snapshot missing configured Codex Coding default %q:\n%s", wantCodex, got)
	}
}

func TestSplitSnapshotConcurrentTurns(t *testing.T) {
	t.Setenv("PERSONA_ASSISTANT_AGGREGATE_SNAPSHOT", "")
	f := newFakeHub().withMachine()
	f.settings = &Settings{Timezone: "UTC", Main: "main", TasksKernel: tasksKernelSetting{state: tasksKernelDisabled}}
	s := newStorelessService(t, f)
	ctx := t.Context()
	f.liveStates = []any{connector.SnapshotData{Chats: &connector.SnapshotChats{AtMe: []connector.SnapshotChat{{Name: "before", Unread: 2}}}}}
	if got := s.contextSnapshot(ctx, "", false, nil); !strings.Contains(got, "before") {
		t.Fatal(got)
	}
	now := time.Now()
	f.setSessions("server", proto.Session{MachineID: "server", SessionID: "agent12345", Title: "agent-changed", State: proto.StateNeedsYou, UpdatedAt: now})
	putTodo(s, Todo{ID: "todo_new", Title: "new-todo", CreatedAt: now, UpdatedAt: now})
	putTodo(s, Todo{ID: "todo_approval", Title: "approval", Origin: "main", CreatedAt: now, UpdatedAt: now, Delivery: &TodoDelivery{At: now, State: deliveryPR, Gate: "new-approval", Unblock: unblockUser}})
	putTodo(s, Todo{ID: "todo_side", Title: "side-task", Origin: "side", CreatedAt: now, UpdatedAt: now})
	s.snapshotStale()
	f.mu.Lock()
	f.liveDelay = 3 * time.Second
	f.mu.Unlock()
	start := time.Now()
	answers := make(chan ContextResult, 2)
	for _, session := range []string{"main", "side"} {
		go func() {
			answers <- s.Context(ctx, ContextParams{SessionID: session, MachineID: "server", Query: "private-query"})
		}()
	}
	a, b := <-answers, <-answers
	if d := time.Since(start); d > time.Second {
		t.Fatalf("slow external call blocked both turns for %s", d)
	} else {
		t.Logf("two concurrent turns: %s", d)
	}
	if a.Revision == 0 || b.Revision == 0 || a.Revision == b.Revision {
		t.Fatal(a.Revision, b.Revision)
	}
	if strings.Contains(b.Text, "new-todo") {
		a, b = b, a
	}
	for _, want := range []string{"agent-changed", "new-todo", "new-approval", "todo_list", "server", "部分数据待刷新"} {
		if !strings.Contains(a.Text, want) {
			t.Fatalf("missing %q: %s", want, a.Text)
		}
	}
	if strings.Contains(b.Text, "new-todo") || strings.Contains(b.Text, "new-approval") || !strings.Contains(b.Text, "side-task") {
		t.Fatal(b.Text)
	}
	s.live.mu.Lock()
	core := s.live.snap
	s.live.mu.Unlock()
	if core.Chats != nil || core.Calendar != nil || len(core.Approvals) != 1 || len(core.Needs) != 1 || len(core.OpenTodos) != 3 {
		t.Fatalf("incomplete core: %+v", core)
	}
	f.mu.Lock()
	f.liveDelay = 20 * time.Millisecond
	f.liveStates = []any{connector.SnapshotData{Chats: &connector.SnapshotChats{AtMe: []connector.SnapshotChat{{Name: "after", Unread: 1}}}}}
	f.mu.Unlock()
	if got := s.contextSnapshot(ctx, "", false, nil); !strings.Contains(got, "after") || strings.Contains(got, "before") || !strings.Contains(got, "new-approval") {
		t.Fatal(got)
	}
	if s.live.snap != core {
		t.Fatal("external update reread the core")
	}
	f.mu.Lock()
	f.liveStates = nil
	f.mu.Unlock()
	if got := s.contextSnapshot(ctx, "", false, nil); strings.Contains(got, "after") {
		t.Fatal("cached core restored removed data")
	}
}

func TestSplitSnapshotFreshnessNotice(t *testing.T) {
	var v connectorView
	if err := json.Unmarshal([]byte(`{"chats_as_of":"2026-01-02T03:04:05Z","calendar_as_of":"2026-01-02T03:05:06Z","pending":true}`), &v); err != nil {
		t.Fatal(err)
	}
	note := v.notice(time.FixedZone("east", 8*3600), false)
	if !strings.Contains(note, "11:04:05") || !strings.Contains(note, "11:05:06") || !strings.Contains(note, "待刷新") || strings.Contains(v.notice(time.UTC, true), "未读消息") {
		t.Fatal(note)
	}
	text := fitSnapshotWithNotice(prompts.Snapshot{Now: time.Now(), DefaultCodingAgent: strings.Repeat("x", snapshotBudget)}, note)
	if len([]rune(text)) > snapshotBudget || !strings.Contains(text, note) {
		t.Fatal("notice lost or over budget")
	}
}

func TestSplitSnapshotSupersededCore(t *testing.T) {
	s := newStorelessService(t, newFakeHub().withMachine())
	previous := s.live.generation
	s.snapshotStale()
	s.takeSnapshot(make(chan struct{}))
	current := s.live.snap
	s.readSnapshot(make(chan struct{}), previous)
	if current == nil || s.live.snap != current {
		t.Fatal("superseded core replaced the latest read")
	}
}
