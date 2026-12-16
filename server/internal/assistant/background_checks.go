package assistant

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/nwverse/persona/server/internal/assistant/periodic"
)

type backgroundChecks struct {
	rotate, dream, fresh, nudge, handoff periodic.Signal
}

func newBackgroundChecks() backgroundChecks {
	return backgroundChecks{
		rotate: make(periodic.Signal, 1), dream: make(periodic.Signal, 1), fresh: make(periodic.Signal, 1),
		nudge: make(periodic.Signal, 1), handoff: make(periodic.Signal, 1),
	}
}

func (s *Service) managerSettingsChanged() {
	s.checks.dream.Notify()
	s.checks.fresh.Notify()
	if s.knowledge != nil {
		s.knowledge.HistorySettingsChanged()
	}
}

// Watch the parent of manager.json so atomic replacements
// keep working without a minute-by-minute file read when disabled.
func (s *Service) watchBackgroundConfig(ctx context.Context) {
	if s.repositoryConfig == "" {
		return
	}
	file, err := filepath.Abs(s.repositoryConfig)
	if err != nil {
		s.logf("background settings path: %v", err)
		return
	}
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		s.logf("background settings watcher: %v", err)
		return
	}
	defer watcher.Close()
	if err := watcher.Add(filepath.Dir(file)); err != nil {
		s.logf("background settings watch: %v", err)
		return
	}
	s.reloadBackgroundConfig()
	// Windows may report a rename before its writer releases the file.
	// Coalesce the write burst and read once after the replacement settles.
	var reload <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-watcher.Events:
			if !ok {
				return
			}
			if strings.EqualFold(ev.Name, file) {
				reload = time.After(100 * time.Millisecond)
			}
		case <-reload:
			reload = nil
			s.reloadBackgroundConfig()
		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			s.logf("background settings watch: %v", err)
			s.reloadBackgroundConfig()
		}
	}
}

// History is a live, file-only option. Change the copy seen by the import
// without reopening the knowledge base or applying unrelated settings.
// The saved dreaming switch still takes precedence over the file default.
func (s *Service) reloadBackgroundConfig() {
	s.checks.fresh.Notify()
	b, ok := s.hub.(*BusHub)
	if !ok {
		return
	}
	own, err := readOwnConfig(s.repositoryConfig)
	if err != nil {
		s.logf("background settings reload: %v", err)
		return
	}
	b.mu.Lock()
	if b.hello.KB != nil {
		kb := *b.hello.KB
		kb.History = nil
		if own.KB != nil && !own.KB.ReadOnly && (own.KB.Enabled == nil || *own.KB.Enabled) {
			kb.History = own.KB.History
		}
		b.hello.KB = &kb
	}
	before := b.hello.Assistant.MemoryDreaming
	b.hello.Assistant.MemoryDreaming = b.defaultDreaming
	if own.Assistant != nil {
		b.hello.Assistant.MemoryDreaming = own.Assistant.MemoryDreaming
	}
	changed := before != b.hello.Assistant.MemoryDreaming
	b.mu.Unlock()
	if changed {
		s.checks.dream.Notify()
	}
	if s.knowledge != nil {
		s.knowledge.HistorySettingsChanged()
	}
}
