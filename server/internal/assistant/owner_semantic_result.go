package assistant

import (
	"strings"
	"unicode"
)

// The model cannot supply source ids, project, timestamps or permission
// changes. Its replacement reference is checked against exactly what it saw.
type ownerChange struct {
	Source       string `json:"source"`
	Durable      bool   `json:"durable"`
	Safe         bool   `json:"safe"`
	Evidence     string `json:"evidence"`
	Kind         string `json:"kind"`
	Scope        string `json:"scope"`
	Topic        string `json:"topic"`
	Relation     string `json:"relation"`
	ReplacesID   string `json:"replaces_id"`
	Choice       string `json:"choice"`
	Condition    string `json:"condition"`
	Alternative  string `json:"alternative"`
	Reason       string `json:"reason"`
	ReviewWhen   string `json:"review_when"`
	Score        *int   `json:"score"`
	ScoreReason  string `json:"score_reason"`
	WikiEligible bool   `json:"wiki_eligible"`
	WikiReason   string `json:"wiki_reason"`
	WikiAnchor   string `json:"wiki_anchor"`
	WikiRevision string `json:"wiki_revision"`
	WikiTitle    string `json:"wiki_title"`
}

func validOwnerTopic(topic string) bool {
	if len(topic) == 0 || len(topic) > 80 || topic[0] < 'a' || topic[0] > 'z' {
		return false
	}
	for _, r := range topic {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return false
		}
	}
	return true
}

func (c ownerChange) validText() bool {
	if strings.TrimSpace(c.Choice) == "" || strings.TrimSpace(c.ScoreReason) == "" || c.Score == nil || *c.Score < 0 || *c.Score > 100 {
		return false
	}
	fields := []string{c.Choice, c.Condition, c.Alternative, c.Reason, c.ReviewWhen, c.ScoreReason, c.WikiTitle, c.WikiReason, c.WikiAnchor, c.WikiRevision}
	for _, v := range fields {
		if len(v) > 768 || strings.ContainsAny(v, "<>") || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			return false
		}
	}
	text := strings.Join(fields, "\n")
	return !lessonHasSecret(text) && !hasOutboundPrivacySignal(text)
}

func (in ownerSemanticInput) validate(d OwnerDecision, changes []ownerChange) []OwnerDecision {
	if len(changes) > 6 {
		return nil
	}
	var out []OwnerDecision
	used := map[ownerTopic]bool{}
	for _, c := range changes {
		if !c.Safe || !c.Durable || c.Source != "owner" || strings.TrimSpace(c.Evidence) == "" || !strings.Contains(in.Utterance, c.Evidence) ||
			(c.Kind != "decision" && c.Kind != "knowledge") || !validOwnerTopic(c.Topic) || !c.validText() {
			continue
		}
		if in.Project != "" && c.Scope != "project" || in.Project == "" && c.Scope != "personal" && c.Scope != "unassigned" {
			continue
		}
		if c.Topic == verificationTopic && (c.Kind != "decision" || c.Scope == "personal" || c.Choice != selfTestChoice && c.Choice != independentChoice) {
			continue
		}
		var prev ownerPrior
		for _, prior := range in.Current {
			if prior.Scope == c.Scope && (prior.ID == c.ReplacesID || prior.Topic == c.Topic) {
				prev = prior
				break
			}
		}
		switch c.Relation {
		case "new":
			if prev.ID != "" || c.ReplacesID != "" {
				continue
			}
		case "replace":
			if prev.ID == "" || prev.ID != c.ReplacesID || prev.Kind != "" && prev.Kind != c.Kind {
				continue
			}
			c.Topic = prev.Topic
		default:
			continue
		}
		if c.Alternative != "" && !strings.Contains(d.Quote, c.Alternative) && c.Alternative != prev.Alternative {
			continue
		}
		next := d
		next.Kind, next.Scope, next.Topic, next.Choice, next.ReplacesID = c.Kind, c.Scope, c.Topic, c.Choice, c.ReplacesID
		next.Condition, next.Alternative, next.Reason, next.ReviewWhen = c.Condition, c.Alternative, c.Reason, c.ReviewWhen
		next.Reason = strings.TrimSpace(strings.TrimSuffix(next.Reason, "（来自 Persona 本人确认记录）"))
		next.Score, next.ScoreReason = *c.Score, c.ScoreReason
		next.WikiEligible, next.WikiReason = c.WikiEligible, c.WikiReason
		next.WikiTitle = c.WikiTitle
		if len(in.Catalog) > 0 {
			next.WikiAnchor, next.WikiRevision = c.WikiAnchor, c.WikiRevision
		}
		if used[next.key()] {
			return nil
		}
		used[next.key()] = true
		out = append(out, next)
	}
	return out
}
