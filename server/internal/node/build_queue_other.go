//go:build !windows

package node

func withBuildQueueEnv(env []string, _ string) []string { return env }

func RunBuildQueueShim() (bool, int) { return false, 0 }
