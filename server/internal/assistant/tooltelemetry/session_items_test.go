package tooltelemetry

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/proto"
)

func TestPassiveSessionTools(t *testing.T) {
	store := testDatabase(t)
	c := New("owner", func() Database { return store }, t.Errorf)
	stop := c.Start()
	now := time.Now()
	use := func(id, name, input string) proto.Item {
		return proto.Item{Role: "assistant", Kind: proto.KindToolUse, ToolName: name, ToolUseID: id, TS: now, ToolInput: json.RawMessage(input)}
	}
	page := assistantwire.SessionItems{SessionID: "chat", Items: []proto.Item{
		use("1", "mcp__example__lookup", "{}"),
		use("2", "mcp__persona__ask_user", "{}"),
		use("3", "Skill", `{"skill":"review"}`),
		use("4", "Read", `{"file_path":"C:\\project\\skills\\review\\SKILL.md"}`),
		use("5", "Bash", `{"command":"Get-Content C:\\project\\skills\\review\\SKILL.md"}`),
	}}
	data, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	c.ObserveSessionItems("machine", data, assistantwire.SessionItems{})
	for _, item := range page.Items {
		page.Items = append(page.Items, proto.Item{Kind: proto.KindToolResult, ToolUseID: item.ToolUseID, TS: now.Add(40 * time.Millisecond), IsError: item.ToolUseID == "1"})
	}
	c.ObserveSessionItems("machine", nil, page)
	c.ObserveSessionItems("machine", nil, page)
	stop()
	report, err := c.WeeklyUsage(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Items) != 2 {
		t.Fatalf("items: %+v", report.Items)
	}
	mcp, skill := report.Items[0], report.Items[1]
	if mcp.Name != "example__lookup" || mcp.CallsTotal != 1 || mcp.CallsError != 1 || mcp.AvgDurationMS != 40 || mcp.LastUsedAt.IsZero() || skill.Name != "review" || skill.CallsTotal != 3 || skill.CallsError != 0 || skill.AvgDurationMS != 40 {
		t.Fatalf("items: %+v", report.Items)
	}
}
