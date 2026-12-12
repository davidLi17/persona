package node

import (
	"slices"
	"strings"
)

// The process Persona starts is pwsh, possibly followed by another wrapper.
// Attribute diagnostics only to its app-server with our per-process MCP key.
func assistantCodexPID(root int, key string) int {
	if root <= 1 || key == "" {
		return 0
	}
	_, parents, err := listWinProcs(func(string) bool { return false })
	if err != nil {
		return 0
	}
	parent := func(pid int) (int, error) { return parents[pid], nil }
	for pid := range parents {
		if !strictDescendant(pid, root, parent) {
			continue
		}
		p, err := readWinProc(uint32(pid), nil)
		if err == nil && len(p.argv) > 0 && isCodexBinary(p.argv[0]) && slices.Contains(p.argv, "app-server") &&
			slices.ContainsFunc(p.argv, func(arg string) bool {
				return strings.HasPrefix(arg, "mcp_servers.persona.env=") && strings.Contains(arg, key)
			}) {
			return pid
		}
	}
	return 0
}
