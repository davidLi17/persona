package assistant

import (
	"errors"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/db"
)

func TestStallKeepsWaitingOnlyHoldsAnExternalWaitUnderItsCap(t *testing.T) {
	for _, c := range []struct {
		name, policy, waiting string
		quiet                 time.Duration
		want                  bool
	}{
		{"external queue", StallPolicyKeepWaiting, db.WaitingKindExternal, 5 * time.Hour, true},
		{"just under the cap", StallPolicyKeepWaiting, db.WaitingKindExternal, StallKeepWaitingMax - time.Second, true},
		{"at the cap", StallPolicyKeepWaiting, db.WaitingKindExternal, StallKeepWaitingMax, false},
		{"default policy", "", db.WaitingKindExternal, time.Hour, false},
		{"owner decision", StallPolicyKeepWaiting, db.WaitingKindOwnerDecision, time.Hour, false},
		{"owner action", StallPolicyKeepWaiting, db.WaitingKindOwnerAction, time.Hour, false},
		{"not waiting", StallPolicyKeepWaiting, "", time.Hour, false},
	} {
		if got := stallKeepsWaiting(c.policy, c.waiting, c.quiet); got != c.want {
			t.Errorf("%s: stallKeepsWaiting(%q, %q, %v) = %v, want %v", c.name, c.policy, c.waiting, c.quiet, got, c.want)
		}
	}
}

func TestStallPolicyArgBindsOnlyToALinkedRecurringTask(t *testing.T) {
	str := func(s string) *string { return &s }
	if _, err := todoLinkArg(nil, str("forever")); err == nil {
		t.Fatal("an unknown stall_policy must be refused")
	}
	link, err := todoLinkArg(str("todo_a"), str(" keep_waiting "))
	if err != nil {
		t.Fatal(err)
	}
	task := Task{Repeat: repeatInterval, EveryMinutes: 30}
	if err := bindScheduleTodo(&task, link); err != nil || task.TodoID != "todo_a" || task.StallPolicy != StallPolicyKeepWaiting {
		t.Fatalf("bind = %v, task %q/%q", err, task.TodoID, task.StallPolicy)
	}
	task.TodoProgress = &scheduleTodoProgress{Run: "r1"}
	if err := bindScheduleTodo(&task, scheduleTodoLink{id: str("todo_a")}); err != nil || task.StallPolicy != StallPolicyKeepWaiting || task.TodoProgress == nil {
		t.Fatalf("an edit naming the same to-do keeps its policy and streak: %v %+v", err, task)
	}
	if err := bindScheduleTodo(&task, scheduleTodoLink{}); err != nil || task.StallPolicy != StallPolicyKeepWaiting {
		t.Fatalf("an edit leaving both out keeps them: %v %q", err, task.StallPolicy)
	}
	ask, _ := todoLinkArg(nil, str(StallPolicyAsk))
	if err := bindScheduleTodo(&task, ask); err != nil || task.StallPolicy != "" {
		t.Fatalf(`"ask" restores the default: %v %q`, err, task.StallPolicy)
	}
	task.StallPolicy = StallPolicyKeepWaiting
	if err := bindScheduleTodo(&task, scheduleTodoLink{id: str("todo_b")}); err != nil || task.StallPolicy != "" || task.TodoProgress != nil {
		t.Fatalf("another to-do starts with the default policy and no streak: %v %+v", err, task)
	}
	if err := bindScheduleTodo(&Task{Repeat: repeatInterval, EveryMinutes: 30}, scheduleTodoLink{stallPolicy: str(StallPolicyKeepWaiting)}); !errors.Is(err, errStallPolicyNeedsTodo) {
		t.Fatalf("keep_waiting without a linked to-do: %v", err)
	}
	unlink := Task{Repeat: repeatInterval, EveryMinutes: 30, TodoID: "todo_a", StallPolicy: StallPolicyKeepWaiting}
	if err := bindScheduleTodo(&unlink, scheduleTodoLink{id: str("")}); err != nil || unlink.StallPolicy != "" {
		t.Fatalf("clearing todo_id clears its policy: %v %q", err, unlink.StallPolicy)
	}
	if err := bindScheduleTodo(&Task{Repeat: repeatOnce}, scheduleTodoLink{stallPolicy: str(StallPolicyKeepWaiting)}); !errors.Is(err, errStallPolicyNeedsTodo) {
		t.Fatalf("a one-off takes no stall policy: %v", err)
	}
	if err := checkStallPolicy("ask"); err == nil {
		t.Fatal(`a saved task stores the default as "", never "ask"`)
	}
}

func TestScheduleTodoProgressQuiet(t *testing.T) {
	base := time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC)
	if q := (scheduleTodoProgress{}).Quiet(base); q != 0 {
		t.Fatalf("no streak: %v", q)
	}
	p := scheduleTodoProgress{Since: base, Snapshot: scheduleTodoSnapshot{At: base.Add(2 * time.Hour)}}
	if q := p.Quiet(base.Add(time.Hour)); q != 2*time.Hour {
		t.Fatalf("quiet is measured to the evidence's read: %v", q)
	}
	p.Snapshot.At = time.Time{}
	if q := p.Quiet(base.Add(time.Hour)); q != time.Hour {
		t.Fatalf("a snapshot without its own time uses the run's: %v", q)
	}
}
