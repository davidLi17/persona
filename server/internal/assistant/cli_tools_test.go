package assistant

import (
	"encoding/json"
	"testing"

	"github.com/nwverse/persona/server/internal/proto"
)

func TestCLIToolsCompleteCatalog(t *testing.T) {
	ft := newFleetTest(t)
	ft.f.hello.Assistant.MachineID = "mac"
	s := ft.s
	for _, assistant := range []bool{true, false} {
		out := privacyRequest(t, s, "mac", "cli.tools", map[string]any{"session_id": "o1", "assistant": assistant})
		raw, _ := json.Marshal(out)
		var reply struct {
			Tools []proto.Tool `json:"tools"`
		}
		if err := json.Unmarshal(raw, &reply); err != nil {
			t.Fatal(err)
		}
		found := map[string]bool{}
		for _, tool := range reply.Tools {
			found[tool.Name] = true
			if tool.DeferLoading || tool.WorkGuideTool {
				t.Fatalf("MCP loading leaked into CLI: %s", tool.Name)
			}
		}
		for _, name := range []string{"todo_get", "todo_list", "ask_user", "view_show", "kb_search", "schedule_followup"} {
			if found[name] != assistant {
				t.Errorf("%s assistant=%v listed=%v", name, assistant, found[name])
			}
		}
	}
}
