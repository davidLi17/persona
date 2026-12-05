package node

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/modelhttp"
	"github.com/nwverse/persona/server/internal/proto"
)

func TestClaudePowerShellSessionPolicyPreservesSettings(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows session policy")
	}
	n := codexTestNode(t)
	n.dir = t.TempDir()
	t.Setenv(modelhttp.SourceHostsEnv, "")
	for _, launcher := range []string{"claude", "custom-gateway"} {
		n.setManaged([]proto.ManagedLauncher{{Name: "custom-gateway", Agent: "claude", BaseURL: "https://gateway.example.com"}})
		file := filepath.Join(t.TempDir(), "profile.json")
		original := `{"env":{"KEEP":"value","DISABLE_AUTOUPDATER":"1","CLAUDE_CODE_USE_POWERSHELL_TOOL":"0"},"permissions":{"allow":["Read"],"ask":["Write"],"deny":["WebFetch"]},"hooks":{"Stop":[{"hooks":[{"type":"command","command":"existing-hook"}]}]},"model":"model-example"}`
		writeFile(t, file, original)
		path, err := n.sourceClaudeSettings(context.Background(), launcher, t.TempDir(), file, "", modelhttp.Source{})
		if err != nil {
			t.Fatal(err)
		}
		settings := readSettings(t, path)
		env := settings["env"].(map[string]any)
		permissions := settings["permissions"].(map[string]any)
		if env["KEEP"] != "value" || env["DISABLE_AUTOUPDATER"] != "1" || env[claudePowerShellToolEnv] != "1" || settings["defaultShell"] != "powershell" || settings["model"] != "model-example" {
			t.Fatalf("lost session settings: %#v", settings)
		}
		if !reflect.DeepEqual(permissions["allow"], []any{"Read"}) || !reflect.DeepEqual(permissions["ask"], []any{"Write"}) || !reflect.DeepEqual(permissions["deny"], []any{"WebFetch", "Bash"}) {
			t.Fatalf("lost permissions: %#v", permissions)
		}
		if settings["hooks"] == nil {
			t.Fatal("lost existing hook")
		}
		pwsh, err := windowsLoginShell()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.EqualFold(strings.Split(env["PATH"].(string), ";")[0], filepath.Dir(pwsh)) {
			t.Fatal("Claude tool cannot discover the selected PowerShell first")
		}
		again, err := claudePowerShellSettings(context.Background(), n.dir, path, "", n.home)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(readSettings(t, again)["permissions"], permissions) {
			t.Fatal("reapplying the policy duplicated deny rules")
		}
		if raw, _ := os.ReadFile(file); string(raw) != original {
			t.Fatal("profile file changed")
		}
	}
}

func TestClaudePowerShellPolicyFailureStopsLaunch(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows session policy")
	}
	n := codexTestNode(t)
	n.dir = t.TempDir()
	for _, version := range []string{"", "2.1.294"} {
		n.claudeNativeV.set(version)
		if _, err := n.claudePowerShellStartSettings(context.Background(), "claude", t.TempDir(), ""); err == nil {
			t.Fatalf("unsupported hook capability accepted: %q", version)
		}
	}
	n.claudeNativeV.set("2.1.337")
	if _, err := n.claudePowerShellStartSettings(context.Background(), "opaque-wrapper", t.TempDir(), ""); err == nil {
		t.Fatal("opaque wrapper accepted without verified settings")
	}
	withLauncherSettings(t, map[string]string{"known-wrapper": filepath.Join(t.TempDir(), "missing.json")})
	ours := filepath.Join(t.TempDir(), "ours.json")
	writeFile(t, ours, `{"hooks":{}}`)
	if _, err := n.claudePowerShellStartSettings(context.Background(), "known-wrapper", t.TempDir(), ours); err == nil {
		t.Fatal("unreadable wrapper settings silently replaced by Persona's overlay")
	}
	for _, raw := range []string{`{"env":true}`, `{"permissions":true}`, `{"permissions":{"deny":"Bash"}}`, `{"permissions":{"deny":[true]}}`} {
		settings := map[string]any{}
		_ = json.Unmarshal([]byte(raw), &settings)
		if err := claudePowerShellPolicy(settings, filepath.Join(t.TempDir(), "pwsh.exe")); err == nil {
			t.Fatalf("invalid schema accepted: %s", raw)
		}
	}
	blocked := filepath.Join(t.TempDir(), "file")
	writeFile(t, blocked, "x")
	if _, err := claudePowerShellSettings(context.Background(), blocked, "", t.TempDir(), n.home); err == nil {
		t.Fatal("policy write failure continued without settings")
	}
}

func TestClaudePowerShellManagedArgsUseOneSettings(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows session policy")
	}
	dir := t.TempDir()
	own := filepath.Join(dir, "profile.json")
	writeFile(t, own, `{"env":{"KEEP":"yes"},"permissions":{"deny":["WebFetch"]}}`)
	argv, err := claudePowerShellArgs(context.Background(), dir, []string{"claude", "--settings", own, "--settings=" + own, "--setting-sources", "", "--dangerously-skip-permissions", "-p"})
	if err != nil {
		t.Fatal(err)
	}
	if len(settingsArgs(argv)) != 1 || !strings.Contains(strings.Join(argv, "|"), "--setting-sources||--dangerously-skip-permissions|-p") {
		t.Fatalf("changed arguments: %q", argv)
	}
	s := readSettings(t, settingsArg(argv))
	if s["env"].(map[string]any)["KEEP"] != "yes" || !reflect.DeepEqual(s["permissions"].(map[string]any)["deny"], []any{"WebFetch", "Bash"}) {
		t.Fatalf("dropped managed settings: %v", s)
	}
	suffix := []string{"--", "prompt with spaces", "--settings", "literal prompt settings", "--settings=literal"}
	withPrompt, err := claudePowerShellArgs(context.Background(), dir, append([]string{"claude", "--settings", own}, suffix...))
	if err != nil {
		t.Fatal(err)
	}
	prefixCount := 0
	for _, arg := range withPrompt[:len(withPrompt)-len(suffix)] {
		if arg == "--settings" {
			prefixCount++
		}
	}
	if prefixCount != 1 || !reflect.DeepEqual(withPrompt[len(withPrompt)-len(suffix):], suffix) {
		t.Fatalf("settings crossed the prompt boundary: %q", withPrompt)
	}
	if !strings.Contains(strings.Join(withPrompt[:len(withPrompt)-len(suffix)], "|"), "--settings|") {
		t.Fatal("policy settings are after the prompt separator")
	}
}

func TestClaudePowerShellAssistantBuiltinToolsets(t *testing.T) {
	n := codexTestNode(t)
	n.dir = t.TempDir()
	for _, tc := range []struct{ id, origin, toolset, base string }{
		{"ordinary", "", "", assistantBuiltinTools},
		{"inbox", originInbox, "", assistantInboxBuiltinTools},
		{"aside", originAside, "", assistantAsideBuiltinTools},
		{"round", "", roundToolSet, roundBuiltinTools},
	} {
		n.state.put(tc.id, sessionState{Origin: tc.origin, OriginKnown: true})
		args := n.claudeAssistantMCPAndToolsFor(tc.id, t.TempDir(), false, tc.toolset)
		tools := argAfter(args, "--tools")
		if runtime.GOOS == "windows" {
			parts := strings.Split(tools, ",")
			if !slices.Contains(parts, "PowerShell") || slices.Contains(parts, "Bash") {
				t.Fatalf("%s lost its PowerShell tool: %q", tc.id, args)
			}
		} else if tools != tc.base {
			t.Fatalf("non-Windows %s tools changed: %s", tc.id, tools)
		}
		for _, rule := range strings.Split(argAfter(args, "--allowedTools"), ",") {
			if rule == "PowerShell" || strings.HasPrefix(rule, "PowerShell(") {
				t.Fatal("tool availability added an unconditional permission grant")
			}
		}
		if claudeShellBuiltins("linux", tc.base) != tc.base {
			t.Fatal("POSIX toolset changed")
		}
	}
	if claudeShellBuiltins("windows", "") != "" || claudeShellBuiltins("windows", "CustomBashTool,BashOutput") != "CustomBashTool,BashOutput" {
		t.Fatal("non-shell tokens changed")
	}
}

func TestClaudePowerShellGeneratedHooksAndOfflinePolicy(t *testing.T) {
	for _, assistant := range []bool{false, true} {
		s := hookSettingsForOS("windows", "personad.exe", "data", assistant)
		hooks := s["hooks"].(map[string]any)
		want := "PowerShell"
		if assistant {
			want = "Bash|PowerShell"
		}
		found := false
		for _, block := range hooks["PreToolUse"].([]any) {
			found = found || block.(map[string]any)["matcher"] == want
			if block.(map[string]any)["matcher"] == want && block.(map[string]any)["hooks"].([]any)[0].(map[string]any)["onFailure"] != "block" {
				t.Fatal("PowerShell hook execution failure can continue unchecked")
			}
		}
		if !found || hooks["PostToolUse"].([]any)[0].(map[string]any)["matcher"] != "AskUserQuestion" {
			t.Fatal("lost shell gate or question lifecycle")
		}
		if s["env"].(map[string]any)[claudePowerShellToolEnv] != "1" || !reflect.DeepEqual(s["permissions"].(map[string]any)["deny"], []any{"Bash"}) {
			t.Fatal("missing Windows tool policy")
		}
	}
	for _, tool := range []string{"Bash", "PowerShell"} {
		in := hookInput{HookEventName: "PreToolUse", ToolName: tool}
		if !asksPhone(in) {
			t.Fatal("shell approval has no process watcher")
		}
		if holdsForPhone(in, sockRequest{Attempt: "attempt"}) != (tool == "PowerShell") {
			t.Fatal("PowerShell must retry until its AST policy is available; legacy Bash unchanged")
		}
	}
	start := time.Now()
	reply := (&standby{}).answer(sockRequest{Kind: "hook", Attempt: "attempt", Input: mustRaw(hookInput{HookEventName: "PreToolUse", ToolName: "PowerShell", ToolInput: mustRaw(map[string]any{"command": "& $program"})})}).(map[string]any)
	if reply["retry"] != nil || reply["output"] == nil || time.Since(start) > time.Second {
		t.Fatal("offline PowerShell policy silently waited or failed open")
	}
	decision := reply["output"].(map[string]any)["hookSpecificOutput"].(map[string]any)
	if decision["permissionDecision"] != "deny" || !strings.Contains(decision["permissionDecisionReason"].(string), "Reconnect") {
		t.Fatal("offline refusal is not actionable")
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
