package hub

import (
	"net/http"
	"strings"
	"testing"
)

func TestWebShortcutsRoutesAreRelayed(t *testing.T) {
	h := newTestHub(t)
	for _, method := range []string{"GET", "PUT"} {
		w := hubCall(h, method, "/api/v1/web/shortcuts", `{"overrides":{}}`)
		if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "assistant_offline") {
			t.Fatalf("%s shortcuts without manager: HTTP %d %s", method, w.Code, w.Body)
		}
	}
	connectAssistant(t, h)
	w := hubCall(h, "GET", "/api/v1/web/shortcuts", "")
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "shortcut settings need a database") {
		t.Fatalf("manager response did not reach the client: HTTP %d %s", w.Code, w.Body)
	}
	if !managerMessageTypes["web_shortcuts"] {
		t.Fatal("shortcut changes cannot reach connected clients")
	}
}
