package node

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestColdStartRetryWaitsForRunnerCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		id := "retry-runner-cleanup"
		ownedRunners.Store(id, struct{}{})
		defer ownedRunners.Delete(id)
		p := &assistantProc{runner: &runnerProcess{}, exited: make(chan struct{}), exitDone: make(chan struct{})}
		close(p.exited) // The child exited, but the runner still owns the launch slot.
		returned := make(chan struct{})
		go func() { waitRunnerRetiredForRestart(p); close(returned) }()
		synctest.Wait()
		select {
		case <-returned:
			t.Fatal("retry proceeded before runner cleanup")
		default:
		}
		ownedRunners.Delete(id)
		close(p.exitDone)
		synctest.Wait()
		select {
		case <-returned:
		default:
			t.Fatal("retry remained blocked after cleanup")
		}
	})
}

func TestColdStartRetryRunnerWaitIsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		waitRunnerRetiredForRestart(nil)
		waitRunnerRetiredForRestart(&assistantProc{exitDone: make(chan struct{})})
		if time.Since(start) != 0 {
			t.Fatal("direct child acquired a runner wait")
		}
		waitRunnerRetiredForRestart(&assistantProc{runner: &runnerProcess{}, exited: make(chan struct{})})
		if got := time.Since(start); got != 15*time.Second {
			t.Fatalf("runner timeout = %v, want 15s", got)
		}
	})
}
