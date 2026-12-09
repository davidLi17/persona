package projection

import (
	"slices"
	"strings"

	todoview "github.com/nwverse/persona/server/internal/assistant/todo/projection"
	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/wireids"
)

const (
	blockerKindTodoDone = "todo_done"
	blockerStateActive  = "active"
)

// BlockedBy is the open tasks a task's active task-done blockers name, in their order and once each: the Core wait's
// blocked_by, which clients show as Blocked by <title> with a link (#26743). A target with no status is missing or not
// shown to the reader and is left out: it has no title to show and no page to open.
func BlockedBy(blockers []assistantwire.TodoActiveBlocker) []assistantwire.CoreTaskPrerequisite {
	var out []assistantwire.CoreTaskPrerequisite
	for _, b := range blockers {
		id := strings.TrimSpace(b.TargetRef)
		if b.Kind != assistantwire.TodoActiveBlockerKindTodoDone || b.State != blockerStateActive || b.TargetStatus == "" || id == "" ||
			slices.ContainsFunc(out, func(p assistantwire.CoreTaskPrerequisite) bool { return p.ID.String() == id }) {
			continue
		}
		out = append(out, assistantwire.CoreTaskPrerequisite{ID: assistantwire.TaskID(id), Title: b.TargetTitle})
	}
	return out
}

// ActiveTodoBlockers groups the active task-done edges by the task that waits, each with its target's title and status
// from targets (ResolveBlockerTargets), as the to-do list's active blockers carry them. edge gives edge i's task, kind,
// target and state. Targets collects every target first, for the caller to resolve.
func ActiveTodoBlockers(n int, edge func(i int) (todo, kind, target, state string),
	targets map[wireids.TodoID]todoview.BlockerTodo,
) map[string][]assistantwire.TodoActiveBlocker {
	out := make(map[string][]assistantwire.TodoActiveBlocker)
	for i := range n {
		todo, kind, ref, state := edge(i)
		if kind != blockerKindTodoDone || state != blockerStateActive {
			continue
		}
		target := targets[wireids.TodoID(ref)]
		out[todo] = append(out[todo], assistantwire.TodoActiveBlocker{Kind: assistantwire.TodoActiveBlockerKindTodoDone,
			TargetRef: ref, State: assistantwire.TodoBlockerState(state), TargetTitle: target.Title, TargetStatus: target.Status})
	}
	return out
}

// TodoDoneTargets is the to-dos the task-done edges name, unresolved, for ResolveBlockerTargets.
func TodoDoneTargets(n int, edge func(i int) (todo, kind, target, state string)) map[wireids.TodoID]todoview.BlockerTodo {
	targets := make(map[wireids.TodoID]todoview.BlockerTodo)
	for i := range n {
		if _, kind, ref, _ := edge(i); kind == blockerKindTodoDone && strings.TrimSpace(ref) != "" {
			targets[wireids.TodoID(ref)] = todoview.BlockerTodo{}
		}
	}
	return targets
}

// WaitsOnTasks reports whether wait is a dependency wait, the one blocked_by names.
func WaitsOnTasks(wait *assistantwire.CoreTaskWait) bool {
	return wait != nil && wait.Kind == assistantwire.TaskWaitKindDependency
}

// NameBlockedBy is wait with the tasks it is blocked by named (BlockedBy of read, the blockers the to-do list read, or
// of saved when it read none), a copy since waits can be shared between rows; wait itself when there is nothing to name.
func NameBlockedBy(wait *assistantwire.CoreTaskWait, read, saved []assistantwire.TodoActiveBlocker) *assistantwire.CoreTaskWait {
	if read == nil {
		read = saved
	}
	by := BlockedBy(read)
	if !WaitsOnTasks(wait) || len(by) == 0 {
		return wait
	}
	named := *wait
	named.BlockedBy = by
	return &named
}

// NameGateTargets puts on each task-done gate its task's title and status from targets (ResolveBlockerTargets), when the
// reader can see that task, and returns gates.
func NameGateTargets(gates []assistantwire.TaskGateRecord, targets map[wireids.TodoID]todoview.BlockerTodo) []assistantwire.TaskGateRecord {
	for i := range gates {
		if target := targets[wireids.TodoID(gates[i].Target)]; gates[i].Kind == blockerKindTodoDone && target.Status != "" {
			gates[i].TargetTitle, gates[i].TargetStatus = target.Title, target.Status
		}
	}
	return gates
}

// Dependents is the open tasks an active task-done edge names as waiting, once each in order: edge gives edge i's waiting
// task and kind, and open its title and whether it is still open (#26743).
func Dependents(n int, edge func(i int) (todo, kind string), open func(id string) (string, bool)) []assistantwire.TaskDependent {
	var out []assistantwire.TaskDependent
	for i := range n {
		id, kind := edge(i)
		title, ok := open(id)
		if kind != blockerKindTodoDone || !ok || slices.ContainsFunc(out, func(d assistantwire.TaskDependent) bool { return d.ID.String() == id }) {
			continue
		}
		out = append(out, assistantwire.TaskDependent{ID: assistantwire.TaskID(id), Title: assistantwire.TaskTitle(title)})
	}
	return out
}
