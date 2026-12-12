// Package codexws detects Codex transport fallback for a managed turn and
// tracks repeated failures across client replacements.
//
//persona:layer library
package codexws

import (
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Turn identifies one input on the Codex process that handled it.
type Turn struct {
	Home       string // CODEX_HOME
	ThreadID   string
	TurnID     string    // optional when the runtime does not expose it
	PID        int       // Codex itself, not its launcher
	Generation uint64    // optional; increment only after replacing the client in the same process
	Started    time.Time // captured before sending the input
}

// IsFallbackWarning accepts only a structured warning from the active
// process and turn. Never pass transcript text or tool output here.
func (t Turn) IsFallbackWarning(threadID, message string) bool {
	return threadID != "" && threadID == t.ThreadID &&
		strings.HasPrefix(message, "Falling back from WebSockets to HTTPS transport.")
}

var validID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// Detect checks the local diagnostics at turn end if no warning was received.
// On error the caller should leave the streak unchanged.
func Detect(t Turn) (bool, error) {
	if t.Home == "" || !validID.MatchString(t.ThreadID) || t.PID <= 0 || t.Started.IsZero() ||
		(t.TurnID != "" && !validID.MatchString(t.TurnID)) {
		return false, errors.New("incomplete or invalid Codex turn")
	}
	// Keep the query on the thread/time index. Only a match bit leaves SQLite.
	// The final span distinguishes an actual switch from prewarm/retry failures.
	now := time.Now()
	query := fmt.Sprintf(`SELECT 1 FROM logs
		WHERE thread_id='%s' AND (ts,ts_nanos)>=(%d,%d) AND (ts,ts_nanos)<=(%d,%d)
		AND process_uuid GLOB 'pid:%d:?*'
		AND level='WARN' AND target='codex_core::client'
		AND feedback_log_body GLOB '*:handle_response_stream_error{request=Sampling}: falling back to HTTP reason="?*"'`,
		t.ThreadID, t.Started.Unix(), t.Started.Nanosecond(), now.Unix(), now.Nanosecond(), t.PID)
	if t.TurnID != "" {
		query += fmt.Sprintf(` AND instr(feedback_log_body,':run_sampling_request{turn_id=%s ')>0`, t.TurnID)
	}
	return hasRow(filepath.Join(t.Home, "logs_2.sqlite"), query+" LIMIT 1")
}

// Tracker is shared across turns and processes. Its zero value is ready to use.
type Tracker struct {
	mu       sync.Mutex
	failures map[string]failure
}

type failure struct {
	pid        int
	generation uint64
	started    time.Time
	notified   bool
}

// Record returns true once, when a replacement client also falls back.
// Record a false result only for a successfully completed turn.
func (s *Tracker) Record(t Turn, fallback bool) bool {
	if t.ThreadID == "" || t.PID <= 0 || t.Started.IsZero() {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	last, seen := s.failures[t.ThreadID]
	sameClient := last.pid == t.PID && last.generation == t.Generation
	if seen && (!t.Started.After(last.started) || sameClient) {
		// The switch sticks for this client. A repeated warning, or a
		// subsequent quiet HTTP turn on it, cannot establish a new outcome.
		return false
	}
	if !fallback {
		delete(s.failures, t.ThreadID)
		return false
	}
	if s.failures == nil {
		s.failures = make(map[string]failure)
	}
	s.failures[t.ThreadID] = failure{pid: t.PID, generation: t.Generation, started: t.Started, notified: seen}
	return seen && !last.notified
}
