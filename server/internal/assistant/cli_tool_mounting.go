package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/nwverse/persona/server/internal/i18n"
	"github.com/nwverse/persona/server/internal/proto"
)

var cliResidentTools = []string{
	consultAdvisor,
	"ask_user", "ask_user_withdraw", "task_plan", "task_review", "agents_list",
	"agent_read", "agent_send", "todo_get", "todo_update", "view_show", "supervision_finish",
}

// Mounting is presentation only. Keep it outside sessionMCPToolsChecked and the
// call path so CLI discovery and authorization do not depend on MCP payload size.
func (s *Service) withCLIToolMounting(ctx context.Context, machine, session string, tools []proto.Tool, assistant bool) []proto.Tool {
	if !assistant || toolSetOf(ctx) != "" || s.agentCallerSpace(ctx, machine, session) != "" {
		return tools
	}
	on := s.settings(ctx).cliToolsOn()
	out := slices.Clone(tools)
	if on {
		out = slices.DeleteFunc(out, func(tool proto.Tool) bool { return !slices.Contains(cliResidentTools, tool.Name) })
	}
	for i := range out {
		out[i].WorkGuideTool, out[i].DeferLoading = false, false
	}
	return out
}

func (s *Service) setCLITools(ctx context.Context, value json.RawMessage) (*ownChange, error) {
	change, err := s.setBoolSetting(ctx, value, func(ctx context.Context) bool { return s.settings(ctx).cliToolsOn() },
		"assistant.cli_tools is unchanged", func(_ i18n.Lang, before, after string) string {
			return fmt.Sprintf("assistant.cli_tools: %s → %s", before, after)
		}, func(v *Settings) **bool { return &v.CLITools }, "assistant.cli_tools is %v; MCP tools refresh now; CLI keeps the complete authorized catalog.")
	if err != nil || change.apply == nil {
		return change, err
	}
	apply := change.apply
	change.apply = func(ctx context.Context) (string, error) {
		out, err := apply(ctx)
		if err == nil {
			s.mcpChanges.Notify()
			s.refreshInstructions(ctx)
		}
		return out, err
	}
	return change, nil
}
