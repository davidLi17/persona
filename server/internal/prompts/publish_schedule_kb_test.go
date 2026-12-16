package prompts

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestScheduleCatchUpLegacyBytes(t *testing.T) {
	const path = "testdata/mcp_legacy.json"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var expected map[string]string
	if err := json.Unmarshal(raw, &expected); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"schedule_routine", "schedule_followup"} {
		tool := Tool(name)
		digest := sha256.Sum256([]byte(tool.Description + "\x00" + string(tool.InputSchema)))
		got := hex.EncodeToString(digest[:])
		if os.Getenv("UPDATE_GOLDEN") == "1" {
			raw = []byte(strings.Replace(string(raw), expected[name], got, 1))
		} else if got != expected[name] {
			t.Errorf("%s: got %s, want %s", name, got, expected[name])
		}
	}
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile(path, raw, 0644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCatchUpToolSchema(t *testing.T) {
	for _, name := range []string{"schedule_routine", "schedule_followup"} {
		tool := Tool(name, "zh-Hans")
		var schema struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(schema.Properties["catch_up_window_minutes"]), "1440") || !strings.Contains(tool.Description, "720") {
			t.Fatalf("%s does not explain catch-up: %+v", name, tool)
		}
	}
}

// #32849's two reported defects are already corrected in this self-deploy branch.
func TestLocalMailRefsAndChineseCompactPreserved(t *testing.T) {
	tool := Tool("mail_send")
	var schema map[string]any
	if err := json.Unmarshal(tool.InputSchema, &schema); err != nil {
		t.Fatal(err)
	}
	defs := schema["$defs"].(map[string]any)
	props := schema["properties"].(map[string]any)
	if defs["address"] == nil {
		t.Fatal("missing address definition")
	}
	for _, name := range []string{"to", "cc", "bcc"} {
		items := props[name].(map[string]any)["items"].(map[string]any)
		if items["$ref"] != "#/$defs/address" {
			t.Fatalf("%s: %v", name, items)
		}
	}
	for _, lang := range []string{"", "zh-Hans"} {
		s := RenderCompactInstructions(lang)
		for _, want := range []string{"必须使用简体中文", "用户原话决定", "在跑任务和会话 id", "红线", "等用户", "不翻译、不改写原话"} {
			if !strings.Contains(s, want) {
				t.Fatalf("%s: missing %s", lang, want)
			}
		}
	}
}
