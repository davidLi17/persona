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
// The empty project is a scope in its own right, not a wildcard.
type OwnerDecision struct {
	ID, Topic, Project, Choice  string
	Quote, Replaces, ReplacesID string
	Conversation, MessageID     string
	At                          time.Time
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

// CurrentOwnerDecisions reads the same committed revisions for the turn,
// the final dispatch and the owner's review. Newest first within the manager.
func (s *Service) CurrentOwnerDecisions(ctx context.Context) ([]OwnerDecision, error) {
	st := s.store()
	if st == nil {
		return nil, nil
	}
	var history []OwnerDecision
	if _, err := st.Setting(ctx, ownerDecisionsKey, &history); err != nil {
		return nil, err
	}
	seen := make(map[[2]string]bool)
	var current []OwnerDecision
	for i := len(history) - 1; i >= 0; i-- {
		d := history[i]
		key := [2]string{d.Topic, d.Project}
		if !seen[key] {
			current = append(current, d)
			seen[key] = true
		}
	}
	return current, nil
}

// recordOwnerDecision receives only authenticated, unwrapped app input. Keep
// the original and the replaced wording together under the settings row lock.
// A retried send must not reinstate a revision superseded in another chat.
func (s *Service) recordOwnerDecision(ctx context.Context, machine, session, message, raw string, at time.Time) error {
	text := strings.TrimSpace(raw)
	choice := verificationChoice(text)
	if choice == "" || session == "" || !s.ownersPersonal(ctx, machine, session) {
		return nil
	}
	project, ok := s.ownerDecisionScope(ctx, machine, session)
	if !ok {
		return nil
	}
	st, ok := s.store().(interface {
		UpdateSetting(context.Context, string, func(json.RawMessage) (json.RawMessage, error)) (json.RawMessage, error)
	})
	if !ok {
		return errors.New("owner decision storage unavailable")
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	d := OwnerDecision{ID: "od_" + randomHex(12), Topic: verificationTopic, Project: project, Choice: choice,
		Conversation: session, MessageID: message, Quote: text, At: at.UTC(), Replaces: "合并后另派验收"}
	if choice == independentChoice {
		d.Replaces = "合并后仅由开发者自测"
	}
	_, err := st.UpdateSetting(ctx, ownerDecisionsKey, func(raw json.RawMessage) (json.RawMessage, error) {
		var history []OwnerDecision
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &history); err != nil {
				return nil, err
			}
		}
		for i := len(history) - 1; i >= 0; i-- {
			old := history[i]
			if message != "" && old.Conversation == session && old.MessageID == message {
				return nil, nil
			}
			if old.Project == project && old.Topic == d.Topic && d.ReplacesID == "" {
				if old.At.After(d.At) || old.Choice == choice {
					return nil, nil
				}
				d.ReplacesID, d.Replaces = old.ID, old.Quote
			}
		}
		return json.Marshal(append(history, d))
	})
	return err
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
