package assistant

import (
	"context"
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nwverse/persona/server/internal/assistant/ownerwords/source"
)

const wikiReceiptsKey = "assistant.owner_wiki.v1"

// Only the last attempt and last verified binding for each topic are needed.
// Text and provenance stay in owner_decisions. Readers never wait for Python.
type wikiReceipt struct {
	ID, State, Anchor, Revision, Commit string
	RetryAt                             time.Time
}
type wikiReceipts map[string]wikiReceipt
type wikiBook struct {
	writer   sync.Mutex
	snapshot atomic.Pointer[wikiReceipts]
}

func init() {
	ownerWikiCatalog = func(project string) string { return installedWiki().catalog(project) }
	syncOwnerWiki = func(ctx context.Context, s *Service, d OwnerDecision) {
		if wikiAllowed(d) {
			s.writeOwnerWiki(ctx, d)
		}
	}
	retryOwnerWiki = func(ctx context.Context, s *Service, decisions []OwnerDecision) {
		for _, d := range decisions {
			if !wikiAllowed(d) {
				continue
			}
			rows, ok := s.wikiSnapshot(ctx)
			if !ok {
				return
			}
			if rows[wikiKey(d)].due(d.ID) {
				s.writeOwnerWiki(ctx, d)
				return // one local operation per idle pass
			}
		}
	}
	ownerWikiStatus = wikiStatus
}

func wikiAllowed(d OwnerDecision) bool {
	return d.WikiEligible && d.ID != "" && d.Topic != "" && d.Conversation != "" && d.MessageID != "" && !d.At.IsZero() &&
		!source.NotOwnerWords(d.Quote) && (d.Kind == "decision" || d.Kind == "knowledge") &&
		(d.Scope == "personal" && d.Project == "" || d.Scope == "project" && d.Project != "") &&
		d.WikiAnchor != "" && strings.TrimSpace(d.WikiTitle) != "" && strings.TrimSpace(d.Choice) != ""
}

func wikiKey(d OwnerDecision) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(d.Scope+"\x00"+d.Project+"\x00"+d.Topic)))[:24]
}

func (r wikiReceipt) due(id string) bool {
	return r.ID != id || (!r.RetryAt.IsZero() && !time.Now().Before(r.RetryAt))
}

func (s *Service) wikiSnapshot(ctx context.Context) (wikiReceipts, bool) {
	snap := &s.memoryWiki.snapshot
	if p := snap.Load(); p != nil {
		return *p, true
	}
	rows := wikiReceipts{}
	st := s.store()
	if st == nil {
		return nil, false
	}
	if _, err := st.Setting(ctx, wikiReceiptsKey, &rows); err != nil || rows == nil {
		return nil, false
	}
	snap.CompareAndSwap(nil, &rows)
	return *snap.Load(), true
}

func wikiStatus(ctx context.Context, s *Service, d OwnerDecision) string {
	if d.Kind == "" {
		return ""
	}
	if !wikiAllowed(d) {
		return "仅保留在 Persona"
	}
	rows, ok := s.wikiSnapshot(ctx)
	if !ok {
		return "Wiki 状态暂不可用"
	}
	r := rows[wikiKey(d)]
	if d.ID != r.ID {
		return "Wiki 等待同步"
	}
	switch r.State {
	case "synced":
		return "Wiki 已同步四端 · " + r.Commit
	case "conflict":
		return "Wiki 旧内容不完整或版本不匹配，已保留原文"
	case "edited":
		return "Wiki 或客户端有本地改动，处理后自动重试"
	case "blocked":
		return "Wiki 校验未通过，仅保留在 Persona"
	default:
		return "Wiki 暂未完成同步，稍后自动重试"
	}
}

func (s *Service) writeOwnerWiki(ctx context.Context, d OwnerDecision) {
	s.memoryWiki.writer.Lock()
	defer s.memoryWiki.writer.Unlock()

	// An idle snapshot or an asynchronous callback can outlive a correction.
	// Only the current, persisted owner revision can reach the engine.
	current, err := s.CurrentOwnerDecisions(ctx)
	if err != nil || !slices.Contains(current, d) {
		return
	}
	rows, ok := s.wikiSnapshot(ctx)
	key := wikiKey(d)
	r := rows[key]
	if !ok || !r.due(d.ID) {
		return
	}

	result := installedWiki().write(ctx, d, r)
	r.ID, r.State, r.RetryAt = d.ID, result.State, time.Time{}
	switch result.State {
	case "synced":
		r.Anchor, r.Revision, r.Commit = result.Anchor, result.Revision, result.Commit
	case "conflict", "blocked":
	default:
		r.RetryAt = time.Now().Add(5 * time.Minute)
	}
	next := maps.Clone(rows)
	next[key] = r
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if s.store().PutSetting(persist, wikiReceiptsKey, next) == nil {
		s.memoryWiki.snapshot.Store(&next)
	}
}
