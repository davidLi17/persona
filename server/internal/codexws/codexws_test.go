package codexws

import (
	"testing"
	"time"
)

func TestFallbackWarning(t *testing.T) {
	const message = "Falling back from WebSockets to HTTPS transport."
	const details = message + " WebSocket error: request timed out"
	turn := Turn{ThreadID: "chat"}
	if !turn.IsFallbackWarning("chat", message) ||
		!turn.IsFallbackWarning("chat", details) ||
		turn.IsFallbackWarning("other", message) ||
		turn.IsFallbackWarning("other", details) ||
		turn.IsFallbackWarning("chat", "output: "+message) ||
		turn.IsFallbackWarning("chat", "Falling back from WebSockets to HTTPS transport") ||
		turn.IsFallbackWarning("chat", "WebSocket error: request timed out") ||
		turn.IsFallbackWarning("chat", "WebSocket prewarm failed") ||
		(Turn{}).IsFallbackWarning("", message) {
		t.Fatal("expected the matching thread and the complete transport warning before any details")
	}
}

func TestTracker(t *testing.T) {
	t.Run("replacement process", func(t *testing.T) { checkTracker(t, false) })
	t.Run("new generation in the same process", func(t *testing.T) { checkTracker(t, true) })
}

func checkTracker(t *testing.T, sameProcess bool) {
	var tracker Tracker
	for _, tc := range []struct {
		name, thread     string
		client, start    int
		fallback, notify bool
	}{
		{"first fallback", "a", 10, 1, true, false},
		{"duplicate", "a", 10, 1, true, false},
		{"other thread", "b", 20, 2, true, false},
		{"same client", "a", 10, 3, true, false},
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
		turn := Turn{ThreadID: tc.thread, PID: tc.client, Started: time.Unix(int64(tc.start), 0)}
		if sameProcess {
			turn.PID = 42
			turn.Generation = uint64(tc.client - 10)
		}
		if got := tracker.Record(turn, tc.fallback); got != tc.notify {
			t.Fatalf("%s: notify = %t, want %t", tc.name, got, tc.notify)
		}
	}
}
