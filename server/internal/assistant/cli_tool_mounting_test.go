package assistant

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nwverse/persona/server/internal/devices"
	"github.com/nwverse/persona/server/internal/devicewire"
	"github.com/nwverse/persona/server/internal/prompts"
	"github.com/nwverse/persona/server/internal/proto"
)

type cliSearchFixture struct{}

func (cliSearchFixture) SearchSessionContent(_ context.Context, p devicewire.SessionsSearchParams) devices.ContentSearchReply {
	var reply devices.ContentSearchReply
	if p.Query == "timeout" {
		_ = json.Unmarshal([]byte(`{"results":[{"machine_id":"mac","session_id":"thread-01","hits":[{"item_id":"message-01","snippet":"timeout"}]}]}`), &reply)
	}
	return reply
}

func TestCLIMountingSettingAndFullCatalog(t *testing.T) {
	ft := newFleetTest(t)
	ft.f.hello.Assistant.MachineID = "mac"
	s := ft.s
	list := func(method string, assistant bool) []proto.Tool {
		out := privacyRequest(t, s, "mac", method, map[string]any{"session_id": "o1", "assistant": assistant})
		raw, _ := json.Marshal(out)
		var reply struct {
			Tools []proto.Tool `json:"tools"`
		}
		if err := json.Unmarshal(raw, &reply); err != nil {
			t.Fatal(err)
		}
		return reply.Tools
	}
	full := list("cli.tools", true)
	resident := list("mcp.tools", true)
	if !slices.ContainsFunc(full, func(tool proto.Tool) bool { return tool.Name == "agent_search" }) {
		t.Fatal("agent_search missing from CLI catalog")
	}
	s.contentSearch = cliSearchFixture{}
	found := privacyRequest(t, s, "mac", "mcp.call", map[string]any{
		"session_id": "o1", "assistant": true, "name": "agent_search", "args": map[string]any{"query": "timeout"},
	}).(proto.ToolResult)
	if found.IsError || len(found.Content) == 0 || !strings.Contains(found.Content[0].Text, "/s/mac/thread-01?at=message-01") {
		t.Fatalf("agent_search did not return a message link: %+v", found)
	}
	if len(resident) != 11 || len(resident) != len(cliResidentTools) || len(full) <= len(resident) {
		t.Fatalf("MCP=%d CLI=%d", len(resident), len(full))
	}
	for _, tool := range resident {
		if !slices.Contains(cliResidentTools, tool.Name) || tool.DeferLoading || tool.WorkGuideTool {
			t.Fatal(tool)
		}
	}
	d := s.assistantPrompt(t.Context(), "mac", false, s.settings(t.Context()))
	d.CLITools, d.FullViewGuide = false, true
	beforeMD := prompts.RenderAssistantClaudeMD(d)
	d.CLITools, d.WorkGuide, d.FullViewGuide = true, true, false
	afterMD := prompts.RenderAssistantClaudeMD(d)
	if !strings.Contains(afterMD, "persona-cli") || strings.Contains(afterMD, `"title":"选择方案"`) || len(afterMD) >= len(beforeMD) {
		t.Fatal("compact instructions lost CLI routing or kept the full view procedure")
	}
	if dir := os.Getenv("PERSONA_CLI_METRICS_DIR"); dir != "" {
		for name, text := range map[string]string{"fixture-before-CLAUDE.md": beforeMD, "fixture-after-CLAUDE.md": afterMD} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	agentBefore, _ := json.Marshal(list("mcp.tools", false))
	change, err := s.setCLITools(t.Context(), json.RawMessage(`false`))
	if err != nil || change.apply == nil {
		t.Fatal(err)
	}
	if _, err = change.apply(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s.settings(t.Context()).cliToolsOn() || len(list("mcp.tools", true)) != len(full) {
		t.Fatal("off did not restore full MCP catalog")
	}
	agentAfter, _ := json.Marshal(list("mcp.tools", false))
	if string(agentBefore) != string(agentAfter) {
		t.Fatal("Agent tools changed")
	}
	cliAfter, _ := json.Marshal(list("cli.tools", true))
	cliBefore, _ := json.Marshal(full)
	if string(cliBefore) != string(cliAfter) {
		t.Fatal("CLI catalog changed with MCP switch")
	}
}
