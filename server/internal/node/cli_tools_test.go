package node

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/nwverse/persona/server/internal/proto"
)

func TestCLIAssistantGeneralToolsRoute(t *testing.T) {
	n, hub := runtimeNode(t)
	calls := assistantHub(hub)
	for _, name := range []string{"todo_get", "task_plan", "agent_send", "ask_user", "view_show", "kb_search", "schedule_followup"} {
		res := n.cliAssistantCall(t.Context(), nil, sockRequest{Name: name, SessionID: "forged", Pane: "forged", Args: json.RawMessage(`{"id":"x"}`)}, "assistant-session")
		if res.IsError {
			t.Fatal(res)
		}
	}
	calls.mu.Lock()
	defer calls.mu.Unlock()
	if len(calls.calls) != 7 {
		t.Fatal(calls.calls)
	}
	for _, raw := range calls.calls {
		var call map[string]any
		_ = json.Unmarshal(raw, &call)
		if call["session_id"] != "assistant-session" || call["assistant"] != true || call["via_cli"] != true {
			t.Fatal(string(raw))
		}
	}
	if res := n.cliCall(context.Background(), nil, sockRequest{Name: "todo_get", SessionID: "assistant-session", Assistant: true}); !res.IsError {
		t.Fatal("Agent impersonated assistant")
	}
}

func TestCLIToolsAgentDiscoveryStaysScoped(t *testing.T) {
	n, hub := runtimeNode(t)
	n.panes = map[string]string{"p": "agent-session"}
	hub.mu.Lock()
	hub.answer = func(method string, raw json.RawMessage) (any, error, bool) {
		if method != "cli.tools" {
			return nil, nil, false
		}
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		if p["assistant"] != false || p["session_id"] != "agent-session" {
			t.Error(string(raw))
		}
		return map[string]any{"tools": []proto.Tool{{Name: "todo_decisions"}, {Name: "todo_get"}, {Name: "agent_send"}}}, nil, true
	}
	hub.mu.Unlock()
	result := n.cliTools(t.Context(), nil, sockRequest{Pane: "p", Assistant: true, SessionID: "forged"})
	raw, _ := json.Marshal(result)
	var reply struct {
		Tools []proto.Tool `json:"tools"`
	}
	if json.Unmarshal(raw, &reply) != nil || len(reply.Tools) != 1 || reply.Tools[0].Name != "todo_decisions" {
		t.Fatal(string(raw))
	}
}
