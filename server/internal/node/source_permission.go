package node

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
)

// sourcePermission captures mode while the node handles the originating call.
// A claimed session id alone is insufficient: the socket must descend from the
// live process that owns that session. Unsupported/ambiguous runtimes state none.
func (n *Node) sourcePermission(c net.Conn, session, name string, args json.RawMessage) proto.SourcePermission {
	// The plugin peer reader also supports Windows AF_UNIX process IDs.
	// Keep the legacy peerPID fallbacks unchanged for unrelated callers.
	pid, err := ccPluginPeerPID(c)
	if err != nil {
		if name == "persona_settings" {
			n.logf("🚀lhg[full_access][来源证明] session=%s tool=%s peer_error=%v", short(session), name, err)
		}
		return proto.SourcePermission{}
	}
	pids := lineage(pid, parentPID)
	proof := n.sourcePermissionIn(pids, session, name, args)
	if name == "persona_settings" {
		n.logf("🚀lhg[full_access][来源证明] session=%s tool=%s peer_pid=%d lineage=%v class=%s valid=%t", short(session), name, pid, pids, proof.Class, proof.Valid())
	}
	return proof
}

func (n *Node) sourcePermissionIn(pids []int, session, name string, args json.RawMessage) proto.SourcePermission {
	toolConfirmation := false
	switch name {
	case "agent_send", "a2a_send", "report_to_supervisor", "task_review", "task_plan", "task_retry", "conversation_send":
	default:
		// Persona's tool cards also need live permission evidence. Only an
		// attested owner-opened local Assistant can receive this extra proof.
		if !n.ownerFullAccessSession(session, "") {
			return proto.SourcePermission{}
		}
		toolConfirmation = true
	}
	if session == "" {
		return proto.SourcePermission{}
	}
	live := n.liveClaudes()
	liveByPID := make(map[int]claudeProc, len(live))
	for _, c := range live {
		if c.Spare || c.SessionID == "" {
			continue
		}
		liveByPID[c.pid] = c
	}
	for _, pid := range pids {
		if c, ok := n.liveClaudeForPID(pid); ok {
			// Direct lookup checks pid's own CLAUDE_CONFIG_DIR first, so prefer it over
			// a global scan entry if the scan missed a custom profile or wrapper binary.
			liveByPID[pid] = c
		}
	}
	// The nearest known Agent owns the socket's words. A nested Agent must not
	// name its more privileged parent and inherit that parent's class.
	roots := n.localAssistantRoots()
	ambiguous := map[int]bool{}
	for pid, c := range liveByPID {
		if id, ok := roots[pid]; ok && id != c.SessionID {
			ambiguous[pid] = true
			continue
		}
		roots[pid] = c.SessionID
	}
	nearest := ""
	for _, pid := range pids {
		if ambiguous[pid] {
			return proto.SourcePermission{}
		}
		if id, ok := roots[pid]; ok {
			nearest = id
			break
		}
	}
	if nearest != session {
		return proto.SourcePermission{}
	}
	evidence := proto.SourcePermission{At: time.Now().UTC(), Session: session, Digest: proto.SourceCallDigest(name, args)}
	n.mu.Lock()
	p := n.procs[session]
	managed := p != nil && (p.agent == "claude" || toolConfirmation && p.agent == "codex") && p.cmd != nil && p.cmd.Process != nil && slices.Contains(pids, p.cmd.Process.Pid) && !p.born.IsZero()
	n.mu.Unlock()
	if managed && p.settingsMu.TryLock() {
		select {
		case <-p.exited:
		default:
			p.mu.Lock()
			evidence.Class = permissionClass(p.mode)
			p.mu.Unlock()
			if p.agent == "codex" {
				// App-server processes receive permissions per turn, not in p.mode.
				mode, _ := n.modesOf(session)
				evidence.Class = permissionClass(mode)
			}
			evidence.Generation = fmt.Sprintf("%d/%d", p.cmd.Process.Pid, p.born.UnixNano())
		}
		p.settingsMu.Unlock()
	}
	if managed {
		if evidence.Valid() {
			return evidence
		}
		return proto.SourcePermission{}
	}
	for _, pid := range pids {
		c, ok := liveByPID[pid]
		if !ok || c.SessionID != session {
			continue
		}
		mark := sourceGeneration(c.pid)
		if !sourceRegistryMatches(c, mark) {
			continue
		}
		evidence.Class = permissionClass(peerSessionModeAt(context.Background(), n, c, session))
		evidence.Generation = fmt.Sprintf("%d/%s", c.pid, mark)
		// Recheck after reading the transcript: never attest a reused process id.
		if evidence.Valid() && sourceGeneration(c.pid) == mark {
			return evidence
		}
	}
	return proto.SourcePermission{}
}

func permissionClass(mode string) string {
	switch mode {
	case "bypassPermissions":
		return peerModeBypass
	case "default", "acceptEdits", "auto", "dontAsk":
		return peerModePrompting
	}
	return ""
}

func (n *Node) putSourcePermission(c net.Conn, params map[string]any, session, name string, args json.RawMessage) {
	if p := n.sourcePermission(c, session, name, args); p.Valid() {
		params["source_permission"] = p
	}
}

type sourceDeliveryKey struct{}

// Only session.source_send sets this context; ordinary session.send ignores any
// claimed class, including through an older devices manager.
func withSourceDelivery(ctx context.Context, params json.RawMessage) context.Context {
	var p struct {
		Source proto.SourcePermission `json:"source_permission"`
	}
	if json.Unmarshal(params, &p) == nil && p.Source.Valid() {
		return context.WithValue(ctx, sourceDeliveryKey{}, p.Source.Class)
	}
	return ctx
}

// Registry data must describe this process generation, not a file left by a
// previous holder of the PID. macOS Claude registries do not expose a comparable
// procStart, so require a file written after the kernel creation timestamp.
func sourceRegistryMatches(c claudeProc, mark string) bool {
	if mark == "" {
		return false
	}
	if strings.HasPrefix(mark, "darwin:") {
		var sec, usec int64
		if _, err := fmt.Sscanf(mark, "darwin:%d:%d", &sec, &usec); err != nil {
			return false
		}
		st, err := os.Stat(filepath.Join(c.dir, strconv.Itoa(c.pid)+".json"))
		return err == nil && !st.ModTime().Before(time.Unix(sec, usec*1000))
	}
	return c.ProcStart != "" && claudeFileStart(c.ProcStart) == mark
}
