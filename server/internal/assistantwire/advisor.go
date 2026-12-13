package assistantwire

import (
	"github.com/nwverse/persona/server/internal/proto"
	"strings"
)

const DefaultClaudeAdvisor = "claude-fable-5-2"

// Claude Code accepts advisors at or above the executor's rank.
// https://code.claude.com/docs/en/advisor#choose-an-advisor-model
var ClaudeAdvisorRanks = map[string]int{
	"claude-haiku-4-5": 1, "claude-sonnet-4-6": 2, "claude-opus-4-6": 3,
	"claude-sonnet-5": 4, "claude-haiku-5-5": 4,
	"claude-opus-4-7": 5, "claude-opus-4-8": 5,
	"claude-sonnet-5-5": 6, "claude-opus-5": 7, "claude-opus-5-5": 7,
	"claude-fable-5": 8, "claude-fable-5-1": 9, DefaultClaudeAdvisor: 10,
}

func ClaudeAdvisorFor(model, advisor string) string {
	model = strings.ToLower(proto.TrimModelWindow(model))
	rank := ClaudeAdvisorRanks[model]
	if rank > 0 && ClaudeAdvisorRanks[advisor] >= max(2, rank) {
		return advisor
	}
	return ""
}
