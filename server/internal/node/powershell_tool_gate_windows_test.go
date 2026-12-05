package node

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nwverse/persona/server/internal/proto"
)

func init() { claudePowerShellVersionOf = func(context.Context) string { return "2.1.337" } }

func TestPowerShellToolASTUsesRealParserWithoutExecution(t *testing.T) {
	command := `& 'C:\Program Files\tool.exe' '' 'O''Example' '中文' '$HOME' "back` + "`" + `$tick"`
	parsed, err := parsePowerShellTool(context.Background(), command)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{`C:\Program Files\tool.exe`, "", "O'Example", "中文", "$HOME", "back$tick"}
	if parsed.Unknown || len(parsed.Commands) != 1 || !reflect.DeepEqual(parsed.Commands[0].Words, want) {
		t.Fatalf("argv boundaries lost: %+v", parsed)
	}
	marker := filepath.Join(t.TempDir(), "must-not-exist")
	if _, err := parsePowerShellTool(context.Background(), "New-Item -ItemType File -Path "+powerShellQuote(marker)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("the parser executed user input")
	}
	for _, opaque := range []string{`Get-Content $env:EXAMPLE_TOKEN`, `& $tool POST /write`, `Write-Output $(ex POST /write)`, `& { ex POST /write }`, `. './script.ps1'`, `ex GET /read > out.json`, `ex --% GET /read`, `$x='ex'; & $x GET /read`} {
		p, err := parsePowerShellTool(context.Background(), opaque)
		if err != nil || !p.Unknown {
			t.Errorf("full AST was accepted: %q %+v %v", opaque, p, err)
		}
	}
	for _, command := range []string{`Get-Process | Sort-Object CPU | Select-Object -First 10`, `Set-Location -LiteralPath 'C:/work'; git status`} {
		p, err := parsePowerShellTool(context.Background(), command)
		if err != nil || p.Unknown || len(p.Commands) < 2 {
			t.Fatalf("static local sequence rejected: %s %+v %v", command, p, err)
		}
	}
}

func runPowerShellGateHook(t *testing.T, r *spaceRig, cwd, command string) map[string]any {
	t.Helper()
	r.n.mu.Lock()
	r.n.procs[testThread] = &assistantProc{id: testThread, agent: "claude", cwd: cwd}
	r.n.mu.Unlock()
	in := hookInput{HookEventName: "PreToolUse", ToolName: "PowerShell", SessionID: testThread, ToolUseID: "toolu_powershell", Cwd: cwd, ToolInput: mustRaw(map[string]any{"command": command, "description": "reviewed command"})}
	out, err := r.n.handleHook(context.Background(), sockRequest{Kind: "hook", Input: mustRaw(in), Attempt: "powershell-attempt"})
	if err != nil {
		t.Fatal(err)
	}
	if out == nil {
		t.Fatal("PowerShell policy returned no checked response")
	}
	if continued, ok := out.(map[string]any)["continue"].(bool); ok && continued {
		if len(out.(map[string]any)) != 1 {
			t.Fatal("local continuation also changed permission handling")
		}
		return nil
	}
	return out.(map[string]any)["hookSpecificOutput"].(map[string]any)
}

func TestPowerShellToolGateRejectsBashAndUnknownCommands(t *testing.T) {
	r := newLarkEditRig(t, func(proto.Interaction) proto.Resolution {
		t.Fatal("unsafe command reached approval")
		return proto.Resolution{}
	})
	cwd := t.TempDir()
	for _, command := range []string{`bash.exe -c 'echo no'`, `& 'C:\Program Files\Git\bin\BASH.EXE' -c x`, `Start-Process -FilePath git-bash.exe`, `cmd.exe /c 'bash.exe -c x'`, `pwsh -Command 'bash.exe -c x'`, `pwsh -Command 'Get-Date; bash --version'`, `pwsh -EncodedCommand 'ZQB4AGkAdAAgADAA'`, `Invoke-Expression 'bash --version'`, `iex 'bash --version'`, `New-Alias b bash; b --version`, `& $program`, `ex GET /read; Remove-Item x`, `ex GET /read | Write-Output`, `Get-Content $env:example_token`, `Get-Content 'C:\test\.LARK-CLI\credentials.json'`} {
		result := runPowerShellGateHook(t, r, cwd, command)
		if result == nil || result["permissionDecision"] != "deny" {
			t.Errorf("not refused: %q %#v", command, result)
		}
	}
	for _, command := range []string{`go test './internal/node'`, `Write-Output 'bash'`, `Get-Process | Sort-Object CPU | Select-Object -First 10`, `Set-Location -LiteralPath 'C:/work'; git status`, `python '-cprint("hello")'`, `node '-econsole.log("hello")'`, `python '-cimport subprocess; subprocess.run(["bash","--version"])'`} {
		got := runPowerShellGateHook(t, r, cwd, command)
		if got != nil {
			t.Fatalf("ordinary local command changed permission flow: %s %#v", command, got)
		}
	}
}

func TestPowerShellToolGateBindsApprovalAndRejectsEditWithoutGrant(t *testing.T) {
	for _, edited := range []bool{false, true} {
		t.Run(map[bool]string{false: "unchanged", true: "edited"}[edited], func(t *testing.T) {
			r := newLarkEditRig(t, func(ix proto.Interaction) proto.Resolution {
				res := proto.Resolution{Allow: boolp(true)}
				if edited {
					res.EditedText = "changed body"
				}
				return res
			})
			cwd := t.TempDir()
			r.processIn(cwd, testThread)
			command := `& ex POST '/conversations/F1/messages' '{"text":"literal $HOME"}'`
			result := runPowerShellGateHook(t, r, cwd, command)
			want := "allow"
			if edited {
				want = "deny"
			}
			if result == nil || result["permissionDecision"] != want || result["updatedInput"] != nil {
				t.Fatalf("unexpected decision: %#v", result)
			}
			card := r.hub.lastCreated(t)
			if card.ToolName != "PowerShell" {
				t.Fatal("approval changed shell identity")
			}
			if card.ToolUseID != "toolu_powershell" || card.ExecutionCwd != cwd || !strings.Contains(string(card.ToolInput), "literal $HOME") || card.EditableText != "" {
				t.Fatalf("lost execution identity: %#v", card)
			}
			p := r.n.gates()
			p.mu.Lock()
			grants := len(p.grants)
			p.mu.Unlock()
			if edited && grants != 0 || !edited && grants != 1 {
				t.Fatalf("grants=%d edited=%v", grants, edited)
			}
		})
	}
}

func TestPowerShellToolGateParserCancellationDenies(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out, err := (&Node{}).powerShellToolGate(ctx, hookInput{ToolInput: mustRaw(map[string]any{"command": "go version"})}, proto.Interaction{})
	if err != nil || out == nil || out.(map[string]any)["hookSpecificOutput"].(map[string]any)["permissionDecision"] != "deny" {
		t.Fatalf("cancelled parser failed open: %#v %v", out, err)
	}
}
