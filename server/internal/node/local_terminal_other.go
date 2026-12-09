//go:build !windows

package node

func verifiedTerminalLineage(pid int) []int { return lineage(pid, parentPID) }
