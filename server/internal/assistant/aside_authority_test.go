//go:build !assistant_shard || assistant_conversation

package assistant

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/devicewire"
	"github.com/nwverse/persona/server/internal/proto"
)

func TestAsideInheritsSourceVisibility(t *testing.T) {
	s, _ := asideService(t)
	policy := &assistantwire.ToolVisibilityPolicies{Sessions: []assistantwire.SessionToolVisibility{{
		AgentRef: assistantwire.SessionToolVisibility{}.AgentRef,
	}}}
	policy.Sessions[0].Machine = "server"
	policy.Sessions[0].Session = "main1"
	policy.Sessions[0].Denylist = []string{"agent_start", "kb_update"}
	s.toolVisibility.current.Store(policy)
	for _, id := range []string{"main1", "side1"} {
		tools := s.sessionMCPToolsSince(t.Context(), "server", id, true, false, "")
		for _, tool := range tools["tools"].([]proto.Tool) {
			if slices.Contains(policy.Sessions[0].Denylist, tool.Name) {
				t.Fatalf("%s discovered denied tool %s", id, tool.Name)
			}
		}
		res := s.mcpCall(t.Context(), "server", id, "kb_update", json.RawMessage(`{"path":"test","text":"no"}`), true)
		if !res.IsError {
			t.Fatalf("%s bypassed the source's tool restriction", id)
		}
	}
}

func TestAsidePermissionProofStaysBoundToCall(t *testing.T) {
	s, _ := asideService(t)
	s.mainPlansWait = false
	args := planArgs(false)
	proof := proto.SourcePermission{At: time.Now(), Session: "side1", Generation: "proc-1", Class: "prompting", Digest: proto.SourceCallDigest("task_plan", args)}
	ctx := devicewire.WithSourcePermission(t.Context(), proof)
	if !s.hasPlanSupervisionRole(ctx, "server", "side1") || s.planCallerCapabilityCeiling(ctx, "server", "side1") != planCapWorkspace {
		t.Fatal("side lost its dispatch role or permission limit")
	}
	if proof.Matches("main1", "task_plan", args) || proof.Matches("side1", "agent_start", args) || proof.Matches("side1", "task_plan", planArgs(true)) {
		t.Fatal("unrelated call acquired permission proof")
	}
}

func TestAsideRejectsUnverifiedCallerAndCrossSpace(t *testing.T) {
	s, _ := asideService(t)
	ctx := t.Context()
	args := json.RawMessage(`{"title":"must not run"}`)
	if res := s.mcpCallWithOrigin(ctx, "server", "side1", "todo_create", args, false, OriginAside); !res.IsError {
		t.Fatal("origin hint elevated an Agent")
	}
	if _, _, err := s.asideAuthority(ctx, "other", "side1", ""); err == nil {
		t.Fatal("wrong machine accepted")
	}
	s.originSet(ctx, "server", "side1", OriginAside, "health1", "")
	if res := s.mcpCallWithOrigin(ctx, "server", "side1", "todo_create", args, true, OriginAside); !res.IsError || todoCount(s) != 0 {
		t.Fatalf("cross-space call: %+v", res)
	}
}
