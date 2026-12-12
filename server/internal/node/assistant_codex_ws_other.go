//go:build !windows

package node

// Only structured warnings are used on platforms without the log reader.
func assistantCodexPID(root int, _ string) int { return root }
