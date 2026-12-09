package db

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestSupervisedTerminalStateMergePreservesProvenance(t *testing.T) {
	state := NodeSession{Pane: "new", Launcher: "codex"}
	MergeNodeSession(&state, NodeSession{Pane: "old", SupervisedTask: true, SupervisedPending: true})
	if state.SupervisedPending {
		t.Fatal("completed binding kept a stale pending source")
	}
	if !state.SupervisedTask {
		t.Fatal("coalescing cleared dispatch provenance")
	}
	raw, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var restored NodeSession
	if err := json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	if !restored.SupervisedTask {
		t.Fatal("wire restore cleared dispatch provenance")
	}
}

func TestSupervisedTerminalStatePersistsBeyondRetention(t *testing.T) {
	d, ctx := open(t), context.Background()
	state := NodeSession{Pane: "hc:worker", Launcher: "codex", Cwd: "/work", StartedAt: time.Now().Add(-90 * 24 * time.Hour), SupervisedTask: true}
	if err := d.PutNodeSession(ctx, "machine", "session", state); err != nil {
		t.Fatal(err)
	}
	// An older node or a later completion cannot clear the permanent marker.
	state.SupervisedTask = false
	if err := d.PutNodeSession(ctx, "machine", "session", state); err != nil {
		t.Fatal(err)
	}
	got, err := d.NodeSessions(ctx, "machine")
	if err != nil {
		t.Fatal(err)
	}
	if !got["session"].SupervisedTask {
		t.Fatal("durable role disappeared or was hidden by the 60-day filter")
	}
}
