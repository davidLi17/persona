package node

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
)

func ownerAutoApproveNode(t *testing.T, origin string, auth bool) (*Node, *fakeHub, string) {
	t.Helper()
	n, fh, _, cwd := newBypassScriptPolicyTestNode(t, proto.CommandGatePolicy{FullAccessAutoApprove: true}, proto.ModeBypass, auth)
	st, _ := n.state.get(testThread)
	st.Origin, st.OriginKnown, st.Cwd, st.RuntimeAssistant = origin, true, cwd, true
	n.state.put(testThread, st)
	t.Cleanup(func() { n.gates().close() })
	return n, fh, cwd
}

func checkOwnerCommand(t *testing.T, n *Node, cwd, command string) larkCheckOutcome {
	t.Helper()
	out, err := n.larkCheckOutcome(context.Background(), testThread, cwd, command,
		proto.Interaction{SessionID: testThread, Cwd: cwd, ExpiresAt: time.Now().Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestOwnerFullAccessMainAndManualCommands(t *testing.T) {
	needsLarkGate(t)
	for _, origin := range []string{"", "user"} {
		t.Run("origin_"+origin, func(t *testing.T) {
			n, fh, cwd := ownerAutoApproveNode(t, origin, false)
			for _, command := range []string{
				`ol POST /conversations/c1/messages '{"text":"test"}'`,
				`ol DELETE /messages/m1`,
				`lark-cli im +messages-send --chat-id oc_test --text test`,
			} {
				if out := checkOwnerCommand(t, n, cwd, command); out.decision != "allow" || len(fh.interactions()) != 0 {
					t.Fatalf("%s: %+v, cards=%d", command, out, len(fh.interactions()))
				}
			}
		})
	}
}

func TestOwnerFullAccessExcludedConversations(t *testing.T) {
	for _, kind := range []string{"task", "inbox", "spawned", "extension", "space", "guest", "remote", "unknown", "scheduled_turn", "default", "switch_off"} {
		t.Run(kind, func(t *testing.T) {
			n, fh, cwd := ownerAutoApproveNode(t, "user", false)
			st, _ := n.state.get(testThread)
			switch kind {
			case "space":
				n.gates().markSpace(testThread)
			case "guest":
				st.Guest = []string{"kb_search"}
			case "remote":
				n.gates().markRemote(testThread)
			case "unknown":
				st.OriginKnown = false
			case "scheduled_turn":
				st.TaskExecution = true
			case "default":
				n.persistModes(testThread, proto.ModeDefault, "")
				st.AppMode = proto.ModeDefault
			case "switch_off":
				n.larkCfg.Policy.FullAccessAutoApprove = false
			default:
				st.Origin = kind
			}
			n.state.put(testThread, st)
			out := checkOwnerCommand(t, n, cwd, `ol POST /conversations/c1/messages '{"text":"test"}'`)
			if out.decision == "allow" || (kind != "inbox" && len(fh.interactions()) != 1) {
				t.Fatalf("%s: %+v, cards=%d", kind, out, len(fh.interactions()))
			}
		})
	}
}

func TestOwnerFullAccessCredentialReadsAsk(t *testing.T) {
	for _, command := range []string{
		`cat ~/.ssh/id_ed25519`, `cat ~/.persona/dsh-runtime.token`, `cat ~/.lark-cli/config.json`, `echo $EXAMPLE_TOKEN`,
		`ol GET '/conversations/c1/messages?file=~/.ssh/id_ed25519'`,
		`ol POST /conversations/c1/messages '{}' && cat ~/.ssh/id_ed25519`,
	} {
		t.Run(command, func(t *testing.T) {
			n, fh, cwd := ownerAutoApproveNode(t, "user", false)
			out := checkOwnerCommand(t, n, cwd, command)
			if out.decision != "deny" || !out.userDenied || len(fh.interactions()) != 1 {
				t.Fatalf("credential read must ask before the fake user's refusal: %+v cards=%d", out, len(fh.interactions()))
			}
		})
	}
}

func TestOwnerFullAccessReadHookAsks(t *testing.T) {
	n, fh, cwd := ownerAutoApproveNode(t, "user", false)
	toolInput, _ := json.Marshal(map[string]string{"file_path": filepath.Join(n.home, ".ssh", "id_ed25519")})
	input, _ := json.Marshal(hookInput{SessionID: testThread, Cwd: cwd, HookEventName: "PreToolUse", ToolName: "Read",
		ToolInput: toolInput})
	_, err := n.handleHook(context.Background(), sockRequest{Input: input})
	if err != nil || len(fh.interactions()) != 1 {
		t.Fatalf("Read hook = %v, cards=%d", err, len(fh.interactions()))
	}
}

func TestOwnerFullAccessUnboundProxyWriteAsks(t *testing.T) {
	n, fh, cwd := ownerAutoApproveNode(t, "user", true)
	api := newFakeAPI(t)
	n.larkCfg.Gates[0].Env["EXAMPLE_BASE"] = api.URL
	out := checkOwnerCommand(t, n, cwd, `for c in c1 c2; do ol POST /conversations/$c/messages '{"text":"test"}'; done`)
	if out.decision != "allow" || len(fh.interactions()) != 0 {
		t.Fatalf("script must reach the proxy without any wildcard grant: %+v cards=%d", out, len(fh.interactions()))
	}
	base, release, err := n.gates().open("ol", testThread)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	status, _ := send(t, "POST", base+"/api/v1/conversations/c1/messages?target=test", `{"text":"test"}`)
	if status != http.StatusForbidden || len(fh.interactions()) != 1 || len(api.requests()) != 0 {
		t.Fatalf("refused exact request: status=%d cards=%d sent=%d", status, len(fh.interactions()), len(api.requests()))
	}
	fh.answer = func(proto.Interaction) proto.Resolution { return proto.Resolution{Allow: boolp(true)} }
	status, _ = send(t, "POST", base+"/api/v1/conversations/c2/messages?target=test", `{"text":"test"}`)
	if status != http.StatusOK || len(fh.interactions()) != 2 || len(api.requests()) != 1 {
		t.Fatalf("approved exact request: status=%d cards=%d sent=%d", status, len(fh.interactions()), len(api.requests()))
	}
}

func TestOwnerFullAccessParsedProxyWriteSkipsCard(t *testing.T) {
	n, fh, cwd := ownerAutoApproveNode(t, "user", true)
	api := newFakeAPI(t)
	n.larkCfg.Gates[0].Env["EXAMPLE_BASE"] = api.URL
	out := checkOwnerCommand(t, n, cwd, `ol POST /conversations/c1/messages '{"text":"test"}'`)
	if out.decision != "allow" {
		t.Fatalf("parsed request = %+v", out)
	}
	base, release, err := n.gates().open("ol", testThread)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	status, _ := send(t, "POST", base+"/api/v1/conversations/c1/messages", `{"text":"test"}`)
	if status != http.StatusOK || len(fh.interactions()) != 0 || len(api.requests()) != 1 {
		t.Fatalf("status=%d cards=%d sent=%d", status, len(fh.interactions()), len(api.requests()))
	}
}

func TestOwnerFullAccessExplicitDenyStaysDenied(t *testing.T) {
	n, fh, cwd := ownerAutoApproveNode(t, "user", false)
	n.larkCfg.Gates[0].Rules = append([]proto.LarkRule{{Method: "DELETE", Path: "**", Action: "deny"}}, n.larkCfg.Gates[0].Rules...)
	if out := checkOwnerCommand(t, n, cwd, `ol DELETE /messages/m1`); out.decision != "deny" || len(fh.interactions()) != 0 {
		t.Fatalf("explicit deny changed: %+v cards=%d", out, len(fh.interactions()))
	}
}

func TestOwnerFullAccessToolPermissionProvenance(t *testing.T) {
	for _, agent := range []string{"claude", "codex"} {
		t.Run(agent, func(t *testing.T) {
			n, _, _ := ownerAutoApproveNode(t, "user", false)
			p := n.procs[testThread]
			p.agent, p.mode, p.born = agent, proto.ModeBypass, time.Now()
			if agent == "codex" {
				p.mode = "" // Native Codex stores mode on the session, not on the process.
			}
			p.cmd = &exec.Cmd{Process: &os.Process{Pid: os.Getpid()}}
			args := json.RawMessage(`{"action":"set","key":"assistant.notes","value":"test"}`)
			if proof := n.sourcePermissionIn([]int{os.Getpid()}, testThread, "persona_settings", args); !proof.Matches(testThread, "persona_settings", args) || proof.Class != peerModeBypass {
				t.Fatalf("live tool proof = %+v", proof)
			}
			st, _ := n.state.get(testThread)
			st.Origin = "task"
			n.state.put(testThread, st)
			if proof := n.sourcePermissionIn([]int{os.Getpid()}, testThread, "persona_settings", args); proof.Valid() {
				t.Fatalf("task inherited tool proof: %+v", proof)
			}
		})
	}
}
