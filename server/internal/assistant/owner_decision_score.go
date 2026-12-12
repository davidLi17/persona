package assistant

import (
	"cmp"
	"slices"
)

func init() { selectOwnerMemories = rankedOwnerMemories }

// The caller resolves scope and superseded revisions first. An optional
// reference can never spend the space of a decision, even a zero-score one.
// Ties keep the original newest-first order. Never edit the stored slice.
func rankedOwnerMemories(current []OwnerDecision) []OwnerDecision {
	const referenceLimit = 3
	decisions := make([]OwnerDecision, 0, len(current))
	var references []OwnerDecision
	for _, d := range current {
		switch d.Kind {
		case "", "decision":
			decisions = append(decisions, d)
		case "knowledge":
			if d.Score > 0 && d.Score <= 100 {
				references = append(references, d)
			}
		}
	}
	byValue := func(a, b OwnerDecision) int { return cmp.Compare(b.Score, a.Score) }
	slices.SortStableFunc(decisions, byValue)
	slices.SortStableFunc(references, byValue)
	return append(decisions, references[:min(len(references), referenceLimit)]...)
}
