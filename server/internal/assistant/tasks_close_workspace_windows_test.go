//go:build !assistant_shard || assistant_task

package assistant

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/assistant/repositorystore"
	"github.com/nwverse/persona/server/internal/db"
	repository "github.com/nwverse/persona/server/internal/repositorywire"
	"github.com/nwverse/persona/server/internal/rpc"
	"github.com/nwverse/persona/server/internal/taskworkspace"
	"github.com/nwverse/persona/server/internal/workspacenaming"
)

// Opt-in deployment check: the installed binary serves an isolated Node over
// stdio. A throwaway Manager database drives the real close/cleanup flow. The
// user's resident Node, credentials and task database are never contacted.
func TestWindowsDeployedTaskCloseWorkspace(t *testing.T) {
	binary := os.Getenv("PERSONA_TEST_RESOURCE_BINARY")
	if binary == "" {
		t.Skip("PERSONA_TEST_RESOURCE_BINARY not set")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	version, err := exec.CommandContext(ctx, binary, "version", "-v").CombinedOutput()
	if err != nil {
		t.Fatalf("deployed binary: %v: %s", err, version)
	}
	t.Logf("installed binary %s: %s", binary, strings.TrimSpace(string(version)))
	if want := os.Getenv("PERSONA_TEST_RESOURCE_VERSION"); want != "" && !strings.Contains(string(version), want) {
		t.Fatalf("installed binary is not the expected version %s", want)
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, binary, "node", "--stdio")
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		upper := strings.ToUpper(name)
		if !strings.HasPrefix(upper, "PERSONA_") && !strings.HasPrefix(upper, "JARVIS_") && upper != "HOME" && upper != "USERPROFILE" && upper != "CODEX_HOME" && upper != "CLAUDE_CONFIG_DIR" {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "USERPROFILE="+home, "HOME="+home, "PERSONA_HOME="+filepath.Join(home, ".persona"))
	cmd.Dir = home
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close(); _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	peer := rpc.New("resource-probe", in)
	go func() { _ = peer.Serve(ctx, out) }()
	database, err := db.Open(ctx, newMigratedDatabase(t, db.ManagerSet), db.ManagerSet)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	st := repositorystore.New(database)
	h := newWorkspaceTestHarness(t, st)
	h.f.devices[0].Home = home
	for _, method := range []string{"task.workspace.capabilities", "task.workspace.prepare", "task.workspace.inspect", "task.workspace.cleanup", "task.workspace.cancel"} {
		h.f.answerNode(method, func(_ string, raw json.RawMessage) (any, error) {
			var result json.RawMessage
			err := peer.Call(ctx, method, raw, &result)
			return result, err
		})
	}
	git := func(dir string, args ...string) string {
		t.Helper()
		result, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, result)
		}
		return strings.TrimSpace(string(result))
	}
	repo := filepath.Join(home, "source")
	if err := os.MkdirAll(repo, 0700); err != nil {
		t.Fatal(err)
	}
	git(repo, "init", "-b", "main")
	git(repo, "config", "user.name", "Example")
	git(repo, "config", "user.email", "me@example.com")
	deps := filepath.Join(repo, "web", "node_modules")
	if err := os.MkdirAll(deps, 0700); err != nil {
		t.Fatal(err)
	}
	for path, content := range map[string]string{".gitignore": "node_modules/\n", "web/package.json": "{}\n", "web/package-lock.json": "{\"lockfileVersion\":3}\n", "web/node_modules/keep.txt": "shared dependency"} {
		if err := os.WriteFile(filepath.Join(repo, path), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	git(repo, "add", ".")
	git(repo, "commit", "-m", "Source")
	var local taskworkspace.LocalSource
	if err := peer.Call(ctx, taskworkspace.LocalSourceMethod, taskworkspace.LocalSourceRequest{Cwd: repo}, &local); err != nil || local.Repository == nil {
		t.Fatal(local, err)
	}
	roots, branches, heads := map[string]string{}, map[string]string{}, map[string]string{}
	for _, id := range []string{"clean", "dirty", "cancelled", "renamed", "detached"} {
		now := time.Now().UTC()
		if err := database.CreateTodo(ctx, db.TodoRow{ID: id, Title: id, Origin: "chat", CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
		snapshot, err := repository.LocalSnapshot(h.s.managerIdentity(), id, *local.Repository)
		if err != nil {
			t.Fatal(err)
		}
		source := workspacenaming.Source{Manager: h.s.managerIdentity(), TodoID: id, MachineID: "box", Title: id, PlannedAt: now, Timezone: "UTC", Layout: repository.LayoutRoot, Rules: workspacenaming.Defaults(), Repositories: snapshot}
		var preview workspacenaming.Preview
		if err := peer.Call(ctx, "workspace.naming.resolve", source, &preview); err != nil || preview.Plan == nil {
			t.Fatal(preview, err)
		}
		op := "operation_" + id
		if _, err := st.SaveWorkspaceNamingPlan(ctx, id, op, 0, *preview.Plan); err != nil {
			t.Fatal(err)
		}
		ready, err := h.s.PrepareBackendWorkspace(ctx, id, op)
		if err != nil || ready.State != "ready" || ready.Error != nil {
			t.Fatal(ready, err)
		}
		root := ready.Repositories[0].Path
		roots[id], branches[id] = root, ready.Repositories[0].TaskBranch
		a, err := os.Stat(filepath.Join(root, "web", "node_modules", "keep.txt"))
		if err != nil {
			t.Fatal("deployed Node did not share dependencies", err)
		}
		b, err := os.Stat(filepath.Join(deps, "keep.txt"))
		if err != nil || !os.SameFile(a, b) {
			t.Fatal("deployed Node copied dependencies instead of linking", err)
		}
		if err := os.WriteFile(filepath.Join(root, "result.txt"), []byte(id), 0600); err != nil {
			t.Fatal(err)
		}
		if id != "dirty" {
			if id == "renamed" {
				git(root, "switch", "-c", "topic/completed")
			}
			if id == "detached" {
				git(root, "checkout", "--detach")
			}
			git(root, "add", ".")
			git(root, "commit", "-m", "Task result")
			heads[id] = git(root, "rev-parse", "HEAD")
		}
		if id == "cancelled" {
			if result, err := h.s.CancelBackendWorkspace(ctx, id, op); err != nil || result.State != "cancelled" {
				t.Fatal(result, err)
			}
		}
		var saved string
		if err := database.QueryRow(ctx, "UPDATE todos SET done_at=$1,done_by=$2 WHERE id=$3 RETURNING id", time.Now().UTC(), map[bool]string{true: "cancelled", false: "review"}[id == "cancelled"], id).Scan(&saved); err != nil {
			t.Fatal(err)
		}
	}
	h.s.cleanupClosedTaskWorkspaces(ctx, time.Now().UTC())
	for id, root := range roots {
		r, err := st.TaskWorkspace(ctx, id, "operation_"+id)
		if err != nil {
			t.Fatal(err)
		}
		_, statErr := os.Stat(root)
		if id == "dirty" {
			if r.State == "removed" || statErr != nil {
				t.Fatalf("dirty task removed: %+v %v", r, statErr)
			}
		} else if r.State != "removed" || !os.IsNotExist(statErr) {
			t.Fatalf("closed task checkout retained: %+v %v", r, statErr)
		}
		git(repo, "show-ref", "--verify", "refs/heads/"+branches[id])
		if id != "dirty" {
			refs := git(repo, "for-each-ref", "--format=%(refname)", "--contains="+heads[id], "refs/heads/")
			if refs == "" {
				t.Fatalf("committed task result lost its branch reference: %s", id)
			}
			t.Logf("task=%s result retained by %s", id, refs)
		}
		t.Logf("task=%s state=%s checkout_exists=%t branch_retained=%s", id, r.State, statErr == nil, branches[id])
	}
	if data, err := os.ReadFile(filepath.Join(deps, "keep.txt")); err != nil || string(data) != "shared dependency" {
		t.Fatal("shared source dependency changed", err)
	}
	t.Log("shared dependency still exists at the original location after the four clean checkouts were removed")
}
