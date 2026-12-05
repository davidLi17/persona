package node

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestClaudePowerShellPreferencesPreserveUserPolicy(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows preferences")
	}
	for _, deny := range []string{`["WebFetch"]`, `["Bash","WebFetch"]`} {
		n := codexTestNode(t)
		n.dir = t.TempDir()
		file := filepath.Join(t.TempDir(), "settings.json")
		original := `{"env":{"KEEP":"yes","DISABLE_AUTOUPDATER":"1"},"permissions":{"allow":["Read"],"deny":` + deny + `},"hooks":{"Stop":[]}}`
		writeFile(t, file, original)
		path, err := n.claudePowerShellStartSettings(t.Context(), "claude", t.TempDir(), file)
		if err != nil {
			t.Fatal(err)
		}
		got := readSettings(t, path)
		var want map[string]any
		_ = json.Unmarshal([]byte(original), &want)
		if !reflect.DeepEqual(got["permissions"], want["permissions"]) || !reflect.DeepEqual(got["hooks"], want["hooks"]) {
			t.Fatal("user permissions/hooks changed")
		}
		if got["defaultShell"] != "powershell" || got["env"].(map[string]any)[claudePowerShellToolEnv] != "1" {
			t.Fatal(got)
		}
		raw, _ := os.ReadFile(file)
		if string(raw) != original {
			t.Fatal("user file modified")
		}
		if path, err := n.claudePowerShellStartSettings(t.Context(), "opaque-wrapper", t.TempDir(), file); err != nil || path != file {
			t.Fatal("opaque wrapper configuration replaced", err)
		}
	}
}
func TestClaudePowerShellGeneratedHooksHaveNoCommandReview(t *testing.T) {
	for _, assistant := range []bool{false, true} {
		s := hookSettingsForOS("windows", "personad.exe", t.TempDir(), assistant)
		hooks := s["hooks"].(map[string]any)
		for _, item := range hooks["PreToolUse"].([]any) {
			h := item.(map[string]any)
			if h["matcher"] != "AskUserQuestion" {
				t.Fatal("command review hook retained", h)
			}
		}
		if len(hooks["PostToolUse"].([]any)) != 1 {
			t.Fatal("question lifecycle removed")
		}
		if p, ok := s["permissions"].(map[string]any); ok && slices.Contains(p["deny"].([]any), any("Bash")) {
			t.Fatal("generated Bash deny")
		}
	}
	for _, tools := range []string{assistantBuiltinTools, assistantInboxBuiltinTools, assistantAsideBuiltinTools, roundBuiltinTools} {
		got := strings.Split(claudeShellBuiltins("windows", tools), ",")
		if !slices.Contains(got, "PowerShell") || !slices.Contains(got, "Bash") {
			t.Fatal(got)
		}
	}
}
func TestClaudePowerShellModelSettingsReuseOpenFile(t *testing.T) {
	dir := t.TempDir()
	payload := []byte(`{"env":{"FIXTURE":"one"}}`)
	path, err := writeModelSettings(dir, "policy", payload)
	if err != nil {
		t.Fatal(err)
	}
	held, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	before, err := held.Stat()
	if err != nil {
		t.Fatal(err)
	}
	again, err := writeModelSettings(dir, "policy", payload)
	if err != nil || again != path {
		t.Fatalf("same-byte open settings were replaced: %s %v", again, err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("identical settings changed the open file identity")
	}
	got, err := io.ReadAll(held)
	if err != nil || string(got) != string(payload) {
		t.Fatal("the existing reader lost its data")
	}
	if ok, err := reuseModelSettings(path, []byte(`{"env":{"FIXTURE":"two"}}`)); ok || err != nil {
		t.Fatal("different bytes were accepted as committed policy")
	}
	if ok, err := reuseModelSettings(filepath.Join(dir, "absent.json"), payload); ok || err != nil {
		t.Fatal("absent settings were accepted")
	}
	if runtime.GOOS != "windows" && after.Mode().Perm() != 0600 {
		t.Fatal("private file mode was lost")
	}
}
