package assistantwire

import (
	"strings"

	"github.com/nwverse/persona/server/internal/proto"
)

const DefaultClaudeAdvisor = "claude-fable-5-2"

// A plain Claude ID selects the native advisor. Qualified IDs preserve the
// launcher's name and exact model ID, including any colons in a model tag.
func AdvisorRoute(value string) (launcher, model string, ok bool) {
	launcher, model, ok = strings.Cut(value, ":")
	if !ok && strings.HasPrefix(value, "gpt-") {
		return "codex", value, proto.ValidModelID(value) // saved before launcher selection
	}
	return launcher, model, ok && launcher != "" && proto.ValidModelID(model)
}

func RoutedAdvisor(value string) bool {
	_, _, ok := AdvisorRoute(value)
	return ok
}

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
