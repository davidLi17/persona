package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"

	approvalops "github.com/nwverse/persona/server/internal/approval"
	"github.com/nwverse/persona/server/internal/assistant/kernel"
	"github.com/nwverse/persona/server/internal/modapi"
)

const briefingID = "briefing"

// Only the built-in facts provider can switch live. Its runner and the route
// for answers on previously delivered cards survive the switch.
type briefingSwitch struct {
	offView *kernel.Kernel
	mu      sync.Mutex
	off     bool
	runs    int
}

func (s *Service) moduleView() (*kernel.Kernel, bool) {
	b := &s.briefSwitch
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.off {
		return b.offView, b.runs > 0
	}
	return s.modules, false
}

func (s *Service) currentModules() *kernel.Kernel {
	k, _ := s.moduleView()
	return k
}

// Serialize both writers through commit and publication. Compare a proposal
// against the locked row so it cannot replace a more recent single edit.
type moduleUpdater interface {
	UpdateSetting(context.Context, string, func(json.RawMessage) (json.RawMessage, error)) (json.RawMessage, error)
}

func (s *Service) updateModuleSwitchLocked(ctx context.Context, st moduleUpdater, edit func(ModuleSwitch) (ModuleSwitch, error)) (ModuleSwitch, error) {
	var saved ModuleSwitch
	_, err := st.UpdateSetting(ctx, modulesKey, func(raw json.RawMessage) (json.RawMessage, error) {
		var before ModuleSwitch
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &before); err != nil {
				return nil, err
			}
		}
		before = canonicalModuleSwitch(before)
		next, err := edit(canonicalModuleSwitch(before))
		if err != nil {
			return nil, err
		}
		saved = canonicalModuleSwitch(next)
		if saved.equal(before) {
			return nil, nil
		}
		return json.Marshal(saved)
	})
	if err != nil {
		return ModuleSwitch{}, err
	}
	b := &s.briefSwitch
	if b.offView != nil {
		b.mu.Lock()
		off := slices.Contains(saved.Disabled, briefingID)
		changed := b.off != off
		b.off = off
		b.mu.Unlock()
		if changed {
			s.mcpChanges.Notify()
			if h, ok := s.currentHub().(interface{ PublishManagerStatus() }); ok {
				h.PublishManagerStatus()
			}
		}
	}
	return saved, nil
}

func (s *Service) replaceModuleSwitch(ctx context.Context, st Store, before, next ModuleSwitch) error {
	u, ok := st.(moduleUpdater)
	if !ok {
		return errors.New("module settings unavailable")
	}
	s.moduleWrites.Lock()
	defer s.moduleWrites.Unlock()
	_, err := s.updateModuleSwitchLocked(ctx, u, func(current ModuleSwitch) (ModuleSwitch, error) {
		if !current.equal(before) {
			return ModuleSwitch{}, approvalops.ErrStale
		}
		return next, nil
	})
	return err
}

// The dispatch copy, never the saved Task, captures admission before gathering
// facts. A watcher inherits that choice until completion, including fallback.
type briefingAdmission struct {
	modules *kernel.Kernel
}

func (s *Service) admitBriefing(t *Task) {
	b := &s.briefSwitch
	if b.offView == nil || (!t.Facts && !t.Report) {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.off {
		t.briefing = &briefingAdmission{b.offView}
		return
	}
	b.runs++
	t.briefing = &briefingAdmission{s.modules}
}

func (s *Service) finishBriefing(t Task) {
	if t.briefing == nil || t.briefing.modules != s.modules {
		return
	}
	b := &s.briefSwitch
	b.mu.Lock()
	b.runs--
	b.mu.Unlock()
}

func (s *Service) taskModules(t Task) *kernel.Kernel {
	if t.briefing != nil {
		return t.briefing.modules
	}
	return s.currentModules()
}

func (s *Service) briefingFor(t Task) bool {
	_, ok := s.taskModules(t).ScheduleFacts()
	return ok
}

func factsRunner(k *kernel.Kernel) (modapi.ScheduleFactsRunner, bool) {
	f, ok := k.ScheduleFacts()
	if !ok || f.Runner == nil {
		return nil, false
	}
	return f.Runner, true
}
