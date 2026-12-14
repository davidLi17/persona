package db

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestRetryMessageClientOp(t *testing.T) {
	d, ctx := open(t), context.Background()
	result, _ := json.Marshal(struct {
		Status int    `json:"status"`
		Body   []byte `json:"body"`
	}{409, []byte(`{"delivered":"none"}`)})
	op := ClientOp{ID: "00000000-0000-4000-8000-000000003167", DeviceID: "device", Kind: "message",
		Target: json.RawMessage(`{"path":"/messages"}`), Digest: "digest"}
	if _, claimed, err := d.BeginClientOp(ctx, op); err != nil || !claimed {
		t.Fatalf("begin: claimed=%v err=%v", claimed, err)
	}
	if err := d.FinishClientOp(ctx, op.ID, "failed", result); err != nil {
		t.Fatal(err)
	}
	previous, err := d.ClientOp(ctx, op.ID)
	if err != nil || previous == nil {
		t.Fatalf("receipt=%+v err=%v", previous, err)
	}
	var wg sync.WaitGroup
	claims := make(chan bool, 16)
	for range cap(claims) {
		wg.Go(func() {
			taken, err := d.RetryMessageClientOp(ctx, *previous)
			if err != nil {
				t.Errorf("retry: %v", err)
			}
			claims <- taken
		})
	}
	wg.Wait()
	close(claims)
	count := 0
	for taken := range claims {
		if taken {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("retry executors=%d; want 1", count)
	}
	pending, err := d.ClientOp(ctx, op.ID)
	if err != nil || pending == nil || pending.State != "pending" || len(pending.Result) != 0 || pending.RecoveredAt != nil {
		t.Fatalf("pending=%+v err=%v", pending, err)
	}
	// A concurrent request holding the old receipt cannot claim a new attempt
	// after the retried message fails with exactly the same response again.
	if err := d.FinishClientOp(ctx, op.ID, "failed", result); err != nil {
		t.Fatal(err)
	}
	if taken, err := d.RetryMessageClientOp(ctx, *previous); err != nil || taken {
		t.Fatalf("stale retry taken=%v err=%v", taken, err)
	}
	fresh, err := d.ClientOp(ctx, op.ID)
	if err != nil || fresh == nil {
		t.Fatalf("fresh=%+v err=%v", fresh, err)
	}
	for _, field := range []string{"device", "digest", "result", "timestamp"} {
		changed := *fresh
		switch field {
		case "device":
			changed.DeviceID = "other"
		case "digest":
			changed.Digest = "other"
		case "result":
			changed.Result = json.RawMessage(`{}`)
		case "timestamp":
			changed.UpdatedAt = changed.UpdatedAt.Add(-time.Second)
		}
		if taken, err := d.RetryMessageClientOp(ctx, changed); err != nil || taken {
			t.Fatalf("changed %s taken=%v err=%v", field, taken, err)
		}
	}
	if taken, err := d.RetryMessageClientOp(ctx, *fresh); err != nil || !taken {
		t.Fatalf("fresh retry taken=%v err=%v", taken, err)
	}
	for i, tc := range []struct{ kind, state string }{
		{"message", "pending"}, {"message", "unknown"}, {"message", "done"}, {"start", "failed"},
	} {
		op.ID = fmt.Sprintf("00000000-0000-4000-8000-%012d", i+4000)
		op.Kind = tc.kind
		if _, claimed, err := d.BeginClientOp(ctx, op); err != nil || !claimed {
			t.Fatalf("begin %s/%s: claimed=%v err=%v", tc.kind, tc.state, claimed, err)
		}
		if tc.state != "pending" {
			if err := d.FinishClientOp(ctx, op.ID, tc.state, result); err != nil {
				t.Fatal(err)
			}
		}
		stored, err := d.ClientOp(ctx, op.ID)
		if err != nil || stored == nil {
			t.Fatalf("receipt=%+v err=%v", stored, err)
		}
		if taken, err := d.RetryMessageClientOp(ctx, *stored); err != nil || taken {
			t.Fatalf("retry %s/%s: taken=%v err=%v", tc.kind, tc.state, taken, err)
		}
	}
}
