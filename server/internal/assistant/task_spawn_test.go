//go:build !assistant_shard || assistant_task

package assistant

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/nwverse/persona/server/internal/prompts"
	"github.com/nwverse/persona/server/internal/proto"
)

func spawnFixture(t *testing.T, launcher, mode string) (*Service, *fakeHub, Todo) {
	t.Helper()
	return spawnFixtureOn(t, launcher, mode, nil)
}

func spawnFixtureOn(t *testing.T, launcher, mode string, store Store) (*Service, *fakeHub, Todo) {
	t.Helper()
	s, f := newQuietServiceOn(t, store)
	// Install metadata before any asynchronous dispatch starts using the hub.
	s.hub = &taskHandoffTestHub{fakeHub: f, info: map[string]proto.NodeInfo{"box": {Executable: "/test/persona-node"}}}
	todo := startTaskLeader(t, s, f)
	// Model an ordinary supervised Worker, including historical task sources.
	s.todos.mu.Lock()
	s.todos.todos[todo.ID].Agents[0].Source = "manual"
	s.todos.mu.Unlock()
	f.launcherList = []proto.Launcher{{Name: launcher, Agent: launcher}}
	f.setSessions("box", proto.Session{MachineID: "box", SessionID: "s1", Agent: launcher, Launcher: launcher,
		Cwd: "/code/app", PermissionMode: mode, Status: proto.StatusWorking})
	return s, f, todo
}

const spawnArgs = `{"title":"Check the regression","prompt":"Inspect the tests and return the command and result."}`

func TestTaskSpawnRefusesWorkersWithoutStartingSessions(t *testing.T) {
	for _, source := range []string{"manual", sourceLeader, sourceWorker, "spawned"} {
		t.Run(source, func(t *testing.T) {
			s, f, todo := spawnFixture(t, "codex", "plan")
			s.todos.mu.Lock()
			s.todos.todos[todo.ID].Agents[0].Source = source
			s.todos.mu.Unlock()
			before := todoNow(s, todo.ID)
			starts := len(startsOf(f))
			for _, args := range []string{spawnArgs, `{}`, `{"title":"x","prompt":"x","model":"other"}`} {
				res := s.mcpCall(t.Context(), "box", "s1", "task_spawn", json.RawMessage(args), false)
				if !res.IsError || len(res.Content) != 1 || res.Content[0].Text != workerTaskSpawnRefusal {
					t.Fatalf("expected exact Worker refusal, got %+v", res)
				}
				if len(startsOf(f)) != starts || !reflect.DeepEqual(todoNow(s, todo.ID), before) {
					t.Fatal("refused spawn started a session or changed the task")
				}
			}
			if toolListed(s.sessionMCPTools(t.Context(), "box", "s1", false, false), "task_spawn") {
				t.Fatal("Worker tool discovery still offers task_spawn")
			}
		})
	}
}

func TestTaskSpawnRefusalKeepsOwnTools(t *testing.T) {
	s, f, todo := spawnFixture(t, "codex", "plan")
	s.mcpCall(t.Context(), "box", "s1", "task_spawn", json.RawMessage(spawnArgs), false)
	tools := s.sessionMCPTools(t.Context(), "box", "s1", false, false)
	for _, name := range []string{"todo_decisions", "todo_decision_add", "report_to_supervisor"} {
		if !toolListed(tools, name) {
			t.Fatalf("Worker lost %s", name)
		}
	}
	res := s.mcpCall(t.Context(), "box", "s1", "report_to_supervisor", json.RawMessage(`{"kind":"progress","phase":"working","text":"Continuing in this session"}`), false)
	if res.IsError {
		t.Fatalf("supervisor report failed after spawn refusal: %+v", res)
	}

	if len(startsOf(f)) != 1 || len(todoNow(s, todo.ID).Agents) != 1 {
		t.Fatal("own tool calls started another Worker")
	}
}

func TestNativeSidecarAncestryAloneDoesNotLinkATodo(t *testing.T) {
	s, _, todo := spawnFixture(t, "codex", "plan")
	s.autoLinkTodos("box", []proto.Session{{SessionID: "sidecar", Agent: "codex", IsSubagent: true,
		ParentSessionID: "s1", RootSessionID: "s1", Cwd: "/code/app"}})
	if len(onlyTodo(s).Agents) != 1 {
		t.Fatal("display ancestry silently became task membership")
	}
	s.autoLinkTodos("box", []proto.Session{{SessionID: "tracked", Agent: "codex",
		SpawnFrom: todo.ID + "@box/s1", Cwd: "/code/app"}})
	if a := onlyTodo(s).Agents; len(a) != 2 || a[1].Source != "spawned" || a[1].Via != "box/s1" {
		t.Fatalf("explicit spawned marker was not attributed: %+v", a)
	}
}

func TestGoldenTaskHandoff(t *testing.T) {
	golden(t, "task_handoff", prompts.RenderTaskHandoff(prompts.TaskHandoff{MCP: true}))
}
