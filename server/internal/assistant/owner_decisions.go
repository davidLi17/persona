package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/nwverse/persona/server/internal/assistant/ownerwords/source"
	"github.com/nwverse/persona/server/internal/lazyre"
)

const (
	ownerDecisionsKey = "assistant.owner_decisions.v1"
	verificationTopic = "post_merge_verification"
	selfTestChoice    = "self_test"
	independentChoice = "independent"
)

// OwnerDecision is one revision. MessageID names the app send, never a transcript item.
// Only explicit personal scope applies across projects. Empty legacy scope matches Project exactly.
type OwnerDecision struct {
	ID, Topic, Project, Choice                              string
	Quote, Replaces, ReplacesID                             string
	Conversation, MessageID                                 string
	At                                                      time.Time
	Scope, Kind, Condition, Alternative, Reason, ReviewWhen string
	Score                                                   int
	ScoreReason                                             string
	WikiEligible                                            bool
	WikiReason                                              string
	WikiAnchor, WikiRevision, WikiTitle                     string
	// Explicit edits keep the original send intact. ReplacesID links every revision.
	Correction, CorrectionConversation, CorrectionMessageID string
	CorrectionAt                                            time.Time
}

// Only whole, direct commitments. In particular, a pasted checklist, question,
// one-off exception or wrapper around a matching sentence must not grant authority.
const (
	verificationPrefix = `^(?:以后|今后|往后|从今以后|从现在起|接下来都|以后都|今后都)[，,]?(?:每次)?(?:代码|PR)?合并(?:以|之)?后[，,]?`
	separateCheck      = `(?:另派|单独派|额外派|再派|另外派|单独安排|另行安排|单独做|独立)(?:人|一个人|独立)?验收`
	selfCheck          = `(?:由|只要|只需)?(?:开发者|开发人员|开发同学|开发)?(?:自己)?自测(?:通过)?`
	selfCheckEnough    = `(?:就够了?|就行了?|就可以了?|即可|就好|足够了?)`
	noSeparateCheck    = `(?:不用|不必|不要|无需|不需要|不再|别)(?:再)?` + separateCheck
)

var selfTestDecision = lazyre.New(verificationPrefix + `(?:` +
	noSeparateCheck + `(?:[，,。]` + selfCheck + selfCheckEnough + `?)?|` +
	selfCheck + `后?[，,]?` + noSeparateCheck + `|` +
	selfCheck + selfCheckEnough + `)[。！!]?$`)
var independentDecision = lazyre.New(verificationPrefix + `(?:都)?(?:要|需要|请|还是要|还是|必须|恢复|改为|继续)?(?:再)?` + separateCheck + `[。！!]?$`)

func verificationChoice(text string) string {
	if len(text) > 512 || source.NotOwnerWords(text) {
		return ""
	}
	text = strings.ReplaceAll(text, " ", "")
	switch {
	case selfTestDecision.MatchString(text):
		return selfTestChoice
	case independentDecision.MatchString(text):
		return independentChoice
	}
	return ""
}

// CurrentOwnerDecisions returns committed revisions only. Reader-side waits
// for a previous send are scoped to turns and final handoffs, not the panel.
func (s *Service) CurrentOwnerDecisions(ctx context.Context) ([]OwnerDecision, error) {
	history, err := s.ownerHistory(ctx)
	return latestOwnerDecisions(history), err
}

func (s *Service) ownerHistory(ctx context.Context) ([]OwnerDecision, error) {
	var history []OwnerDecision
	if st := s.store(); st != nil {
		_, err := st.Setting(ctx, ownerDecisionsKey, &history)
		return history, err
	}
	return nil, nil
}

type ownerTopic struct {
	topic, project string
	personal       bool
}

func (d OwnerDecision) key() ownerTopic {
	return ownerTopic{d.Topic, d.Project, d.Scope == "personal"}
}

// Older Wiki round trips could copy the writer's trailing label into the
// reason more than once. Leave quoted words and stored history intact.
func ownerReason(text string) string {
	const label = "（来自 Persona 本人确认记录）"
	for {
		prefix, found := strings.CutSuffix(strings.TrimSpace(text), label)
		if !found {
			return text
		}
		text = strings.TrimSpace(prefix)
	}
}

func latestOwnerDecisions(history []OwnerDecision) []OwnerDecision {
	seen := map[ownerTopic]bool{}
	var out []OwnerDecision
	for i := len(history) - 1; i >= 0; i-- {
		d := history[i]
		if !seen[d.key()] {
			seen[d.key()] = true
			d.Reason = ownerReason(d.Reason)
			out = append(out, d)
		}
	}
	return out
}

// Only the authenticated app paths pass original, unwrapped input here.
func (s *Service) recordOwnerDecision(ctx context.Context, machine, session, message, raw string, at time.Time) error {
	text := strings.TrimSpace(raw)
	if session == "" || !safeOwnerInput(text) || !s.ownersPersonal(ctx, machine, session) {
		return nil
	}
	project, ok := s.ownerDecisionScope(ctx, machine, session)
	if !ok {
		return nil
	}
	if check := kbWriteCheckOf(ctx); check != nil && check(text) != nil {
		return nil
	}
	d := OwnerDecision{Conversation: session, MessageID: message, Project: project, Quote: text, At: at.UTC()}
	s.ownerEdits.note(machine, d)
	// Keep the narrow .6 path immediate, including when the model is offline.
	if choice := verificationChoice(text); choice != "" {
		d.Topic, d.Choice, d.Replaces = verificationTopic, choice, "合并后另派验收"
		if choice == independentChoice {
			d.Replaces = "合并后仅由开发者自测"
		}
		bound, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, err := s.saveOwnerChanges(bound, []OwnerDecision{d})
		return err
	}
	s.queueOwnerInput(ctx, machine, d)
	return nil
}

// Semantic judgments and direct edits compare against the same locked history.
func (s *Service) appendOwnerChanges(ctx context.Context, build func([]OwnerDecision) ([]OwnerDecision, error)) ([]OwnerDecision, error) {
	st, ok := s.store().(interface {
		UpdateSetting(context.Context, string, func(json.RawMessage) (json.RawMessage, error)) (json.RawMessage, error)
	})
	if !ok {
		return nil, errors.New("owner decision storage unavailable")
	}
	var saved []OwnerDecision
	_, err := st.UpdateSetting(ctx, ownerDecisionsKey, func(raw json.RawMessage) (json.RawMessage, error) {
		var history []OwnerDecision
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &history); err != nil {
				return nil, err
			}
		}
		next, err := build(history)
		if err != nil || len(next) == 0 {
			return nil, err
		}
		saved = next
		return json.Marshal(append(history, saved...))
	})
	return saved, err
}

func (s *Service) saveOwnerChanges(ctx context.Context, changes []OwnerDecision) ([]OwnerDecision, error) {
	return s.appendOwnerChanges(ctx, func(history []OwnerDecision) ([]OwnerDecision, error) {
		if len(changes) == 0 || ownerSendRecorded(history, changes[0]) {
			return nil, nil
		}
		var saved []OwnerDecision
		current := map[ownerTopic]OwnerDecision{}
		for _, old := range history {
			current[old.key()] = old
		}
		for _, d := range changes {
			old := current[d.key()]
			if old.ID != "" {
				if old.At.After(d.At) || old.Correction != "" && old.At.Equal(d.At) || old.sameMeaning(d) && old.Kind == d.Kind {
					continue
				}
				if d.Kind != "" && d.ReplacesID != old.ID {
					continue
				}
				d.Replaces, d.ReplacesID = old.Quote, old.ID
				if old.Correction != "" {
					d.Replaces = old.Choice
				}
			} else if d.ReplacesID != "" {
				continue
			}
			d.ID = "od_" + randomHex(12)
			saved = append(saved, d)
			current[d.key()] = d
		}
		return saved, nil
	})
}

func ownerSendRecorded(history []OwnerDecision, d OwnerDecision) bool {
	for i := len(history) - 1; i >= 0; i-- {
		old := history[i]
		if d.MessageID != "" && old.CorrectionConversation == d.Conversation && old.CorrectionMessageID == d.MessageID {
			return true
		}
		if d.Conversation == old.Conversation && ((d.MessageID != "" && old.MessageID == d.MessageID) || (d.MessageID == "" && old.At.Equal(d.At) && old.Quote == d.Quote)) {
			return true
		}
	}
	return false
}

// A side question inherits its source's direction. Never infer ownership
// from a title, quoted text, a model-supplied project or another space.
func (s *Service) ownerDecisionScope(ctx context.Context, machine, session string) (string, bool) {
	parent, side, known := s.asideParent(ctx, machine, session)
	if !known {
		return "", false
	}
	if side {
		if parent == "" || !s.ownersPersonal(ctx, machine, parent) {
			return "", false
		}
		session = parent
	}
	if s.isMain(ctx, session) {
		return "", true
	}
	if s.isLeader(ctx, session) {
		d, ok, read := s.directionSnapshot(ctx, session)
		return d.Project, read && ok && d.EndedAt == nil
	}
	origin, known := s.managerOriginDecision(ctx, machine, session, "", false)
	if !known || origin != OriginUser {
		return "", false
	}
	track, suppress, known := s.contextSpace(ctx, ContextParams{MachineID: machine, SessionID: session}, false)
	return "", known && !suppress && track == ""
}
