//go:build !assistant_shard || assistant_task

package assistant

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	repository "github.com/nwverse/persona/server/internal/repositorywire"
	"github.com/nwverse/persona/server/internal/taskworkspace"
	"github.com/nwverse/persona/server/internal/workspacenaming"
)

type closedWorkspaceStore struct{ *containerWorkspaceMemStore }

func (s *closedWorkspaceStore) ExpiredWorkspaceHeads(context.Context, string, time.Time) (map[string]string, error) {
	heads := map[string]string{}
	for todo, op := range s.heads {
		if s.workspaces[op].State != "removed" {
			heads[todo] = op
		}
	}
	return heads, nil
}

func (s *closedWorkspaceStore) MutateTaskWorkspace(ctx context.Context, todo, op string, rev int64, action, use string, cutoff ...time.Time) (*taskworkspace.Record, error) {
	if action != "cleanup" {
		return s.containerWorkspaceMemStore.MutateTaskWorkspace(ctx, todo, op, rev, action, use, cutoff...)
	}
	r := s.workspaces[op]
	if len(cutoff) != 1 || r.Revision != rev || len(r.Uses) != 0 {
		return nil, taskworkspace.Failure("worktree_in_use", "cleanup", op, "", "")
	}
	r.State = "cleaning"
	r.Revision++
	return cloneWorkspaceRecord(r), nil
}

func TestClosedWorkspaceReconcilesExternalRemoval(t *testing.T) {
	for _, mode := range []string{"ready_missing", "ready_empty", "failed_missing", "content"} {
		t.Run(mode, func(t *testing.T) {
			st := &closedWorkspaceStore{newContainerWorkspaceMemStore()}
			f := newFakeHub().withMachine()
			s := newKBServiceOn(t, f, st)
			local := repository.LocalCheckout{CommonDir: filepath.Join(t.TempDir(), ".git"), Commit: strings.Repeat("a", 40)}
			snapshot, err := repository.LocalSnapshot(s.managerIdentity(), "closed", repository.PreparationRepository{RepoID: "local", DirectoryAlias: "source", RequestedRef: repository.RequestedRef{Kind: "branch", Value: "main"}, Local: &local})
			if err != nil {
				t.Fatal(err)
			}
			preview := workspacenaming.Resolve(workspacenaming.Source{Manager: s.managerIdentity(), TodoID: "closed", MachineID: "server", Title: "Closed task", PlannedAt: time.Now(), Timezone: "UTC", Layout: repository.LayoutRoot, Rules: workspacenaming.Defaults(), Repositories: snapshot}, workspacenaming.NodeContext{Home: t.TempDir()})
			if preview.Plan == nil {
				t.Fatal(preview)
			}
			plan := *preview.Plan
			p := plan.Repositories[0]
			r := &taskworkspace.Record{SchemaVersion: 1, WorkspaceID: "ws_closed", OperationID: "op_closed", NodeOperationID: "op_closed", Plan: plan, InputDigest: taskworkspace.InputKey(plan), Revision: 3, State: "ready", Uses: []string{"launch_stopped"}, Repositories: []taskworkspace.Instance{{RepoID: p.RepoID, Input: snapshot.Repositories[0], Path: p.AbsolutePath, RelativePath: p.RelativePath, CommonDir: local.CommonDir, TaskBranch: p.TaskBranch, ResolvedRef: "refs/heads/main", ResolvedCommit: local.Commit, State: "ready"}}}
			if mode == "failed_missing" {
				r.State, r.Revision, r.Uses = "failed", 2, nil
				r.Repositories[0].State = "source_ready"
				r.Error = taskworkspace.Failure("git_layout_mismatch", "worktree", r.OperationID, p.RepoID, p.AbsolutePath)
			}
			st.heads["closed"], st.workspaces[r.OperationID] = r.OperationID, r
			inspections, releases, cleanups := 0, 0, 0
			f.answerNode(taskworkspace.MethodPrefix+"inspect", func(_ string, raw json.RawMessage) (any, error) {
				inspections++
				var req taskworkspace.Request
				if err := json.Unmarshal(raw, &req); err != nil {
					t.Fatal(err)
				}
				obs := cloneWorkspaceRecord(r)
				obs.Error = nil
				obs.Launch = &taskworkspace.Launch{UseID: "launch_stopped", SessionID: "stopped"}
				if mode == "content" || !req.ClosedCleanup {
					obs.Error = taskworkspace.Failure("identity_mismatch", "inspect", r.OperationID, p.RepoID, p.AbsolutePath)
					return obs, nil
				}
				obs.IdleChecked = req.CheckIdle
				// Match the Node's fresh no-checkout attestation, including a failed preparation.
				data, _ := json.Marshal(obs)
				var reply map[string]any
				_ = json.Unmarshal(data, &reply)
				reply["checkout_gone"] = true
				return reply, nil
			})
			f.answerNode(taskworkspace.MethodPrefix+"release", func(_ string, raw json.RawMessage) (any, error) {
				releases++
				var req taskworkspace.Request
				if err := json.Unmarshal(raw, &req); err != nil {
					t.Fatal(err)
				}
				obs := cloneWorkspaceRecord(r)
				if !req.ClosedCleanup || !req.CheckIdle {
					obs.Error = taskworkspace.Failure("worktree_in_use", "release", r.OperationID, p.RepoID, p.AbsolutePath)
				}
				return obs, nil
			})
			f.answerNode(taskworkspace.MethodPrefix+"cleanup", func(_ string, raw json.RawMessage) (any, error) {
				cleanups++
				obs := cloneWorkspaceRecord(r)
				obs.State, obs.Error = "removed", nil
				obs.Cleanup = &taskworkspace.CleanupResult{Removed: true}
				return obs, nil
			})
			s.cleanupClosedTaskWorkspaces(t.Context(), time.Now())
			got := st.workspaces[r.OperationID]
			if mode == "content" {
				if got.State == "removed" || releases != 0 || cleanups != 0 {
					t.Fatal("content reached cleanup", got, releases, cleanups)
				}
				return
			}
			if got.State != "removed" || got.Cleanup == nil || !got.Cleanup.Removed || len(got.Uses) != 0 || cleanups != 1 {
				t.Fatalf("first pass retained %s: state=%s uses=%v inspections=%d releases=%d cleanups=%d retries=%+v", mode, got.State, got.Uses, inspections, releases, cleanups, s.workspaceCleanup.retries)
			}
			s.cleanupClosedTaskWorkspaces(t.Context(), time.Now())
			if cleanups != 1 {
				t.Fatal("removed workspace retried")
			}
		})
	}
}
