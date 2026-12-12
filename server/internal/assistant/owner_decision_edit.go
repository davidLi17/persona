package assistant

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrOwnerDecisionInvalid   = errors.New("invalid owner decision edit")
	ErrOwnerDecisionForbidden = errors.New("owner decision outside caller scope")
	ErrOwnerDecisionNotFound  = errors.New("owner decision not found")
	ErrOwnerDecisionConflict  = errors.New("owner decision changed")
)

// ID identifies exactly one revision. Only fields supplied by the owner are replaced.
type OwnerDecisionPatch struct {
	Choice      *string `json:"choice,omitempty"`
	Condition   *string `json:"condition,omitempty"`
	Alternative *string `json:"alternative,omitempty"`
	Reason      *string `json:"reason,omitempty"`
	ReviewWhen  *string `json:"review_when,omitempty"`
}

// Constructed by the authenticated panel or by the tool after verifying the owner's send.
// Never decode this from the edit request.
type OwnerDecisionEditSource struct {
	Panel                                   bool
	Machine, Conversation, MessageID, Quote string
	At                                      time.Time
}

type OwnerDecisionView struct {
	ID                     string    `json:"id"`
	Topic                  string    `json:"topic"`
	Scope                  string    `json:"scope"`
	Project                string    `json:"project"`
	Kind                   string    `json:"kind"`
	Choice                 string    `json:"choice"`
	Condition              string    `json:"condition"`
	Alternative            string    `json:"alternative"`
	Reason                 string    `json:"reason"`
	ReviewWhen             string    `json:"review_when"`
	Quote                  string    `json:"quote"`
	Conversation           string    `json:"conversation"`
	MessageID              string    `json:"message_id"`
	At                     time.Time `json:"at"`
	Correction             string    `json:"correction,omitempty"`
	CorrectionConversation string    `json:"correction_conversation,omitempty"`
	CorrectionMessageID    string    `json:"correction_message_id,omitempty"`
	ScorePending           bool      `json:"score_pending"`
}

func (d OwnerDecision) view() OwnerDecisionView {
	kind := d.Kind
	if kind == "" && d.Topic == verificationTopic {
		kind = "decision"
	}
	return OwnerDecisionView{
		ID: d.ID, Topic: d.Topic, Scope: d.scopeName(), Project: d.Project, Kind: kind,
		Choice: d.Choice, Condition: d.Condition, Alternative: d.Alternative, Reason: ownerReason(d.Reason), ReviewWhen: d.ReviewWhen,
		Quote: d.Quote, Conversation: d.Conversation, MessageID: d.MessageID, At: d.At,
		Correction: d.Correction, CorrectionConversation: d.CorrectionConversation, CorrectionMessageID: d.CorrectionMessageID,
		ScorePending: d.Correction != "",
	}
}

func (s *Service) ownerEditProject(ctx context.Context, machine, session string) (string, error) {
	if session != "" && s.ownersPersonal(ctx, machine, session) {
		if project, ok := s.ownerDecisionScope(ctx, machine, session); ok {
			return project, nil
		}
	}
	return "", ErrOwnerDecisionForbidden
}

func (s *Service) OwnerDecisionViews(ctx context.Context, machine, session string) ([]OwnerDecisionView, error) {
	project, err := s.ownerEditProject(ctx, machine, session)
	if err != nil {
		return nil, err
	}
	current, err := s.CurrentOwnerDecisions(ctx)
	if err != nil {
		return nil, err
	}
	out := []OwnerDecisionView{}
	for _, d := range current {
		if d.Project == project && d.editable() {
			out = append(out, d.view())
		}
	}
	return out, nil
}

func (d OwnerDecision) editable() bool {
	return d.ID != "" && d.Topic != "" && d.Choice != "" && !d.At.IsZero() &&
		(d.Scope == "" || d.Scope == d.scopeName()) &&
		(d.Kind == "decision" || d.Kind == "knowledge" || d.Kind == "" && d.Topic == verificationTopic)
}

func (d OwnerDecision) sameMeaning(other OwnerDecision) bool {
	return d.Choice == other.Choice && d.Condition == other.Condition && d.Alternative == other.Alternative &&
		ownerReason(d.Reason) == ownerReason(other.Reason) && d.ReviewWhen == other.ReviewWhen
}

func (p OwnerDecisionPatch) apply(d OwnerDecision) (OwnerDecision, error) {
	var edited []string
	for _, field := range []struct{ value, dest *string }{
		{p.Choice, &d.Choice}, {p.Condition, &d.Condition}, {p.Alternative, &d.Alternative}, {p.Reason, &d.Reason}, {p.ReviewWhen, &d.ReviewWhen},
	} {
		if field.value == nil {
			continue
		}
		v := strings.TrimSpace(*field.value)
		if len(v) > 768 || !utf8.ValidString(v) || strings.ContainsAny(v, "<>") || strings.IndexFunc(v, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
			return d, ErrOwnerDecisionInvalid
		}
		*field.dest = v
		edited = append(edited, v)
	}
	if len(edited) == 0 || d.Choice == "" || d.Topic == verificationTopic && d.Choice != selfTestChoice && d.Choice != independentChoice {
		return d, ErrOwnerDecisionInvalid
	}
	text := strings.Join(edited, "\n")
	if lessonHasSecret(text) || hasOutboundPrivacySignal(text) {
		return d, ErrOwnerDecisionInvalid
	}
	d.Reason = ownerReason(d.Reason)
	return d, nil
}

func (s *Service) EditOwnerDecision(ctx context.Context, id string, patch OwnerDecisionPatch, src OwnerDecisionEditSource) (OwnerDecisionView, error) {
	var result OwnerDecisionView
	if strings.TrimSpace(id) == "" {
		return result, ErrOwnerDecisionInvalid
	}
	if check := kbWriteCheckOf(ctx); check != nil {
		for _, v := range []*string{patch.Choice, patch.Condition, patch.Alternative, patch.Reason, patch.ReviewWhen} {
			if v != nil && check(*v) != nil {
				return result, ErrOwnerDecisionForbidden
			}
		}
	}
	var project string
	if src.Panel {
		src = OwnerDecisionEditSource{Panel: true, Quote: "本人在改进页面保存"}
	} else {
		if src.MessageID == "" || src.At.IsZero() || !safeOwnerInput(src.Quote) {
			return result, ErrOwnerDecisionForbidden
		}
		var err error
		project, err = s.ownerEditProject(ctx, src.Machine, src.Conversation)
		if err != nil {
			return result, err
		}
	}
	saved, err := s.appendOwnerChanges(ctx, func(history []OwnerDecision) ([]OwnerDecision, error) {
		var base, current OwnerDecision
		for _, d := range history {
			if d.ID == id {
				if base.ID != "" {
					return nil, ErrOwnerDecisionConflict
				}
				base = d
			}
			if base.ID != "" && d.key() == base.key() {
				current = d
			}
		}
		if !base.editable() {
			return nil, ErrOwnerDecisionNotFound
		}
		if !src.Panel && project != base.Project {
			return nil, ErrOwnerDecisionForbidden
		}
		next, err := patch.apply(base)
		if err != nil {
			return nil, err
		}
		if !src.Panel && next.Alternative != "" && next.Alternative != base.Alternative && !strings.Contains(src.Quote, next.Alternative) {
			return nil, ErrOwnerDecisionInvalid
		}
		if current.ID != id {
			// The asynchronous judge may have already committed this exact
			// send. Acknowledge it only if the entire intended result matches.
			replay := current.Correction == src.Quote && current.CorrectionConversation == src.Conversation && current.CorrectionMessageID == src.MessageID
			judged := !src.Panel && current.Correction == "" && current.Conversation == src.Conversation &&
				current.MessageID == src.MessageID && current.Quote == strings.TrimSpace(src.Quote)
			if current.ReplacesID != id || !current.sameMeaning(next) || (!replay && !judged) {
				return nil, ErrOwnerDecisionConflict
			}
			result = current.view()
			return nil, nil
		}
		if base.sameMeaning(next) {
			result = base.view()
			return nil, nil
		}
		if !src.Panel && src.At.Before(base.At) {
			return nil, ErrOwnerDecisionConflict
		}
		next.ID, next.ReplacesID, next.At = "od_"+randomHex(12), base.ID, time.Now().UTC()
		if base.Choice != next.Choice {
			next.Replaces = base.Choice
		}
		next.Correction, next.CorrectionConversation, next.CorrectionMessageID = src.Quote, src.Conversation, src.MessageID
		next.CorrectionAt = src.At.UTC()
		next.Score, next.ScoreReason, next.WikiReason = 0, "", ""
		result = next.view()
		return []OwnerDecision{next}, nil
	})
	if err != nil {
		return OwnerDecisionView{}, err
	}
	if len(saved) > 0 && saved[0].WikiEligible && syncOwnerWiki != nil {
		s.goWorkerOutcome(func() {
			bound, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
			defer cancel()
			syncOwnerWiki(bound, s, saved[0])
		})
	}
	return result, nil
}
