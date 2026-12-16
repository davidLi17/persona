package node

import (
	"encoding/json"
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

func TestClosedWorkspaceExternalRemoval(t *testing.T) {
	for _, mode := range []string{"missing", "empty", "empty_cwd", "failed_missing", "registered", "content", "changed"} {
		t.Run(mode, func(t *testing.T) {
			home := workspaceTemp(t)
			engine := &workspaceReplacementHost{bareHost: bareHost{kind: host.Herdr}}
			n := &Node{home: home, dir: filepath.Join(home, ".persona"), state: newState(), hosts: host.NewRegistry(engine)}
			repo := workspaceRemote(t, "trunk")
			plan := localWorkspacePlan(t, n, localWorkspaceSource(t, n, repo, ""), "")
			req := taskworkspace.Request{WorkspaceID: "ws_closed", OperationID: "op_closed", Plan: plan}
			ready := workspaceCall(t, n, "prepare", req)
			if ready.Error != nil {
				t.Fatal(ready.Error)
			}
			root := ready.Repositories[0].Path
			if mode == "registered" {
				if err := os.Rename(root, root+".saved"); err != nil {
					t.Fatal(err)
				}
			} else {
				workspaceGit(t, repo, "worktree", "remove", "--", root)
			}
			if mode == "failed_missing" {
				path, journal := workspaceJournalAt(t, n, req.WorkspaceID)
				journal.State = "failed"
				journal.Identities = map[string]string{}
				journal.Repositories[0].State = "source_ready"
				journal.Error = taskworkspace.Failure("git_layout_mismatch", "worktree", req.OperationID, "local", root)
				journal.Repositories[0].Error = journal.Error
				data, err := json.Marshal(journal)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if mode != "missing" && mode != "failed_missing" {
				if err := os.Mkdir(root, 0700); err != nil {
					t.Fatal(err)
				}
			}
			keep := func() {
				if err := os.WriteFile(filepath.Join(root, "keep"), []byte("user"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "content" {
				keep()
			}
			if mode == "empty_cwd" {
				t.Chdir(root)
			}
			if mode != "failed_missing" {
				path, journal := workspaceJournalAt(t, n, req.WorkspaceID)
				journal.Uses = []string{"launch_unknown"}
				journal.Launch = &taskworkspace.Launch{UseID: "launch_unknown", SessionID: "unknown_session"}
				data, err := json.Marshal(journal)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
				ordinary := req
				ordinary.UseID = "launch_unknown"
				if got := workspaceCall(t, n, "release", ordinary); got.Error == nil || got.Error.Code != "worktree_in_use" {
					t.Fatal("ordinary release accepted an unknown launch", got)
				}
			}
			req.CheckIdle, req.ClosedCleanup = true, true
			observed := workspaceCall(t, n, "inspect", req)
			if mode == "registered" || mode == "content" {
				if observed.Error == nil {
					t.Fatal("unexpected successful inspection")
				}
			} else if observed.Error != nil || !observed.IdleChecked || mode != "failed_missing" && taskworkspace.ValidateReady(observed) != nil {
				t.Fatal(observed)
			}
			if mode == "failed_missing" {
				var attestation struct {
					CheckoutGone bool `json:"checkout_gone"`
				}
				data, _ := json.Marshal(observed)
				if err := json.Unmarshal(data, &attestation); err != nil || !attestation.CheckoutGone {
					t.Fatal("missing checkout has no fresh attestation", err)
				}
			}
			if mode == "changed" {
				keep()
			}
			if mode != "failed_missing" {
				release := req
				release.UseID = "launch_unknown"
				got := workspaceCall(t, n, "release", release)
				if mode == "missing" || mode == "empty" || mode == "empty_cwd" {
					if got.Error != nil || len(got.Uses) != 0 || got.Launch != nil {
						t.Fatal("absent checkout retained stale launch", got)
					}
				} else if got.Error == nil {
					t.Fatal("unsafe launch release", got)
				}
			}
			got := workspaceCall(t, n, "cleanup", req)
			if mode == "missing" || mode == "empty" || mode == "empty_cwd" || mode == "failed_missing" {
				if got.State != "removed" || got.Error != nil || got.Cleanup == nil || !got.Cleanup.Removed {
					t.Fatal(got)
				}
				workspaceGit(t, repo, "show-ref", "--verify", "refs/heads/"+ready.Repositories[0].TaskBranch)
			} else if got.State == "removed" || got.Error == nil {
				t.Fatal(got)
			}
			if mode != "missing" && mode != "failed_missing" {
				if _, err := os.Stat(root); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "content" || mode == "changed" {
				if b, err := os.ReadFile(filepath.Join(root, "keep")); err != nil || string(b) != "user" {
					t.Fatal("lost content")
				}
			}
		})
	}
}
