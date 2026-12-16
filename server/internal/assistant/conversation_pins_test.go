//go:build !assistant_shard || assistant_todo

package assistant

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/proto"
)

func pinProfile(t *testing.T, s *Service, method string) []byte {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1/assistant", strings.NewReader(`{"pinned_conversations":[],"conversation_pins_migrated":false}`))
	req.Header.Set(RoleHeader, roleFull)
	req.Header.Set(assistantwire.ConversationPinsHeader, "1")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"conversation_pins_orthogonal":true`) || !strings.Contains(w.Body.String(), `"conversation_pins_supported":true`) || strings.Contains(w.Body.String(), "conversation_pins_migrated") {
		t.Fatalf("profile %s: %d %.500s", method, w.Code, w.Body)
	}
	return w.Body.Bytes()
}

func TestConversationPinsLegacy107734(t *testing.T) {
	s, _ := directionRouteEnv(t, "lead1", "side", "lead2", "other")
	setSettings(t, s, func(v *Settings) {
		v.Leaders = []string{"lead1", "lead2"}
		v.PinnedConversations = []conversationPin{{"side", "server"}}
	})
	// Build 107734 only knows the main, leaders and conversations. Decode the
	// actual profile with that shape, checking each row once before and after edits.
	legacy := func(raw []byte) {
		t.Helper()
		var profile struct {
			Main          string          `json:"main"`
			Leaders       []string        `json:"leaders"`
			Conversations []proto.Session `json:"conversations"`
		}
		if err := json.Unmarshal(raw, &profile); err != nil {
			t.Fatal(err)
		}
		var main, leaders, recent []string
		for _, c := range profile.Conversations {
			switch {
			case c.SessionID == profile.Main:
				main = append(main, c.SessionID)
			case slices.Contains(profile.Leaders, c.SessionID):
				leaders = append(leaders, c.SessionID)
			default:
				recent = append(recent, c.SessionID)
			}
		}
		slices.Sort(leaders)
		slices.Sort(recent)
		if !slices.Equal(main, []string{"conv1"}) || !slices.Equal(profile.Leaders, []string{"lead1", "lead2"}) || !slices.Equal(leaders, profile.Leaders) || !slices.Equal(recent, []string{"other", "side"}) {
			t.Fatalf("legacy sections: %v %v %v, leaders %v", main, leaders, recent, profile.Leaders)
		}
	}
	old := serve(s, "GET", "/api/v1/assistant", "")
	if strings.Contains(old.Body.String(), "conversation_pins") || strings.Contains(old.Body.String(), "pinned_conversations") {
		t.Fatal("unexpected fields without hub support")
	}
	legacy(old.Body.Bytes())
	check := func(method string, ids ...string) {
		t.Helper()
		raw := pinProfile(t, s, method)
		legacy(raw)
		var profile struct {
			Pins []conversationPin `json:"pinned_conversations"`
		}
		if err := json.Unmarshal(raw, &profile); err != nil {
			t.Fatal(err)
		}
		var want []conversationPin
		for _, id := range ids {
			want = append(want, conversationPin{id, "server"})
		}
		if !slices.Equal(profile.Pins, want) {
			t.Fatalf("%s pins: %v want %v", method, profile.Pins, want)
		}
	}
	check("GET", "side", "lead1", "lead2")
	check("PUT", "side", "lead1", "lead2")
	edit := func(method, id string, changed bool) {
		t.Helper()
		code, out := doRoute(t, s, method, "/api/v1/assistant/conversations/"+id+"/pin", "", roleFull)
		if code != 200 || string(out["conversation_id"]) != `"`+id+`"` || (string(out["pinned"]) == "true") != (method == "POST") || (string(out["changed"]) == "true") != changed {
			t.Fatalf("%s %s: %d %s", method, id, code, out)
		}
	}
	edit("DELETE", "lead1", true)
	edit("DELETE", "lead1", false)
	check("GET", "side", "lead2")
	check("PUT", "side", "lead2")
	if !s.supervises(t.Context(), "lead1") {
		t.Fatal("unpin ended supervision")
	}
	edit("POST", "lead1", true)
	edit("POST", "lead1", false)
	edit("POST", "other", true)
	check("GET", "other", "lead1", "side", "lead2")
}

func TestConversationPinsAccessAndLifecycle(t *testing.T) {
	s, _ := directionRouteEnv(t, "side", "bg")
	setSettings(t, s, func(v *Settings) { v.BackgroundSupervisor = "bg" })
	pinProfile(t, s, "PUT")
	const path = "/api/v1/assistant/conversations/"
	for _, tc := range []struct {
		id, role string
		code     int
	}{{"side", "readonly", 403}, {"conv1", roleFull, 409}, {"bg", roleFull, 409}, {"missing", roleFull, 404}} {
		if code, out := doRoute(t, s, "POST", path+tc.id+"/pin", "", tc.role); code != tc.code {
			t.Fatalf("%v: %d %s", tc, code, out)
		}
	}
	ctx := t.Context()
	if _, err := s.makeDirection(ctx, "side", "", "", ""); err != nil || !s.settings(ctx).hasConversationPin("side") {
		t.Fatalf("first promotion: %v", err)
	}
	if w := serve(s, "DELETE", path+"side/pin", ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if _, err := s.makeDirection(ctx, "side", "", "", ""); err != nil || s.settings(ctx).hasConversationPin("side") {
		t.Fatalf("repeat promotion: %v", err)
	}
	if w := serve(s, "POST", path+"side/pin", ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if _, err := s.setArchived(ctx, "server", "side", true, titleByUser); err != nil || s.settings(ctx).hasConversationPin("side") {
		t.Fatalf("archive: %v", err)
	}
}

func TestConversationPinsKeepSupervision(t *testing.T) {
	e := newUnpinEnv(t)
	if w := serve(e.s, "DELETE", "/api/v1/assistant/conversations/lead1/pin", ""); w.Code != 200 {
		t.Fatal(w.Body)
	}
	cfg := e.s.settings(t.Context())
	for _, task := range []Todo{e.planned, e.transferred, e.failed} {
		if got := e.s.digestTo(t.Context(), cfg, superviseSignal{Todo: task.ID, Kind: sigReport}); got != "lead1" {
			t.Fatalf("report for %s went to %s", task.ID, got)
		}
	}
}
