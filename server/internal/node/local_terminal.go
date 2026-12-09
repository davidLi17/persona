package node

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"slices"
	"time"

	"github.com/nwverse/persona/server/internal/host"
	"github.com/nwverse/persona/server/internal/i18n"
	"github.com/nwverse/persona/server/internal/proto"
)

var terminalOpenRollouts = scanOpenRollouts

type terminalCallerKey struct{}

func terminalContextInstance(ctx context.Context) string {
	s, _ := ctx.Value(terminalCallerKey{}).(string)
	return s
}

// localTerminalCaller resolves a caller using kernel identity and the live host, never request environment.
func (n *Node) localTerminalCaller(ctx context.Context, c net.Conn, req sockRequest) (string, string) {
	pid, err := ccPluginPeerPID(c)
	if err != nil || pid <= 1 {
		return "", ""
	}
	return n.localTerminalOf(ctx, verifiedTerminalLineage(pid), req.SessionID, req.Pane)
}

func (n *Node) localTerminalOf(ctx context.Context, line []int, claimed, pane string) (string, string) {
	if n.state == nil || n.state.isLoading() || n.terminalTaskStarts.Load() != 0 {
		return "", ""
	}
	n.state.mu.Lock()
	ready := n.state.authorityLoaded
	for _, st := range n.state.Sessions {
		if st.SupervisedPending {
			ready = false
			break
		}
	}
	n.state.mu.Unlock()
	if !ready || len(line) == 0 {
		return "", ""
	}
	n.mu.Lock()
	agents := make(map[string]host.Agent, len(n.agents))
	for id, a := range n.agents {
		agents[id] = a
	}
	n.mu.Unlock()
	found, instance := "", ""
	for id, a := range agents {
		if a.PaneID == "" || a.ForegroundPID <= 1 || !slices.Contains(line, a.ForegroundPID) {
			continue
		}
		if a.ParentPaneID != "" {
			continue
		}
		if a.Agent != "claude" && a.Agent != "codex" {
			continue
		}
		start := procStartMarkOf(a.ForegroundPID)
		if start == "" || !n.paneMatchesHostProcesses(ctx, a.PaneID, line) {
			continue
		}
		if st, ok := n.state.get(id); ok && (st.SupervisedTask || st.TaskID != "" || st.IsSubagent || st.ParentSessionID != "" || st.Origin != "" && st.Origin != "user") {
			continue
		}
		// A durable pre-launch receipt also excludes a Codex whose public thread ID does not exist yet.
		pending := false
		n.state.mu.Lock()
		for _, st := range n.state.Sessions {
			if st.SupervisedTask && st.Pane != "" && st.Pane == a.PaneID {
				pending = true
				break
			}
		}
		n.state.mu.Unlock()
		if pending {
			continue
		}
		// An inner process may not escape an ancestor's supervised session.
		blocked := false
		for parentID, parentAgent := range agents {
			if !slices.Contains(line, parentAgent.ForegroundPID) {
				continue
			}
			if st, ok := n.state.get(parentID); ok && (st.SupervisedTask || st.TaskID != "" || st.IsSubagent) {
				blocked = true
				break
			}
		}

		if blocked || n.guestOf(id) != nil {
			continue
		}
		bound := false
		if a.Agent == "claude" {
			live, ok := n.liveClaudeForPID(a.ForegroundPID)
			bound = ok && live.SessionID == id
		} else {
			// The kernel's open-file table binds this exact process to one rollout. Pane/environment metadata only locates it.
			n.mu.Lock()
			cached := n.codexPanePIDs[a.PaneID]
			n.mu.Unlock()
			anchor := cached.pid == a.ForegroundPID && cached.start == start
			if !anchor && n.codices != nil {
				n.codices.mu.Lock()
				anchor = n.codices.byPanePID[a.PaneID] == a.ForegroundPID && n.codices.byPanePIDStart[a.PaneID] == start
				n.codices.mu.Unlock()
			}
			if src, ok := n.codexSource(id); anchor && ok && src.path != "" {
				held, complete := terminalOpenRollouts([]codexProcess{{pid: a.ForegroundPID}})
				paths := held[a.ForegroundPID]
				bound = complete && len(paths) == 1 && proto.NodeSame(paths[0], src.path)
			}
		}
		if !bound || procStartMarkOf(a.ForegroundPID) != start {
			continue
		}
		if found != "" && found != id {
			return "", ""
		}
		found = id
		instance = fmt.Sprintf("%x", sha256.Sum256([]byte(id+"\x00"+a.PaneID+"\x00"+fmt.Sprint(a.ForegroundPID)+"\x00"+start)))
	}
	if found != "" && ((claimed != "" && claimed != found) || (pane != "" && pane != agents[found].PaneID)) {
		return "", ""
	}
	return found, instance
}

func (n *Node) terminalInstance(ctx context.Context, id string) string {
	n.mu.Lock()
	a, ok := n.agents[id]
	n.mu.Unlock()
	if !ok {
		return ""
	}
	_, instance := n.localTerminalOf(ctx, []int{a.ForegroundPID}, id, a.PaneID)
	return instance
}

// state.load already waits for preceding state.put writes to reach durable storage.
// Reuse that barrier and verify the stored provenance before any task process can load MCP.
func (n *Node) confirmSupervisedDispatch(ctx context.Context, id string) error {
	if n.peer == nil {
		return fmt.Errorf("supervised terminal start has no durable state connection")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var out struct {
		Sessions map[string]sessionState `json:"sessions"`
	}
	if err := n.peer.Call(ctx, "state.load", map[string]any{}, &out); err != nil {
		return fmt.Errorf("confirm supervised terminal provenance: %w", err)
	}
	local, known := n.state.get(id)
	stored, exists := out.Sessions[id]
	if !known || !exists || !stored.SupervisedTask || stored.Pane != local.Pane || stored.SupervisedPending != local.SupervisedPending {
		return fmt.Errorf("supervised terminal provenance was not durably recorded")
	}
	return nil
}

func (n *Node) terminalUnavailable(ctx context.Context) error {
	return refusal("terminal_instance_unavailable", i18n.T(i18n.From(ctx), "assistant-terminal.unavailable"), nil)
}
func (n *Node) terminalBusy(ctx context.Context) error {
	return refusal("terminal_instance_busy", i18n.T(i18n.From(ctx), "assistant-terminal.busy"), nil)
}

func terminalParent(line []int) func(int) (int, error) {
	return func(pid int) (int, error) {
		for i, p := range line {
			if p == pid && i+1 < len(line) {
				return line[i+1], nil
			}
		}
		return 0, errNoPeer
	}
}

// A formal terminal task never inherits an assistant ancestor's wider tool identity.
func (n *Node) supervisedTerminalSession(line []int) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, pid := range line {
		for id, a := range n.agents {
			if a.ForegroundPID != pid || a.PaneID == "" {
				continue
			}
			st, _ := n.state.get(id)
			if st.SupervisedTask || st.TaskID != "" || st.IsSubagent {
				return id
			}
		}
	}
	return ""
}
