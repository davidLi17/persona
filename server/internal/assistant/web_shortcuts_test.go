//go:build !assistant_shard || assistant_todo

package assistant

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

func shortcutCall(t *testing.T, s *Service, method, body string) webShortcutState {
	t.Helper()
	w := boardCall(s, method, "/api/v1/web/shortcuts", body, roleFull)
	var state webShortcutState
	if err := json.Unmarshal(w.Body.Bytes(), &state); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%s shortcuts: HTTP %d %s (%v)", method, w.Code, w.Body, err)
	}
	return state
}

func TestWebShortcutsDefaultsSwapAndAccountPersistence(t *testing.T) {
	database := newSettingsBoardStore()
	a, events := navigationService(t, database)
	b, _ := navigationService(t, database)
	state := shortcutCall(t, a, "GET", "")
	if len(state.Overrides) != 0 || state.Bindings["left-sidebar"] != "Mod+Alt+B" || state.Bindings["right-panel"] != "Mod+B" {
		t.Fatalf("upstream defaults changed: %+v", state)
	}
	state = shortcutCall(t, a, "PUT", `{"overrides":{"left-sidebar":"Ctrl+B"}}`)
	want := map[string]string{"left-sidebar": "Mod+B", "right-panel": "Mod+Alt+B"}
	if !reflect.DeepEqual(state.Overrides, want) || len(state.Swaps) != 1 || state.Swaps[0] != (webShortcutSwap{
		Action: "left-sidebar", With: "right-panel", ActionBefore: "Mod+Alt+B", ActionAfter: "Mod+B", WithBefore: "Mod+B", WithAfter: "Mod+Alt+B",
	}) {
		t.Fatalf("default collision did not swap: %+v", state)
	}
	if got := shortcutCall(t, b, "GET", ""); !reflect.DeepEqual(got.Overrides, want) {
		t.Fatalf("another client did not read the account value: %+v", got)
	}
	sent := events.take()
	if len(sent) != 1 || sent[0]["type"] != "web_shortcuts" {
		t.Fatalf("clients were not notified: %+v", sent)
	}
	state = shortcutCall(t, a, "PUT", `{"overrides":{"right-panel":"Ctrl+Alt+B"}}`)
	if len(state.Swaps) != 0 || !reflect.DeepEqual(state.Overrides, want) {
		t.Fatalf("same binding swapped again: %+v", state)
	}
	state = shortcutCall(t, a, "PUT", `{"overrides":{"left-sidebar":null}}`)
	if len(state.Overrides) != 0 || len(state.Swaps) != 1 {
		t.Fatalf("restoring one default did not swap both back: %+v", state)
	}
}

func TestWebShortcutsCustomSwapDisableAndReset(t *testing.T) {
	s, _ := navigationService(t, newSettingsBoardStore())
	shortcutCall(t, s, "PUT", `{"overrides":{"jump":"Ctrl+Shift+O","left-sidebar":"Ctrl+Alt+Q"}}`)
	state := shortcutCall(t, s, "PUT", `{"overrides":{"left-sidebar":"Ctrl+Shift+O"}}`)
	if state.Bindings["jump"] != "Mod+Alt+Q" || state.Bindings["left-sidebar"] != "Mod+Shift+O" || len(state.Swaps) != 1 {
		t.Fatalf("custom chord collision did not preserve both actions: %+v", state)
	}
	state = shortcutCall(t, s, "PUT", `{"overrides":{"left-sidebar":""}}`)
	if state.Bindings["left-sidebar"] != "" || len(state.Swaps) != 0 {
		t.Fatalf("disable: %+v", state)
	}
	state = shortcutCall(t, s, "PUT", `{"overrides":{}}`)
	if len(state.Overrides) != 0 || !reflect.DeepEqual(state.Bindings, state.Defaults) {
		t.Fatalf("reset all: %+v", state)
	}
	// The terminal's formerly fixed shortcut is part of the shared catalog as well.
	state = shortcutCall(t, s, "PUT", `{"overrides":{"terminal-find":"Ctrl+Alt+F12"}}`)
	if state.Bindings["terminal-find"] != "Mod+Alt+F12" {
		t.Fatalf("terminal find was not configurable: %+v", state)
	}
	w := boardCall(s, "GET", "/api/v1/web/shortcuts?platform=mac", "", roleFull)
	if !strings.Contains(w.Body.String(), `"terminal-find":"Mod+F"`) {
		t.Fatalf("macOS default changed: %s", w.Body)
	}
}

func TestWebShortcutsValidationAndReadOnlyAccess(t *testing.T) {
	s, _ := navigationService(t, newSettingsBoardStore())
	for _, body := range []string{`{}`, `{"overrides":null}`, `{"overrides":[]}`, `{"overrides":{"unknown":"Ctrl+B"}}`, `{"overrides":{"jump":"B"}}`, `{"overrides":{"jump":42}}`} {
		w := boardCall(s, "PUT", "/api/v1/web/shortcuts", body, roleFull)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("accepted invalid change %s: %d %s", body, w.Code, w.Body)
		}
	}
	w := boardCall(s, "PUT", "/api/v1/web/shortcuts", `{"overrides":{"left-sidebar":"Ctrl+B"}}`, roleAnswer)
	if w.Code != http.StatusForbidden {
		t.Fatalf("read-only client changed shortcuts: %d %s", w.Code, w.Body)
	}
	w = boardCall(s, "GET", "/api/v1/web/shortcuts", "", roleAnswer)
	var state webShortcutState
	if err := json.Unmarshal(w.Body.Bytes(), &state); w.Code != http.StatusOK || err != nil || state.CanWrite {
		t.Fatalf("read-only client could not read settings: %d %s", w.Code, w.Body)
	}
	if len(shortcutCall(t, s, "GET", "").Overrides) != 0 {
		t.Fatal("rejected changes wrote account state")
	}
}

func TestWebShortcutsPersonaSettingsImmediateWrite(t *testing.T) {
	s := newTestService(t, newFakeHub().withMachine())
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	call := func(args string) string {
		t.Helper()
		r := s.Tool(ctx, ToolCall{Name: "persona_settings", Arguments: json.RawMessage(args), MachineID: "mac", SessionID: "main-1"})
		if r.IsError || len(r.Content) == 0 {
			t.Fatalf("persona_settings %s: %+v", args, r)
		}
		return r.Content[0].Text
	}
	if list := call(`{"action":"list"}`); !strings.Contains(list, webShortcutsKey) || !strings.Contains(list, "without a phone approval card") {
		t.Fatalf("setting missing from tool catalog: %s", list)
	}
	var state webShortcutState
	if err := json.Unmarshal([]byte(call(`{"action":"set","key":"web.shortcuts","value":{"left-sidebar":"Ctrl+B"}}`)), &state); err != nil || len(state.Swaps) != 1 {
		t.Fatalf("AI set did not immediately return the swap: %+v (%v)", state, err)
	}
	var stored map[string]string
	if err := json.Unmarshal([]byte(call(`{"action":"get","key":"web.shortcuts"}`)), &stored); err != nil || stored["left-sidebar"] != "Mod+B" || stored["right-panel"] != "Mod+Alt+B" {
		t.Fatalf("AI get: %v (%v)", stored, err)
	}
	state = shortcutCall(t, s, "GET", "")
	if !reflect.DeepEqual(state.Overrides, stored) {
		t.Fatalf("tool and page use different settings: %+v vs %+v", state.Overrides, stored)
	}
}
