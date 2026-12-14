package hub

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/db"
	"github.com/nwverse/persona/server/internal/rpc"
)

func (s *sendReceiptStore) RetryMessageClientOp(_ context.Context, previous db.ClientOp) (bool, error) {
	s.ops.mu.Lock()
	defer s.ops.mu.Unlock()
	op, ok := s.ops.ops[previous.ID]
	if !ok || op.Kind != "message" || op.State != "failed" || op.DeviceID != previous.DeviceID ||
		op.Digest != previous.Digest || !op.UpdatedAt.Equal(previous.UpdatedAt) || !bytes.Equal(op.Result, previous.Result) {
		return false, nil
	}
	op.State, op.Result, op.UpdatedAt = "pending", nil, time.Now()
	s.ops.ops[op.ID] = op
	return true, nil
}

func TestMessageReceiptRetryConcurrent(t *testing.T) {
	h := newTestHub(t)
	store := &sendReceiptStore{sentStore: newSentStore(), ops: &clientOpsStore{
		ops: map[string]db.ClientOp{}, read: make(chan struct{}, 32),
	}}
	h.store = store
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	var attempts, typed atomic.Int32
	pipeNode(t, h, "box", func(context.Context) error {
		switch n := attempts.Add(1); n {
		case 1:
			return &rpc.Error{Code: "input_draft", Message: "refused", Data: json.RawMessage(`{"delivered":"none"}`)}
		case 2:
			close(entered)
			<-release
		}
		typed.Add(1)
		return nil
	})
	mux := h.routes()
	const id = "00000000-0000-4000-8000-000000003168"
	const body = `{"text":"hello"}`
	if first := postMessageOp(h, mux, id, body); first.Code != http.StatusConflict {
		t.Fatalf("first send = %d %s", first.Code, first.Body.String())
	}
	// Changing the request while it is retryable must still be rejected.
	if changed := postMessageOp(h, mux, id, `{"text":"changed"}`); changed.Code != http.StatusConflict || attempts.Load() != 1 {
		t.Fatalf("changed retry = %d, attempts=%d", changed.Code, attempts.Load())
	}
	const clients = 16
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, clients)
	for range clients {
		go func() { <-start; results <- postMessageOp(h, mux, id, body) }()
	}
	close(start)
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("retry never reached the simulated node")
	}
	select {
	case <-store.ops.read: // another caller is waiting on the pending retry
	case <-time.After(5 * time.Second):
		t.Fatal("concurrent duplicate did not wait on the receipt")
	}
	if attempts.Load() != 2 || typed.Load() != 0 {
		t.Fatalf("pending retry: attempts=%d typed=%d", attempts.Load(), typed.Load())
	}
	once.Do(func() { close(release) })
	for range clients {
		select {
		case result := <-results:
			if result.Code != http.StatusOK {
				t.Fatalf("concurrent retry = %d %s", result.Code, result.Body.String())
			}
		case <-time.After(5 * time.Second):
			t.Fatal("concurrent retry did not finish")
		}
	}
	if attempts.Load() != 2 || typed.Load() != 1 {
		t.Fatalf("attempts=%d typed=%d; want 2, 1", attempts.Load(), typed.Load())
	}
}

func TestMessageReceiptRetryKeepsOtherOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"missing delivery", 409, `{"code":"input_draft"}`},
		{"retryable without delivery", 409, `{"retryable":true}`},
		{"unknown", 502, `{"delivered":"unknown"}`},
		{"delivered", 200, `{"delivered":"yes"}`},
		{"delivered with error", 409, `{"delivered":"yes"}`},
		{"accepted for later", 202, `{"delivered":"later"}`},
		{"accepted pending", 202, `{"state":"pending"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := &sendReceiptStore{ops: &clientOpsStore{ops: map[string]db.ClientOp{}}}
			h := &Hub{store: store}
			var calls atomic.Int32
			handler := h.withClientOp("message", func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				writeRaw(w, tc.status, []byte(tc.body))
			})
			for range 2 {
				r := httptest.NewRequest(http.MethodPost, "/messages", strings.NewReader(`{"text":"hello"}`))
				r.Header.Set("X-Persona-Op-Id", "00000000-0000-4000-8000-000000003169")
				handler(httptest.NewRecorder(), r)
			}
			if calls.Load() != 1 {
				t.Fatalf("executions=%d; want 1", calls.Load())
			}
		})
	}
}

func TestMessageReceiptRetryRequiresFinishedFailure(t *testing.T) {
	result, _ := json.Marshal(clientOpResult{Status: 409, Body: []byte(`{"delivered":"none"}`)})
	for _, state := range []string{"pending", "unknown", "done", "failed"} {
		op := db.ClientOp{Kind: "message", State: state, Result: result}
		if got := messageOpConfirmedUnsent(&op); got != (state == "failed") {
			t.Fatalf("state=%s: retry=%v", state, got)
		}
	}
}
