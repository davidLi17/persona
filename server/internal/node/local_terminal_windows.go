//go:build windows

package node

func verifiedTerminalLineage(pid int) []int { return readonlyProcessLineage(pid) }
