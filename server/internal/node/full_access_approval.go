package node

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"time"

	"github.com/nwverse/persona/server/internal/identity"
	"github.com/nwverse/persona/server/internal/proto"
)

// ownerFullAccessCommand requires manager-attested user provenance. A task may
// run with bypass permissions too; that alone does not authorize these overrides.
func (n *Node) ownerFullAccessCommand(session, cwd string, cfg proto.AssistantLark) bool {
	return cfg.Policy.FullAccessAutoApprove && !n.assistantLarkInvalid() && n.ownerFullAccessSession(session, cwd)
}

func (n *Node) ownerFullAccessSession(session, cwd string) bool {
	if n.state == nil ||
		!n.isAssistantSession(session) || n.guestOf(session) != nil || n.isRemoteRuntimeSession(session) ||
		n.gates().spaceSession(session) || identity.InSpace(cwd) {
		return false
	}
	mode, _ := n.modesOf(session)
	st, ok := n.state.get(session)
	return mode == proto.ModeBypass && ok && st.OriginKnown && !st.TaskExecution &&
		(st.Origin == "" || st.Origin == "user") && !identity.InSpace(st.Cwd)
}

// commandMentionsCredentials checks names only, never opening a credential file.
// Resolved aliases use the same path guard as Inbox credential protection.
func (n *Node) commandMentionsCredentials(command, cwd string) bool {
	words := strings.FieldsFunc(command, func(r rune) bool {
		return strings.ContainsRune(" \t\r\n\"'`;|&()<>=", r)
	})
	for _, word := range words {
		word = strings.ReplaceAll(strings.ReplaceAll(word, "${HOME}", n.home), "$HOME", n.home)
		name := strings.ToLower(filepath.Base(filepath.FromSlash(word)))
		if credentialName(name) || strings.HasSuffix(name, ".token") ||
			(strings.ContainsAny(word, "/\\") && n.inboxSecretPathDeniedIn(word, cwd)) {
			return true
		}
	}
	return false
}

func (n *Node) confirmSensitiveCommand(ctx context.Context, session, command string, ix proto.Interaction) (larkCheckOutcome, error) {
	ix.Kind, ix.ToolName, ix.Summary = proto.IxPermission, "Bash", command
	ix.AlwaysKeys = nil
	ix.ToolInput, _ = json.Marshal(map[string]string{"command": command})
	return n.confirmLark(ctx, session, ix, nil, true, "")
}

// confirmResolvedGateRequest holds this exact HTTP request at the proxy. No
// wildcard or session grant is minted for a shell script whose targets are unknown.
func (n *Node) confirmResolvedGateRequest(ctx context.Context, cfg proto.AssistantLark, session string, c larkCall) (proto.LarkLetThrough, bool) {
	now := time.Now().UTC()
	ix := proto.Interaction{ID: "ix_" + randHex(6), SessionID: session,
		Kind: proto.IxPermission, ToolName: cfg.Gates[c.Gate].Command,
		CreatedAt: now, ExpiresAt: now.Add(15 * time.Minute), WriteOperation: true,
		Summary: larkSummary(cfg.Gates, []larkCall{c})}
	if st, ok := n.state.get(session); ok {
		ix.Cwd = st.Cwd
	}
	ix.ToolInput, _ = json.Marshal(map[string]string{"method": c.Method, "path": c.Path, "query": c.Query, "body": c.Body})
	res, ok, err := n.ask(ctx, ix)
	if err != nil || !ok || res.Allow == nil || !*res.Allow || res.Pending || res.Cancel || res.Dismiss {
		return proto.LarkLetThrough{}, false
	}
	return proto.LarkLetThrough{Kind: proto.LarkThroughCard, InteractionID: ix.ID, AnsweredBy: res.AnsweredBy}, true
}
