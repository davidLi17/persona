package codexws

import (
	"testing"
	"time"
)

func TestFallbackWarning(t *testing.T) {
	const message = "Falling back from WebSockets to HTTPS transport."
	turn := Turn{ThreadID: "chat"}
	if !turn.IsFallbackWarning("chat", message) ||
		turn.IsFallbackWarning("other", message) ||
		turn.IsFallbackWarning("chat", "output: "+message) ||
		turn.IsFallbackWarning("chat", "WebSocket prewarm failed") ||
		(Turn{}).IsFallbackWarning("", message) {
		t.Fatal("only the matching thread's exact transport warning should count")
	}
}

func TestTracker(t *testing.T) {
	var tracker Tracker
	for _, tc := range []struct {
		name, thread     string
		pid, start       int
		fallback, notify bool
	}{
		{"first fallback", "a", 10, 1, true, false},
		{"duplicate", "a", 10, 1, true, false},
		{"other thread", "b", 20, 2, true, false},
		{"same process", "a", 10, 3, true, false},
		{"still on HTTP", "a", 10, 4, false, false},
		{"replacement failed", "a", 11, 5, true, true},
		{"repeat warning", "a", 11, 5, true, false},
		{"late success", "a", 10, 4, false, false},
		{"still broken", "a", 12, 6, true, false},
		{"recovered", "a", 13, 7, false, false},
		{"other thread still broken", "b", 21, 8, true, true},
		{"new incident", "a", 13, 9, true, false},
		{"new incident persists", "a", 14, 10, true, true},
	} {
		turn := Turn{ThreadID: tc.thread, PID: tc.pid, Started: time.Unix(int64(tc.start), 0)}
		if got := tracker.Record(turn, tc.fallback); got != tc.notify {
			t.Fatalf("%s: notify = %t, want %t", tc.name, got, tc.notify)
		}
	}
}
