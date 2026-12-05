package nodeclient

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestCachedPowerShellHookContinuesWithoutNode(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	input := json.RawMessage(`{"hook_event_name":"PreToolUse","tool_name":"PowerShell","tool_input":{"command":"Invoke-Expression 'bash --version'"}}`)
	got := Hook(ctx, input, "")
	var value map[string]any
	if json.Unmarshal(got, &value) != nil || value["continue"] != true || len(value) != 1 {
		t.Fatalf("cached command hook reviewed or changed permissions: %s", got)
	}
}
