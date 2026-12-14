package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	approvalops "github.com/nwverse/persona/server/internal/approval"
	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/devicewire"
	"github.com/nwverse/persona/server/internal/proto"
)

func briefingView(t *testing.T, s *Service, state string) assistantwire.ModuleSwitchView {
	t.Helper()
	method, body := http.MethodGet, ""
	if state != "" {
		method, body = http.MethodPut, `{"module":"briefing","state":"`+state+`"}`
	}
	r := httptest.NewRequest(method, assistantwire.ModulesPath, strings.NewReader(body))
	r.Header.Set(assistantwire.ManagerHeader, s.managerIdentity())
	r.Header.Set(RoleHeader, roleFull)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	var view assistantwire.ModuleSwitchView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &view) != nil {
		t.Fatalf("modules: %d %s", w.Code, w.Body)
	}
	return view
}

func TestBriefingLiveSwitch(t *testing.T) {
	needsBriefingModule(t)
	ctx := t.Context()
	st := &memStore{}
	mustDo(t, st.PutSetting(ctx, modulesKey, ModuleSwitch{Disabled: []string{briefingID}}))
	s := New(Options{ID: "test", Hub: newFakeHub(), Store: func() Store { return st }, ModulesOff: ReadModuleSwitch(ctx, st, t.Logf), Logf: testLogf(t)})
	if s.briefingOn() {
		t.Fatal("started on")
	}
	change, err := s.setModuleSwitch(ctx, json.RawMessage(`{"disabled":["briefing","task-workspace"]}`))
	mustDo(t, err)
	for _, state := range []string{"enabled", "disabled", "enabled"} {
		v := briefingView(t, s, state)
		on := state == "enabled"
		if !slices.Equal(v.HotReload, []string{briefingID}) || len(v.Draining) > 0 || v.RestartRequired ||
			slices.Contains(v.Loaded, briefingID) != on || slices.Contains(v.Disabled, briefingID) == on ||
			slices.Contains(s.moduleFeatures(), "module.briefing") != on || slices.Contains(ownSettingKeys(s), "assistant.briefing_waits") != on || s.briefingOn() != on {
			t.Fatalf("%s: %+v", state, v)
		}
	}
	if _, err := change.apply(ctx); !errors.Is(err, approvalops.ErrStale) || !s.briefingOn() {
		t.Fatalf("stale settings replacement: %v", err)
	}
}

func TestBriefingLiveDrain(t *testing.T) {
	needsBriefingModule(t)
	st := &sideFeedStore{}
	f := newFakeHub().withMachine()
	s := withSettings(t, f, New(Options{Hub: f, Store: func() Store { return st }, ModulesOff: ReadModuleSwitch(t.Context(), st, t.Logf), Logf: testLogf(t)}))
	s.fleet.interactions = map[string]*pending{}
	task := Task{ID: "morning", Title: "Morning", Facts: true}
	s.prepareRoutineFacts(t.Context(), &task, time.Now(), nil)
	if task.factsText == "" {
		t.Fatal("missing facts")
	}
	v := briefingView(t, s, "disabled")
	if !slices.Contains(v.Disabled, briefingID) || !slices.Contains(v.Loaded, briefingID) || !slices.Contains(v.Draining, briefingID) || v.RestartRequired {
		t.Fatalf("busy switch: %+v", v)
	}
	next := Task{ID: "next", Facts: true}
	s.prepareRoutineFacts(t.Context(), &next, time.Now(), nil)
	if next.factsText != "" || !s.briefingFor(task) || s.briefingFor(next) {
		t.Fatal("lost original admission or accepted new work")
	}
	s.finishBriefing(next)
	s.briefSent(ScheduleRun{ID: "r1", RefID: task.ID, SessionID: "c1", Due: time.Now()})
	s.briefReached("c1")
	s.finishBriefing(task)
	if v = briefingView(t, s, ""); len(v.Draining) != 0 || slices.Contains(v.Loaded, briefingID) || v.RestartRequired {
		t.Fatalf("after delivery: %+v", v)
	}
	run := s.briefOf("c1")
	if run == nil || run.Facts == nil || run.Label != "Morning" {
		t.Fatalf("delivery lost: %+v", run)
	}
	items, _, err := s.feed(t.Context(), "c1", time.Time{})
	if err != nil || !slices.ContainsFunc(items, func(item FeedItem) bool { return item.Kind == feedBrief && item.Ref == task.ID }) {
		t.Fatalf("feed missing: %v %v", items, err)
	}
	briefingView(t, s, "enabled")
	if s.briefOf("c1") == nil {
		t.Fatal("session missing after re-enable")
	}
}

func TestBriefingLiveTool(t *testing.T) {
	needsBriefingModule(t)
	s, _ := toolConfirmationFixture(t)
	args := json.RawMessage(`{"action":"set","key":"modules","value":{"disabled":["briefing"]}}`)
	proof := proto.SourcePermission{At: time.Now(), Session: "c1", Generation: "p1", Class: "bypass", Digest: proto.SourceCallDigest("persona_settings", args)}
	ctx, cancel := context.WithTimeout(devicewire.WithSourcePermission(t.Context(), proof), 3*time.Second)
	defer cancel()
	out := s.mcpCallWithOrigin(ctx, "server", "c1", "persona_settings", args, true, OriginUser)
	if out.IsError || s.briefingOn() || len(s.pendingQuestions())+len(s.pendingInteractions()) != 0 {
		t.Fatalf("full access settings: %+v", out)
	}
}

func TestBriefingLiveLateCard(t *testing.T) {
	needsLarkLayer(t)
	e := newBriefRunEnv(t, true)
	st := &memStore{}
	e.s.setStore(func() Store { return st })
	briefingView(t, e.s, "disabled")
	e.s.setStore(nil)
	e.mirror()
	if cards := e.cards(); len(cards) != 1 || !strings.Contains(cards[0], briefSummary) || !strings.Contains(cards[0], "旧的问题") {
		t.Fatalf("lost briefing card: %v", cards)
	}
}
