package assistant

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/nwverse/persona/server/internal/apierr"
)

const webShortcutsKey = "web.shortcuts"

// Shared with the web runtime and settings page. Keep upstream defaults in this catalog.
//
//go:embed web_shortcuts.json
var webShortcutCatalogJSON []byte

type webShortcutDefinition struct {
	ID       string `json:"id"`
	Chord    string `json:"chord"`
	MacChord string `json:"macChord,omitempty"`
}

var webShortcutCatalog = func() []webShortcutDefinition {
	var catalog []webShortcutDefinition
	if err := json.Unmarshal(webShortcutCatalogJSON, &catalog); err != nil {
		panic(err)
	}
	return catalog
}()

type webShortcutSwap struct {
	Action       string `json:"action"`
	With         string `json:"with"`
	ActionBefore string `json:"action_before"`
	ActionAfter  string `json:"action_after"`
	WithBefore   string `json:"with_before"`
	WithAfter    string `json:"with_after"`
}

type webShortcutState struct {
	Overrides map[string]string `json:"overrides"`
	Bindings  map[string]string `json:"bindings"`
	Defaults  map[string]string `json:"defaults"`
	Swaps     []webShortcutSwap `json:"swaps"`
	CanWrite  bool              `json:"can_write"`
}

func webShortcutDefaults(mac bool) map[string]string {
	out := make(map[string]string, len(webShortcutCatalog))
	for _, def := range webShortcutCatalog {
		out[def.ID] = def.Chord
		if mac && def.MacChord != "" {
			out[def.ID] = def.MacChord
		}
	}
	return out
}

func canonicalWebChord(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	parts := strings.Split(raw, "+")
	mod, alt, shift := false, false, false
	for _, part := range parts[:len(parts)-1] {
		switch strings.ToLower(strings.TrimSpace(part)) {
		case "mod", "ctrl", "control", "cmd", "command", "meta":
			mod = true
		case "alt", "option", "opt":
			alt = true
		case "shift":
			shift = true
		default:
			return "", fmt.Errorf("unknown shortcut modifier %q", part)
		}
	}
	key := strings.TrimSpace(parts[len(parts)-1])
	valid := key == "1-9" || len(key) == 1 && (key[0] >= 'a' && key[0] <= 'z' || key[0] >= 'A' && key[0] <= 'Z' || key[0] >= '0' && key[0] <= '9' || strings.Contains(",./;'[]\\-=`", key))
	if len(key) == 1 && key[0] >= 'a' && key[0] <= 'z' {
		key = strings.ToUpper(key)
	}
	for _, name := range []string{"Up", "Down", "Left", "Right", "Enter", "Space", "Home", "End", "PageUp", "PageDown"} {
		if strings.EqualFold(key, name) {
			key, valid = name, true
		}
	}
	if len(key) >= 2 && (key[0] == 'f' || key[0] == 'F') {
		if n, err := strconv.Atoi(key[1:]); err == nil && n >= 1 && n <= 12 {
			key, valid = fmt.Sprintf("F%d", n), true
		}
	}
	if !mod || !valid {
		return "", fmt.Errorf("invalid shortcut %q: use Mod plus a key", raw)
	}
	chord := "Mod+"
	if alt {
		chord += "Alt+"
	}
	if shift {
		chord += "Shift+"
	}
	return chord + key, nil
}

func parseWebShortcutPatch(raw json.RawMessage) (map[string]*string, error) {
	var patch map[string]*string
	if err := json.Unmarshal(raw, &patch); err != nil || patch == nil {
		return nil, errors.New("shortcuts must be an object of action IDs and chords (or null to restore a default)")
	}
	defaults := webShortcutDefaults(false)
	for id, value := range patch {
		if _, ok := defaults[id]; !ok {
			return nil, fmt.Errorf("unknown shortcut action %q", id)
		}
		if value != nil {
			chord, err := canonicalWebChord(*value)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", id, err)
			}
			patch[id] = &chord
		}
	}
	return patch, nil
}

func webChordsOverlap(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	if strings.HasSuffix(a, "+1-9") {
		for n := 1; n <= 9; n++ {
			if strings.TrimSuffix(a, "1-9")+strconv.Itoa(n) == b {
				return true
			}
		}
	}
	return strings.HasSuffix(b, "+1-9") && !strings.HasSuffix(a, "+1-9") && webChordsOverlap(b, a)
}

func webShortcutResult(overrides map[string]string, mac bool) webShortcutState {
	defaults := webShortcutDefaults(mac)
	bindings := maps.Clone(defaults)
	maps.Copy(bindings, overrides)
	return webShortcutState{Overrides: overrides, Bindings: bindings, Defaults: defaults, Swaps: []webShortcutSwap{}, CanWrite: true}
}

func (s *Service) readWebShortcuts(ctx context.Context, mac bool) (webShortcutState, error) {
	stored := map[string]string{}
	st := s.store()
	if st == nil {
		return webShortcutState{}, errors.New("shortcut settings need a database")
	}
	if _, err := st.Setting(ctx, webShortcutsKey, &stored); err != nil {
		return webShortcutState{}, err
	}
	if stored == nil {
		stored = map[string]string{}
	}
	return webShortcutResult(stored, mac), nil
}

func (s *Service) saveWebShortcuts(ctx context.Context, patch map[string]*string, mac bool) (webShortcutState, error) {
	s.webShortcutsMu.Lock()
	defer s.webShortcutsMu.Unlock()
	state, err := s.readWebShortcuts(ctx, mac)
	if err != nil {
		return state, err
	}
	if len(patch) == 0 {
		state = webShortcutResult(map[string]string{}, mac)
	} else {
		ids := slices.Sorted(maps.Keys(patch))
		for _, id := range ids {
			before, after := state.Bindings[id], state.Defaults[id]
			if patch[id] != nil {
				after = *patch[id]
			}
			if before == after {
				continue
			}
			for _, def := range webShortcutCatalog {
				other := def.ID
				if other != id && webChordsOverlap(after, state.Bindings[other]) {
					state.Swaps = append(state.Swaps, webShortcutSwap{Action: id, With: other, ActionBefore: before, ActionAfter: after, WithBefore: state.Bindings[other], WithAfter: before})
					state.Bindings[other] = before
				}
			}
			state.Bindings[id] = after
		}
		state.Overrides = map[string]string{}
		for id, chord := range state.Bindings {
			if chord != state.Defaults[id] {
				state.Overrides[id] = chord
			}
		}
	}
	if err := s.store().PutSetting(ctx, webShortcutsKey, state.Overrides); err != nil {
		return state, err
	}
	s.event(ctx, map[string]any{"type": "web_shortcuts", "overrides": state.Overrides, "swaps": state.Swaps})
	return state, nil
}

func (s *Service) webShortcutRoutes() {
	s.handle("GET /api/v1/web/shortcuts", func(w http.ResponseWriter, r *http.Request) {
		state, err := s.readWebShortcuts(r.Context(), r.URL.Query().Get("platform") == "mac")
		if err != nil {
			apierr.Write(w, http.StatusServiceUnavailable, err)
			return
		}
		state.CanWrite = fullRole(r)
		apierr.WriteJSON(w, state)
	})
	s.handle("PUT /api/v1/web/shortcuts", func(w http.ResponseWriter, r *http.Request) {
		if !fullRole(r) {
			apierr.Write(w, http.StatusForbidden, errors.New("only full access may change shortcuts"))
			return
		}
		var in struct {
			Overrides json.RawMessage `json:"overrides"`
		}
		if err := decodeBody(w, r, &in, 16<<10); err != nil {
			writeBodyErr(w, err, nil)
			return
		}
		patch, err := parseWebShortcutPatch(in.Overrides)
		if err != nil {
			apierr.Write(w, http.StatusBadRequest, err)
			return
		}
		state, err := s.saveWebShortcuts(r.Context(), patch, r.URL.Query().Get("platform") == "mac")
		if err != nil {
			apierr.Write(w, http.StatusServiceUnavailable, err)
			return
		}
		apierr.WriteJSON(w, state)
	})
}

func (s *Service) webShortcutSetting() ownSetting {
	return ownSetting{Setting: Setting{Key: webShortcutsKey, Title: "Account keyboard shortcuts", Actions: []string{"get", "set"},
		About: "shared by the owner's browsers and desktop app; changes apply immediately without a phone approval card; occupied chords automatically swap with the previous chord and are reported in swaps",
		Value: `an incremental object of action IDs to chords, null to restore one action, an empty string to disable, or {} to restore all defaults; see docs/self-deploy/shortcuts.md`},
		get: func(ctx context.Context) (string, error) {
			state, err := s.readWebShortcuts(ctx, false)
			if err != nil {
				return "", err
			}
			data, err := json.Marshal(state.Overrides)
			return string(data), err
		},
		set: func(ctx context.Context, raw json.RawMessage) (*ownChange, error) {
			patch, err := parseWebShortcutPatch(raw)
			if err != nil {
				return nil, err
			}
			return &ownChange{summary: "Account shortcuts updated", apply: func(ctx context.Context) (string, error) {
				state, err := s.saveWebShortcuts(ctx, patch, false)
				if err != nil {
					return "", err
				}
				data, err := json.Marshal(state)
				return string(data), err
			}}, nil
		},
	}
}
