package prompts

import (
	"strings"
	"testing"
)

// Refusing a handoff limits delegation, while the current session keeps doing its authorized work.
func TestTaskHandoffRefusalKeepsAssignedWork(t *testing.T) {
	entries := []struct {
		name    string
		handoff TaskHandoff
	}{
		{"mcp", TaskHandoff{MCP: true}},
		{"terminal", TaskHandoff{Executable: `"/opt/tools/persona-node"`}},
		{"mcp-with-terminal", TaskHandoff{MCP: true, Executable: `"/opt/tools/persona-node"`}},
		{"unverified", TaskHandoff{}},
	}
	for _, entry := range entries {
		for _, language := range []string{"", "English", "日本語"} {
			t.Run(entry.name+"/"+language, func(t *testing.T) {
				handoff := entry.handoff
				handoff.Language = language
				got := RenderTaskHandoff(handoff)
				for _, want := range []string{
					"Use only a verified scoped handoff when assigning work to another supervised session.",
					"A refused handoff blocks only that assignment to another session.",
					"Continue your own source reading, investigation, and assigned work within your existing permissions; this does not require another approval.",
					"Never bypass the refusal with Codex create_thread or other standalone session or thread tools.",
					"Ask the supervisor about a missing or refused handoff only when another supervised session is truly necessary or your assigned work itself is blocked by permissions.",
				} {
					if !strings.Contains(got, want) {
						t.Errorf("handoff refusal guidance is missing %q", want)
					}
				}
				for _, obsolete := range []string{
					"Ask the supervisor about unrelated work or a refused handoff.",
					"Ask the supervisor only if a separate supervised session is necessary.",
				} {
					if strings.Contains(got, obsolete) {
						t.Errorf("handoff retains conflicting escalation guidance %q", obsolete)
					}
				}
			})
		}
	}
}
