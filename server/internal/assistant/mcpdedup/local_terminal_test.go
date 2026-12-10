package mcpdedup

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCallerIdentityChangesRequestDigest(t *testing.T) {
	raw := func(instance string) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"session_id": "one", "op_id": "same-operation", "name": "todo_create", "args": map[string]any{"title": "Example"}, "local_terminal": instance})
		return b
	}
	ordinary, err := DecodeRequest(raw(""))
	if err != nil {
		t.Fatal(err)
	}
	first, err := DecodeRequest(raw(strings.Repeat("a", 64)))
	if err != nil {
		t.Fatal(err)
	}
	second, err := DecodeRequest(raw(strings.Repeat("b", 64)))
	if err != nil {
		t.Fatal(err)
	}
	if first.LocalTerminal() == "" || Digest("machine", ordinary) == Digest("machine", first) || Digest("machine", first) == Digest("machine", second) || Digest("other", first) == Digest("machine", first) {
		t.Fatal("permission instance or machine reused a request digest")
	}
}
