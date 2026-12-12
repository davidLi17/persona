package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
)

const (
	ownerDecisionsQuery = "owner_decisions_query"
	ownerDecisionEdit   = "owner_decision_edit"
)

// Only authenticated, unwrapped app sends reach note. Keep a bounded proof
// of the full text, not a transcript or another copy of the owner's words.
// Unlike humanSends (for approvals), this also covers a side's first question.
type ownerEditInput struct {
	machine, conversation, project, message string
	at                                      time.Time
	digest                                  [sha256.Size]byte
}

type ownerEditInputs struct {
	mu     sync.Mutex
	recent [64]ownerEditInput
	next   int
}

func (b *ownerEditInputs) note(machine string, d OwnerDecision) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recent[b.next] = ownerEditInput{machine, d.Conversation, d.Project, d.MessageID, d.At, sha256.Sum256([]byte(d.Quote))}
	b.next = (b.next + 1) % len(b.recent)
}

func (b *ownerEditInputs) clearBefore(machine, session string, at time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, in := range b.recent {
		if in.machine == machine && in.conversation == session && !in.at.After(at) {
			b.recent[i] = ownerEditInput{}
		}
	}
}

func (b *ownerEditInputs) source(machine, session, project, quote string) (OwnerDecisionEditSource, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var last ownerEditInput
	for _, in := range b.recent {
		if in.machine == machine && in.conversation == session && in.at.After(last.at) {
			last = in
		}
	}
	if last.message == "" || last.project != project || time.Since(last.at) > 15*time.Minute ||
		quote == "" || last.digest != sha256.Sum256([]byte(quote)) {
		return OwnerDecisionEditSource{}, false
	}
	return OwnerDecisionEditSource{Machine: machine, Conversation: session, MessageID: last.message, Quote: quote, At: last.at}, true
}

// The side inherits scope, never its parent's proof of a correction.
func (s *Service) ownerDecisionToolScope(ctx context.Context, machine, session string) (string, bool) {
	if session == "" || isOutwardReader(ctx) || terminalIdentity(ctx, machine, session) != "" ||
		!s.ownersPersonal(ctx, machine, session) || s.agentCallerSpace(ctx, machine, session) != "" {
		return "", false
	}
	parent, side, err := s.asideAuthority(ctx, machine, session, "")
	if err != nil || (!side && !s.isMain(ctx, session)) || s.outwardReader(ctx, machine, parent) || s.outwardReader(ctx, machine, session) {
		return "", false
	}
	return s.ownerDecisionScope(ctx, machine, session)
}

func (s *Service) ownerDecisionTools(ctx context.Context, machine, session string) []proto.Tool {
	if _, ok := s.ownerDecisionToolScope(ctx, machine, session); !ok {
		return nil
	}
	return localizedMCPTools(toolsNamed([]string{ownerDecisionsQuery, ownerDecisionEdit}), s.toolLanguage(ctx))
}

func (s *Service) toolOwnerDecisions(ctx context.Context, machine, session, name string, args json.RawMessage) (string, error) {
	project, ok := s.ownerDecisionToolScope(ctx, machine, session)
	if !ok {
		return "", ErrOwnerDecisionForbidden
	}
	if name == ownerDecisionsQuery {
		return s.queryOwnerDecisions(ctx, machine, session, args)
	}

	var edit struct {
		ID         string             `json:"id"`
		OwnerQuote string             `json:"owner_quote"`
		Patch      OwnerDecisionPatch `json:"patch"`
	}
	if err := jsonv2.Unmarshal(args, &edit, jsonv2.RejectUnknownMembers(true)); err != nil || edit.ID == "" {
		return "", conversationsInvalid(name, "provide the current id, owner_quote and only corrected fields in patch")
	}
	views, err := s.OwnerDecisionViews(ctx, machine, session)
	if err != nil {
		return "", err
	}
	src, ok := s.ownerEdits.source(machine, session, project, strings.TrimSpace(edit.OwnerQuote))
	if !ok {
		return "", errors.New("no matching recent owner correction in this chat; ask the owner here, never reconstruct or reuse an earlier message")
	}
	item, err := s.EditOwnerDecision(ctx, edit.ID, edit.Patch, src)
	if errors.Is(err, ErrOwnerDecisionConflict) || errors.Is(err, ErrOwnerDecisionNotFound) {
		return "", errors.New("record unavailable or changed; re-read owner_decisions_query and check the correction before any further edit")
	}
	if err != nil {
		return "", err
	}

	// Compare the requested revision with the committed result. An identical
	// replay can return an already committed item without a current base.
	changes := map[string]map[string]string{}
	for _, before := range views {
		if before.ID != edit.ID {
			continue
		}
		for _, field := range []struct{ key, from, to string }{
			{"choice", before.Choice, item.Choice}, {"condition", before.Condition, item.Condition},
			{"alternative", before.Alternative, item.Alternative}, {"reason", before.Reason, item.Reason},
			{"review_when", before.ReviewWhen, item.ReviewWhen},
		} {
			if field.from != field.to {
				changes[field.key] = map[string]string{"from": field.from, "to": field.to}
			}
		}
		break
	}
	out, err := json.Marshal(map[string]any{"item": item, "changes": changes})
	return string(out), err
}

func (s *Service) queryOwnerDecisions(ctx context.Context, machine, session string, args json.RawMessage) (string, error) {
	var q struct {
		ID     string `json:"id"`
		Query  string `json:"query"`
		Offset int    `json:"offset"`
	}
	if err := jsonv2.Unmarshal(args, &q, jsonv2.RejectUnknownMembers(true)); err != nil || q.Offset < 0 || (q.ID != "" && (q.Query != "" || q.Offset != 0)) {
		return "", conversationsInvalid(ownerDecisionsQuery, "use id alone, or query with an optional nonnegative offset")
	}
	views, err := s.OwnerDecisionViews(ctx, machine, session)
	if err != nil {
		return "", err
	}
	needle := strings.ToLower(strings.TrimSpace(q.Query))
	items := []OwnerDecisionView{}
	var next *int
	offset := q.Offset
	for _, v := range views {
		if q.ID != "" && v.ID != q.ID {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(strings.Join([]string{
			v.Topic, v.Choice, v.Condition, v.Alternative, v.Reason, v.ReviewWhen, v.Quote, v.Correction,
		}, "\n")), needle) {
			continue
		}
		if offset > 0 {
			offset--
			continue
		}
		if len(items) == 10 {
			next = new(q.Offset + len(items))
			break
		}
		items = append(items, v)
	}
	out, err := json.Marshal(map[string]any{"items": items, "next_offset": next})
	return string(out), err
}
