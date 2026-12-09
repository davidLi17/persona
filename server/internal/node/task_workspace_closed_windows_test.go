package node

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nwverse/persona/server/internal/host"
	"github.com/nwverse/persona/server/internal/taskworkspace"
)

func TestClosedWorkspaceCleanupPreservesRenamedAndDetachedCommits(t *testing.T) {
	for _, mode := range []string{"renamed", "detached"} {
		t.Run(mode, func(t *testing.T) {
			home := workspaceTemp(t)
			engine := &workspaceReplacementHost{bareHost: bareHost{kind: host.Herdr}}
			n := &Node{home: home, dir: filepath.Join(home, ".persona"), state: newState(), hosts: host.NewRegistry(engine)}
			repo := workspaceRemote(t, "trunk")
			source := localWorkspaceSource(t, n, repo, "")
			plan := localWorkspacePlan(t, n, source, "")
			req := taskworkspace.Request{WorkspaceID: "ws_closed", OperationID: "op_closed", Plan: plan}
			ready := workspaceCall(t, n, "prepare", req)
			if ready.State != "ready" || ready.Error != nil {
				t.Fatal(ready)
			}
			root := ready.Repositories[0].Path
			if mode == "renamed" {
				workspaceGit(t, root, "switch", "-c", "completed/result")
			} else {
				workspaceGit(t, root, "checkout", "--detach")
			}
			workspaceGit(t, root, "commit", "--allow-empty", "-m", "Completed result")
			head := strings.TrimSpace(workspaceGit(t, root, "rev-parse", "HEAD"))
			if normal := workspaceCall(t, n, "inspect", req); normal.Error == nil || normal.Error.Code != "workspace_drift" {
				t.Fatal("ordinary inspection lost branch identity check", normal)
			}
			req.CheckIdle, req.ClosedCleanup = true, true
			if got := workspaceCall(t, n, "inspect", req); got.Error != nil || !got.IdleChecked {
				t.Fatal(got)
			}
			bad := req
			bad.Force = true
			if got := workspaceCall(t, n, "cleanup", bad); got.Error == nil || got.Error.Code != "invalid_input" {
				t.Fatal("closed cleanup accepted force", got)
			}
			if got := workspaceCall(t, n, "cleanup", req); got.State != "removed" || got.Error != nil {
				t.Fatal(got)
			}
			if _, err := os.Stat(root); !os.IsNotExist(err) {
				t.Fatal("closed checkout remains", err)
			}
			workspaceGit(t, repo, "show-ref", "--verify", "refs/heads/"+ready.Repositories[0].TaskBranch)
			refs := strings.TrimSpace(workspaceGit(t, repo, "for-each-ref", "--format=%(refname)", "--contains="+head, "refs/heads/"))
			if refs == "" {
				t.Fatal("committed result has no branch")
			}
			t.Logf("mode=%s clean checkout removed; commit remains in %s", mode, refs)
		})
	}
}
