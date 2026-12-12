package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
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
		quote := clip(v.Quote, 400)
		if v.Correction != "" {
			// Only the effective fields are current. The original utterance may contain a transcription error.
			quote = ""
		}
		in.Current = append(in.Current, ownerPrior{v.ID, v.Topic, v.scopeName(), v.Kind, v.Choice, quote, v.Condition, v.Alternative, v.Reason, v.ReviewWhen})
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

func (s *Service) judgeOwnerInput(ctx context.Context, machine string, d OwnerDecision) ([]OwnerDecision, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	q := &s.ownerMemory
	key := [2]string{d.Conversation, d.MessageID}
	if d.MessageID != "" {
		for _, seen := range q.recent {
			if seen == key {
				return nil, nil
			}
		}
	}
	history, err := s.ownerHistory(ctx)
	if err != nil {
		return nil, err
	}
	if ownerSendRecorded(history, d) {
		return nil, nil
	}
	if !s.stillOwnerScope(ctx, machine, d) {
		return nil, nil
	}
	in := ownerEvidence(d, latestOwnerDecisions(history))
	raw, err := json.Marshal(in)
	if err != nil {
		return nil, nil
	}
	var reply struct {
		Changes []ownerChange `json:"changes"`
	}
	client, _, err := s.resolvePurposeClientMode(ctx, "kb", "owner memory", purposePrimaryOnly)
	if err != nil {
		return nil, err
	}
	if err := client.JSONMaxNoThinking(ctx, prompts.RenderOwnerSemantic(), string(raw), 2400, &reply); err != nil {
		return nil, err
	}
	if reply.Changes == nil {
		return nil, errors.New("missing owner judgment")
	}
	var saved []OwnerDecision
	if changes := in.validate(d, reply.Changes); len(changes) > 0 {
		if !s.stillOwnerScope(ctx, machine, d) {
			return nil, nil
		}
		saved, err = s.saveOwnerChanges(ctx, changes)
		if err != nil {
			return nil, err
		}
	}
	if d.MessageID != "" {
		q.recent[q.next] = key
		q.next = (q.next + 1) % len(q.recent)
	}
	return saved, nil
}

func (s *Service) stillOwnerScope(ctx context.Context, machine string, d OwnerDecision) bool {
	project, ok := s.ownerDecisionScope(ctx, machine, d.Conversation)
	return ok && project == d.Project && s.ownersPersonal(ctx, machine, d.Conversation)
}
