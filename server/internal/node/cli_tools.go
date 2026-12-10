package node

import (
	"context"
	"net"
	"slices"

	"github.com/nwverse/persona/server/internal/proto"
)

// cliTools uses the same verified identity as cliCall. Agent discovery is further
// limited to the existing CLI allowlist; a pane never grants assistant authority.
func (n *Node) cliTools(ctx context.Context, c net.Conn, req sockRequest) any {
	terminal, instance := n.localTerminalCaller(ctx, c, req)
	session, assistant := n.cliAssistantCaller(c)
	if terminal != "" {
		session, assistant = terminal, false
	}
	if assistant {
		session = n.canonicalAssistantSession(session)
	} else if instance == "" {
		session = n.cliAgentCaller(req)
		if session == "" && c != nil {
			if pid, err := peerPID(c); err == nil {
				session, _ = n.runtimeAgentCaller(lineage(pid, parentPID), req, "")
			}
		}
	}
	if session == "" {
		return map[string]any{"error": "tool discovery requires a verified Persona session"}
	}
	if n.peer == nil {
		return map[string]any{"error": "Persona hub error: not connected"}
	}
	guestTools := n.guestOf(session)
	mcpSID := session
	if guestTools != nil {
		mcpSID = n.guestMCPSessionID(session)
	}
	params := map[string]any{"session_id": mcpSID, "assistant": assistant, "guest": guestTools != nil,
		"caller_cwd": n.mcpCallerCwd(c, session)}
	if instance != "" {
		params["local_terminal"] = instance
	}
	n.mu.Lock()
	if p := n.procs[session]; p != nil {
		params["tool_set"] = p.toolSet
	}
	n.mu.Unlock()
	var reply struct {
		Tools []proto.Tool `json:"tools"`
		Error string       `json:"error,omitempty"`
	}
	if err := n.peer.Call(ctx, "cli.tools", params, &reply); err != nil {
		return map[string]any{"error": "Persona hub error: " + err.Error()}
	}
	reply.Tools = slices.DeleteFunc(reply.Tools, func(tool proto.Tool) bool {
		return (!assistant && instance == "" && !slices.Contains(callerTools, tool.Name)) ||
			(guestTools != nil && !slices.Contains(guestTools, tool.Name))
	})
	// No WorkGuideTool/DeferLoading filter: those flags only affect MCP delivery.
	return reply
}
