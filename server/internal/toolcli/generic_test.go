package toolcli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nwverse/persona/server/internal/proto"
)

func TestCLICompleteOutputAndErrors(t *testing.T) {
	result := proto.ToolResult{Content: []proto.Content{
		{Type: "text", Text: "first"},
		{Type: "image", MimeType: "image/png", Data: base64.StdEncoding.EncodeToString([]byte("image bytes"))},
		{Type: "text", Text: "last"},
	}}
	fakeDial(t, func(context.Context) ([]byte, error) { return json.Marshal(result) })
	code, out, errOut := runMain("view_get", `{}`)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || errOut != "" || len(lines) != 3 || lines[0] != "first" || lines[2] != "last" {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
	t.Cleanup(func() { _ = os.RemoveAll(filepath.Dir(lines[1])) })
	if b, err := os.ReadFile(lines[1]); err != nil || string(b) != "image bytes" {
		t.Fatalf("image: %q %v", b, err)
	}
	code, out, errOut = runMain("view_get", `{}`, "--format", "json")
	var decoded proto.ToolResult
	if code != 0 || json.Unmarshal([]byte(out), &decoded) != nil || len(decoded.Content) != 3 || decoded.Content[1].Data != result.Content[1].Data {
		t.Fatalf("raw: %d %q %q", code, out, errOut)
	}
	code, out, errOut = runMain("todo_get", "bad json", "--format", "json")
	var envelope struct {
		OK    bool       `json:"ok"`
		Error cliProblem `json:"error"`
	}
	if code != exitUsage || out != "" || json.Unmarshal([]byte(errOut), &envelope) != nil || envelope.OK || envelope.Error.Code != "CLI_INPUT_ERROR" || envelope.Error.NextCommand != "personad tool todo_get --help" || envelope.Error.Details == nil {
		t.Fatalf("error: %d %q %q", code, out, errOut)
	}
	code, _, errOut = runMain("todo_get", "bad json")
	if code != exitUsage || !strings.HasPrefix(errOut, "CLI_INPUT_ERROR: ") || !strings.Contains(errOut, "\nHint: ") || !strings.Contains(errOut, "\nNext: personad tool todo_get --help\n") {
		t.Fatal(errOut)
	}
	result = proto.ErrorResult(proto.ToolErrorDeclined, "The user declined", 0)
	if code, _, text := runMain("todo_update", `{}`); code != exitDeclined || strings.Contains(text, "Next:") {
		t.Fatalf("empty next: %d %q", code, text)
	}
	code, out, errOut = runMain("todo_update", `{}`, "--format", "json")
	if code != exitDeclined || out != "" || json.Unmarshal([]byte(errOut), &envelope) != nil || envelope.Error.Code != "PERMISSION_DENIED" || envelope.Error.NextCommand != "" {
		t.Fatalf("declined: %d %q %q", code, out, errOut)
	}
}

func TestCLIDiscoveryAndTypo(t *testing.T) {
	oldDial := dial
	t.Cleanup(func() { dial = oldDial })
	tools := []proto.Tool{{Name: "todo_get", Description: "Read a to-do.\nFull detail.", InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"required":["id"]}`)}}
	dial = func(_ context.Context, request any) ([]byte, error) {
		if request.(map[string]any)["kind"] != "cli.tools" {
			t.Fatal(request)
		}
		return json.Marshal(map[string]any{"tools": tools})
	}
	if code, out, err := runMain("--list"); code != 0 || out != "todo_get\tRead a to-do.\n" || err != "" {
		t.Fatalf("list: %d %q %q", code, out, err)
	}
	if code, out, err := runMain("todo_get", "--help"); code != 0 || !strings.Contains(out, "Full detail.") || !strings.Contains(out, `"required": [`) || err != "" {
		t.Fatalf("help: %d %q %q", code, out, err)
	}
	if code, _, err := runMain("todo_ge", "--help", "--format", "json"); code != exitUnavailable || !strings.Contains(err, `"next_command":"personad tool todo_get --help"`) {
		t.Fatalf("typo: %d %q", code, err)
	}
}

func TestCLIQuestionWaitAndCancellation(t *testing.T) {
	for _, name := range []string{"ask_user", "ask_escalate"} {
		fakeDial(t, func(ctx context.Context) ([]byte, error) {
			if _, bounded := ctx.Deadline(); bounded {
				t.Fatal("question capped by CLI")
			}
			return json.Marshal(proto.TextResult("answered", false))
		})
		if code, _, err := runMain(name, `{}`); code != 0 {
			t.Fatalf("%d %s", code, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	fakeDial(t, func(ctx context.Context) ([]byte, error) { <-ctx.Done(); return nil, ctx.Err() })
	var out, errOut bytes.Buffer
	if code := Main(ctx, []string{"ask_user", `{}`}, strings.NewReader(""), &out, &errOut); code != exitInterrupted || !strings.Contains(errOut.String(), "INTERRUPTED:") {
		t.Fatalf("%d %s", code, errOut.String())
	}
}
