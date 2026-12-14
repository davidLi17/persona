package hub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nwverse/persona/server/internal/db"
	"github.com/nwverse/persona/server/internal/rpc"
)

func postMessageOp(h *Hub, mux http.Handler, id, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, sendPath, strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:12345"
	r.Header.Set("Authorization", "Bearer "+h.cfg.Token)
	r.Header.Set("X-Persona-Op-Id", id)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

// Exercise the actual receipt and send routes: a confirmed refusal is kept for
// receipt reads, but an explicit retry of the same message must reach the node.
func TestMessageReceiptConfirmedUnsentRetry(t *testing.T) {
	h := newTestHub(t)
	store := &sendReceiptStore{sentStore: newSentStore(), ops: &clientOpsStore{ops: map[string]db.ClientOp{}}}
	h.store = store
	var attempts, typed atomic.Int32
	pipeNode(t, h, "box", func(context.Context) error {
		if attempts.Add(1) == 1 {
			return &rpc.Error{Code: "input_draft", Message: "refused", Data: json.RawMessage(`{"delivered":"none"}`)}
		}
		typed.Add(1)
		return nil
	})
	mux := h.routes()
	const id = "00000000-0000-4000-8000-000000003167"
	const body = `{"text":"hello"}`
	first := postMessageOp(h, mux, id, body)
	if first.Code != http.StatusConflict || !strings.Contains(first.Body.String(), `"delivered":"none"`) {
		t.Fatalf("first send = %d %s", first.Code, first.Body.String())
	}
	op, err := store.ClientOp(context.Background(), id)
	if err != nil || op == nil || op.State != "failed" || len(op.Result) == 0 {
		t.Fatalf("refusal receipt = %+v, err = %v", op, err)
	}
	if attempts.Load() != 1 || typed.Load() != 0 {
		t.Fatal("the refusal was retried without a user request")
	}
	retry := postMessageOp(h, mux, id, body)
	if retry.Code != http.StatusOK || attempts.Load() != 2 || typed.Load() != 1 {
		t.Fatalf("same-ID retry = %d %s, attempts=%d typed=%d; want 200, 2, 1", retry.Code, retry.Body.String(), attempts.Load(), typed.Load())
	}
	if again := postMessageOp(h, mux, id, body); again.Code != http.StatusOK || typed.Load() != 1 {
		t.Fatalf("delivered retry = %d, typed=%d", again.Code, typed.Load())
	}
	if changed := postMessageOp(h, mux, id, `{"text":"changed"}`); changed.Code != http.StatusConflict || typed.Load() != 1 {
		t.Fatalf("changed message = %d, typed=%d", changed.Code, typed.Load())
	}
}
