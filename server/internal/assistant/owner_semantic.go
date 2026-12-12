package assistant

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/nwverse/persona/server/internal/assistant/ownerwords/source"
	"github.com/nwverse/persona/server/internal/prompts"
)

func safeOwnerInput(text string) bool {
	return len(text) <= 8192 && !source.NotOwnerWords(text) && prompts.DeliveredSource(text) == nil &&
		!strings.Contains(strings.ToLower(text), "<persona-") && !strings.HasPrefix(text, ">") &&
		!strings.Contains(text, "\n>") && !strings.Contains(text, "```") &&
		!lessonHasSecret(text) && !hasOutboundPrivacySignal(text)
}

// No goroutine holds a settings lock across inference. Each turn can wait for
// the preceding judgment without waiting for its own input or Wiki I/O.
type ownerMemoryQueue struct {
	mu     sync.Mutex
	tail   *ownerPending
	recent [128][2]string
	next   int
}
type ownerPending struct {
	session, text  string
	previous, done chan struct{}
}

func (q *ownerMemoryQueue) wait(ctx context.Context, session, query string) {
	q.mu.Lock()
	last := q.tail
	q.mu.Unlock()
	if last == nil {
		return
	}
	wait := last.done
	if last.session == session && last.text == strings.TrimSpace(query) {
		wait = last.previous
	}
	if wait == nil {
		return
	}
	// The node has an eight-second budget for the entire context.
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	select {
	case <-wait:
	case <-ctx.Done():
	}
}

func (s *Service) queueOwnerInput(ctx context.Context, machine string, d OwnerDecision) {
	q := &s.ownerMemory
	pending := &ownerPending{session: d.Conversation, text: d.Quote, done: make(chan struct{})}
	q.mu.Lock()
	if q.tail != nil {
		pending.previous = q.tail.done
	}
	q.tail = pending
	q.mu.Unlock()
	ctx = context.WithoutCancel(ctx)
	s.goWorkerOutcome(func() {
		if pending.previous != nil {
			<-pending.previous
		}
		saved := s.judgeOwnerInput(ctx, machine, d)
		q.mu.Lock()
		if q.tail == pending {
			q.tail = nil
		}
		close(pending.done)
		q.mu.Unlock()
		if syncOwnerWiki != nil && len(saved) > 0 {
			wiki, cancel := context.WithTimeout(ctx, 2*time.Minute)
			defer cancel()
			for _, v := range saved {
				syncOwnerWiki(wiki, s, v)
			}
		}
	})
}

type ownerPrior struct {
	ID          string `json:"id"`
	Topic       string `json:"topic"`
	Scope       string `json:"scope"`
	Kind        string `json:"kind"`
	Choice      string `json:"choice"`
	Quote       string `json:"quote"`
	Condition   string `json:"condition,omitempty"`
	Alternative string `json:"alternative,omitempty"`
	Reason      string `json:"reason,omitempty"`
	ReviewWhen  string `json:"review_when,omitempty"`
}
type ownerSemanticInput struct {
	Utterance string          `json:"utterance"`
	Project   string          `json:"project"`
	Current   []ownerPrior    `json:"current"`
	Catalog   json.RawMessage `json:"wiki_catalog,omitempty"`
}

func (d OwnerDecision) scopeName() string {
	if d.Project != "" {
		return "project"
	}
	if d.Scope == "personal" {
		return d.Scope
	}
	return "unassigned"
}

func ownerEvidence(d OwnerDecision, current []OwnerDecision) ownerSemanticInput {
	in := ownerSemanticInput{Utterance: d.Quote, Project: d.Project, Current: []ownerPrior{}}
	for _, v := range current {
		if v.Project != d.Project && v.Scope != "personal" {
			continue
		}
		in.Current = append(in.Current, ownerPrior{v.ID, v.Topic, v.scopeName(), v.Kind, v.Choice, clip(v.Quote, 400), v.Condition, v.Alternative, v.Reason, v.ReviewWhen})
		if len(in.Current) >= 48 {
			break
		}
	}
	if ownerWikiCatalog != nil {
		catalog := ownerWikiCatalog(d.Project)
		if len(catalog) <= 16384 && strings.HasPrefix(catalog, "[") && json.Valid([]byte(catalog)) && !lessonHasSecret(catalog) && !hasOutboundPrivacySignal(catalog) {
			in.Catalog = json.RawMessage(catalog)
		}
	}
	return in
}

func (s *Service) judgeOwnerInput(ctx context.Context, machine string, d OwnerDecision) []OwnerDecision {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	q := &s.ownerMemory
	key := [2]string{d.Conversation, d.MessageID}
	if d.MessageID != "" {
		for _, seen := range q.recent {
			if seen == key {
				return nil
			}
		}
	}
	history, err := s.ownerHistory(ctx)
	if err != nil || ownerSendRecorded(history, d) {
		return nil
	}
	if !s.stillOwnerScope(ctx, machine, d) {
		return nil
	}
	in := ownerEvidence(d, latestOwnerDecisions(history))
	raw, err := json.Marshal(in)
	if err != nil {
		return nil
	}
	var reply struct {
		Changes []ownerChange `json:"changes"`
	}
	if err := s.purposeModelFor("kb", "owner memory").JSONMaxNoThinking(ctx, prompts.RenderOwnerSemantic(), string(raw), 2400, &reply); err != nil {
		s.logf("owner memory: judgment unavailable")
		return nil
	}
	var saved []OwnerDecision
	if changes := in.validate(d, reply.Changes); len(changes) > 0 {
		if !s.stillOwnerScope(ctx, machine, d) {
			return nil
		}
		saved, err = s.saveOwnerChanges(ctx, changes)
		if err != nil {
			s.logf("owner memory: could not commit judgment")
			return nil
		}
	}
	if d.MessageID != "" {
		q.recent[q.next] = key
		q.next = (q.next + 1) % len(q.recent)
	}
	return saved
}

func (s *Service) stillOwnerScope(ctx context.Context, machine string, d OwnerDecision) bool {
	project, ok := s.ownerDecisionScope(ctx, machine, d.Conversation)
	return ok && project == d.Project && s.ownersPersonal(ctx, machine, d.Conversation)
}
