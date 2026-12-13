package assistant

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/prompts"
	"github.com/nwverse/persona/server/internal/proto"
)

func TestSideChatsListAndRead(t *testing.T) {
	s, f := asideService(t)
	ctx := t.Context()
	s.originSet(ctx, "server", "side2", OriginAside, "main1", "")
	s.originSet(ctx, "server", "other", OriginAside, "ord1", "")
	s.originSet(ctx, "server", "private", OriginAside, "main1", "")
	now := time.Now().UTC().Add(time.Second)
	child := proto.Session{SessionID: "ordinary", Assistant: true}
	child.SetParentAgentID("main1")
	f.setSessions("server",
		proto.Session{SessionID: "main1", Assistant: true},
		proto.Session{SessionID: "ord1", Assistant: true},
		proto.Session{SessionID: "side2", Assistant: true, Status: proto.StatusWorking, UpdatedAt: now.Add(-time.Second), LastText: "Copied answer"},
		proto.Session{SessionID: "side1", Assistant: true, Title: "Trip", Status: proto.StatusIdle, UpdatedAt: now, Archived: true},
		proto.Session{SessionID: "other", Assistant: true},
		proto.Session{SessionID: "private", Assistant: true, Space: SpaceHealth}, child)
	f.sentItems = map[string][]proto.Item{
		"side1": {
			{Role: "user", Kind: proto.KindText, Text: "Where should I go?", TS: now},
			{Role: "assistant", Kind: proto.KindText, Text: "Try Kyoto. Visit in spring. Plan ahead.", TS: now},
			{Role: "user", Kind: proto.KindText, Text: "How long?", TS: now},
		},
		"side2": {
			{Role: "assistant", Kind: proto.KindText, Text: "Copied answer", TS: now.Add(-time.Hour)},
			{Role: "user", Kind: proto.KindText, Text: "Still waiting", TS: now},
		},
	}
	call := func(self, name, args string) string {
		t.Helper()
		res := s.mcpCall(ctx, "server", self, name, json.RawMessage(args), true)
		if res.IsError || len(res.Content) == 0 {
			t.Fatalf("%s: %+v", name, res)
		}
		return res.Content[0].Text
	}
	raw := call("main1", "side_chats_list", "{}")
	if explicit := call("ord1", "side_chats_list", `{"id":"main1"}`); explicit != raw {
		t.Fatalf("explicit=%s current=%s", explicit, raw)
	}
	var list []sideChatSummary
	if err := json.Unmarshal([]byte(raw), &list); err != nil || len(list) != 2 {
		t.Fatalf("list=%s err=%v", raw, err)
	}
	a, b := list[0], list[1]
	if a.SessionID != "side1" || a.Machine != "server" || a.Title != "Trip" || a.OpenedAt.IsZero() || !a.UpdatedAt.Equal(now) ||
		a.Status != "idle" || !a.Archived || a.LastReply != "Try Kyoto. Visit in spring." || b.SessionID != "side2" || b.LastReply != "" || b.Status != "working" {
		t.Fatal(raw)
	}
	args, _ := json.Marshal(map[string]string{"id": a.SessionID})
	read := call("main1", "conversation_read", string(args))
	if !strings.Contains(read, "User: Where should I go?") || !strings.Contains(read, "Agent: Try Kyoto. Visit in spring. Plan ahead.") {
		t.Fatal(read)
	}
	if got := call("main1", "side_chats_list", `{"id":"side1"}`); got != "[]" {
		t.Fatal(got)
	}
}

func TestSideChatsListCatalog(t *testing.T) {
	ft := newFleetTest(t)
	ft.f.hello.Assistant.MachineID = "mac"
	s := ft.s
	const name = "side_chats_list"
	for _, assistant := range []bool{true, false} {
		out := privacyRequest(t, s, "mac", "cli.tools", map[string]any{"session_id": "o1", "assistant": assistant})
		tools := out.(map[string]any)["tools"].([]proto.Tool)
		if slices.ContainsFunc(tools, func(tool proto.Tool) bool { return tool.Name == name }) != assistant {
			t.Fatalf("CLI visibility for assistant=%v", assistant)
		}
	}
	if slices.Contains(privacyTools(t, s, "mac", "o1", true), name) {
		t.Fatal("unexpected resident tool")
	}
	if res := s.mcpCall(t.Context(), "mac", "worker", name, json.RawMessage("{}"), false); !res.IsError {
		t.Fatal("worker could call side_chats_list")
	}
	if md := prompts.RenderAssistantClaudeMD(prompts.AssistantClaudeMD{CLITools: true}); !strings.Contains(md, "personad tool side_chats_list '{}'") {
		t.Fatal("missing side chat instructions")
	}
}
