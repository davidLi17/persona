//go:build !windows

package node

func workspaceProcessIn(string) (bool, error) { return false, nil }
