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
	for _, deny := range []string{`[]`, `["WebFetch"]`, `["Bash","WebFetch"]`} {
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
		permissions := want["permissions"].(map[string]any)
		if rules := permissions["deny"].([]any); !slices.Contains(rules, any("Bash")) {
			permissions["deny"] = append(rules, "Bash")
		}
		if !reflect.DeepEqual(got["permissions"], want["permissions"]) || !reflect.DeepEqual(got["hooks"], want["hooks"]) {
			t.Fatal("user permissions/hooks changed")
		}
		if got["defaultShell"] != "powershell" || got["env"].(map[string]any)[claudePowerShellToolEnv] != "1" {
			t.Fatal(got)
		}
		for key, value := range want["env"].(map[string]any) {
			if got["env"].(map[string]any)[key] != value {
				t.Fatal("user environment changed", key)
			}
		}
		count := 0
		for _, rule := range got["permissions"].(map[string]any)["deny"].([]any) {
			if rule == "Bash" {
				count++
			}
		}
		if count != 1 {
			t.Fatal("Bash deny was duplicated", count)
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
func TestClaudePowerShellGeneratedHooksPreserveLegacyBash(t *testing.T) {
	for _, assistant := range []bool{false, true} {
		dir := t.TempDir()
		s := hookSettingsForOS("windows", "personad.exe", dir, assistant)
		hooks := s["hooks"].(map[string]any)
		pre := hooks["PreToolUse"].([]any)
		want := []string{"AskUserQuestion"}
		if assistant {
			want = append(want, "Bash") // The pre-existing assistant gate is unchanged.
		}
		if len(pre) != len(want) {
			t.Fatalf("assistant=%v: wrong PreToolUse lifecycle: %v", assistant, pre)
		}
		for i, item := range pre {
			h := item.(map[string]any)
			if h["matcher"] != want[i] {
				t.Fatal("PowerShell review added or legacy hook changed", h)
			}
			command := h["hooks"].([]any)[0].(map[string]any)
			if command["command"] != "personad.exe" || command["timeout"] != 86400 ||
				!reflect.DeepEqual(command["args"], []string{"hook", "--persona-home", dir}) || command["onFailure"] != nil {
				t.Fatal("legacy native hook invocation changed", command)
			}
		}
		post := hooks["PostToolUse"].([]any)
		if len(post) != 1 || post[0].(map[string]any)["matcher"] != "AskUserQuestion" {
			t.Fatal("question lifecycle removed")
		}
		if !reflect.DeepEqual(s["permissions"], map[string]any{"deny": []any{"Bash"}}) {
			t.Fatal("missing generated Bash deny")
		}
	}
	for _, tools := range []string{assistantBuiltinTools, assistantInboxBuiltinTools, assistantAsideBuiltinTools, roundBuiltinTools} {
		got := strings.Split(claudeShellBuiltins("windows", tools), ",")
		if !slices.Contains(got, "PowerShell") || !slices.Contains(got, "Bash") {
			t.Fatal(got)
		}
	}
}

func TestClaudePowerShellArgsMergeDenyBeforePrompt(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows settings overlay")
	}
	args := []string{"--resume", "fixture", "--settings", `{"env":{"KEEP":"yes"},"permissions":{"allow":["Read"],"deny":["WebFetch"]}}`, "--", "--settings=prompt"}
	got, err := claudePowerShellArgs(t.Context(), t.TempDir(), args)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 6 || !reflect.DeepEqual(got[:3], []string{"--resume", "fixture", "--settings"}) ||
		!reflect.DeepEqual(got[4:], []string{"--", "--settings=prompt"}) {
		t.Fatalf("settings duplicated or prompt changed: %v", got)
	}
	settings := readSettings(t, got[3])
	if !reflect.DeepEqual(settings["permissions"], map[string]any{"allow": []any{"Read"}, "deny": []any{"WebFetch", "Bash"}}) ||
		settings["env"].(map[string]any)["KEEP"] != "yes" {
		t.Fatal("session policy or user settings lost", settings)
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
