package node

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
)

// This fixed program only parses stdin. No user AST, expression, script block or command is invoked.
const powerShellToolParseScript = `
$ErrorActionPreference = 'Stop'
$source = [Console]::In.ReadToEnd()
$tokens = $null; $errors = $null
$ast = [System.Management.Automation.Language.Parser]::ParseInput($source, [ref]$tokens, [ref]$errors)
$unknown = $errors.Count -ne 0
$dynamic = $false
$commands = [Collections.Generic.List[object]]::new()
$literals = [Collections.Generic.List[string]]::new()
$all = @($ast.FindAll({param($n) $n -is [System.Management.Automation.Language.CommandAst]}, $true))
foreach ($call in $all) {
    $words = [Collections.Generic.List[string]]::new()
    foreach ($element in $call.CommandElements) {
        if ($element -is [System.Management.Automation.Language.StringConstantExpressionAst]) {
            $words.Add([string]$element.Value)
        } elseif ($element -is [System.Management.Automation.Language.ConstantExpressionAst] -and $element.Value -is [ValueType]) {
            $words.Add([string]$element.Value)
        } elseif ($element -is [System.Management.Automation.Language.CommandParameterAst] -and !$element.Argument -and $element.Extent.Text -match '^--?[a-zA-Z][a-zA-Z0-9_-]*$') {
            $words.Add($element.Extent.Text)
        } else { $unknown = $true }
    }
    if (!$call.GetCommandName()) { $dynamic = $true; $unknown = $true }
    if ($call.InvocationOperator -eq [System.Management.Automation.Language.TokenKind]::Dot -or $call.Redirections.Count) { $unknown = $true }
    $commands.Add(@{ words = @($words) })
}
foreach ($literal in $ast.FindAll({param($n) $n -is [System.Management.Automation.Language.StringConstantExpressionAst]}, $true)) { $literals.Add([string]$literal.Value) }
if ($ast.ParamBlock -or $ast.BeginBlock -or $ast.ProcessBlock -or $ast.CleanBlock -or !$ast.EndBlock.Statements.Count -or $ast.EndBlock.Traps.Count) { $unknown = $true }
$topCommands = 0
foreach ($statement in $ast.EndBlock.Statements) {
    if ($statement -isnot [System.Management.Automation.Language.PipelineAst] -or $statement.Background) { $unknown = $true; continue }
    foreach ($element in $statement.PipelineElements) {
        if ($element -isnot [System.Management.Automation.Language.CommandAst]) { $unknown = $true } else { $topCommands++ }
    }
}
if ($topCommands -ne $all.Count) { $unknown = $true }
if (@($tokens | Where-Object { $_.Text -eq '--%' }).Count) { $unknown = $true }
@{ unknown = $unknown; dynamic = $dynamic; commands = @($commands); literals = @($literals) } | ConvertTo-Json -Depth 8 -Compress
`

type powerShellToolParse struct {
	Unknown  bool `json:"unknown"`
	Dynamic  bool `json:"dynamic"`
	Commands []struct {
		Words []string `json:"words"`
	} `json:"commands"`
	Literals []string `json:"literals"`
}

var parsePowerShellTool = func(ctx context.Context, command string) (powerShellToolParse, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	shell, err := windowsLoginShell()
	if err != nil {
		return powerShellToolParse{}, err
	}
	cmd := exec.CommandContext(ctx, shell, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", powerShellToolParseScript)
	cmd.Stdin = strings.NewReader(command)
	prepareDesktopChild(cmd)
	out, err := cmd.Output()
	if err != nil {
		return powerShellToolParse{}, errors.New("PowerShell command analysis failed or timed out")
	}
	var parsed powerShellToolParse
	if json.Unmarshal(out, &parsed) != nil {
		return parsed, errors.New("PowerShell command analysis returned invalid data")
	}
	return parsed, nil
}

func powerShellProgramName(value string) string {
	value = strings.ToLower(filepath.Base(strings.ReplaceAll(value, `\`, "/")))
	for _, suffix := range []string{".exe", ".cmd", ".ps1"} {
		value = strings.TrimSuffix(value, suffix)
	}
	return value
}

func powerShellBashInvocation(words []string) bool {
	if len(words) == 0 {
		return false
	}
	for i, word := range words {
		name := powerShellProgramName(word)
		if i > 0 {
			switch powerShellProgramName(words[0]) {
			case "cmd", "pwsh", "powershell", "wsl":
				lower := strings.ToLower(word)
				if strings.Contains(lower, "bash.exe") || strings.Contains(lower, "git-bash") || strings.HasPrefix(strings.TrimLeft(lower, "& \t'\""), "bash ") {
					return true
				}
			}
		}
		if name != "bash" && name != "git-bash" {
			continue
		}
		if i == 0 {
			return true
		}
		switch powerShellProgramName(words[0]) {
		case "start-process", "saps", "start", "cmd", "pwsh", "powershell", "env", "wsl":
			return true
		}
	}
	return false
}

func powerShellOpaqueLauncher(words []string) bool {
	if len(words) == 0 {
		return true
	}
	name := powerShellProgramName(words[0])
	switch name {
	case "iex", "invoke-expression", "invoke-command", "icm", "new-alias", "set-alias", "nal", "sal":
		return true
	case "cmd", "wsl":
		return len(words) > 1
	case "pwsh", "powershell":
		if len(words) == 2 {
			switch strings.ToLower(words[1]) {
			case "--version", "-version", "--help", "-help", "-?":
				return false
			}
		}
		return true
	case "start-process", "saps", "start":
		for _, arg := range words[1:] {
			switch powerShellProgramName(arg) {
			case "cmd", "pwsh", "powershell", "wsl":
				return true
			}
		}
	case "set-item", "new-item", "si", "ni":
		for _, arg := range words[1:] {
			lower := strings.ToLower(arg)
			if strings.HasPrefix(lower, "alias:") || strings.HasPrefix(lower, "function:") || strings.HasPrefix(lower, "env:") {
				return true
			}
		}
	}
	return false
}

const powerShellGateUnknown = "Persona cannot verify this PowerShell command at the command gate. Use direct commands with literal arguments; expressions, assignments, PowerShell evaluation wrappers, dot-sourcing and redirection are unsupported. Submit a gated API command separately."

func (n *Node) powerShellToolGate(ctx context.Context, in hookInput, ix proto.Interaction) (any, error) {
	var input struct {
		Command string `json:"command"`
	}
	if json.Unmarshal(in.ToolInput, &input) != nil || input.Command == "" {
		return preToolDecision("deny", powerShellGateUnknown), nil
	}
	parsed, err := parsePowerShellTool(ctx, input.Command)
	if err != nil {
		return preToolDecision("deny", powerShellGateUnknown), nil
	}
	for _, call := range parsed.Commands {
		if powerShellBashInvocation(call.Words) {
			return preToolDecision("deny", "Git Bash is disabled for Persona Windows sessions. Run the command directly in PowerShell."), nil
		}
		if powerShellOpaqueLauncher(call.Words) {
			return preToolDecision("deny", powerShellGateUnknown), nil
		}
	}
	if !n.isAssistantSession(in.SessionID) {
		if parsed.Dynamic || parsed.Unknown {
			return preToolDecision("deny", powerShellGateUnknown), nil
		}
		return map[string]any{"continue": true}, nil
	}
	cfg := n.assistantLark(ctx)
	texts := append([]string{input.Command}, parsed.Literals...)
	for _, call := range parsed.Commands {
		texts = append(texts, call.Words...)
	}
	text := strings.Join(texts, "\n")
	for _, g := range cfg.Gates {
		for _, secret := range g.Secret {
			if secret != "" && strings.Contains(strings.ToLower(text), strings.ToLower(secret)) {
				return preToolDecision("deny", "Do not read, print or directly use gate credentials; use the configured command gate."), nil
			}
		}
	}
	if larkMentionsConfigPath(strings.ToLower(strings.ReplaceAll(text, `\`, "/"))) || strings.Contains(text, "/proc/") && strings.Contains(text, "environ") {
		return preToolDecision("deny", "Do not read or change CLI credential/configuration files or process environments."), nil
	}
	if parsed.Unknown || parsed.Dynamic || len(parsed.Commands) == 0 {
		return preToolDecision("deny", powerShellGateUnknown), nil
	}
	if len(parsed.Commands) > 1 {
		_, aimed := gateAimed(cfg.Gates, text)
		if textMentionsGateOrCLI(cfg.Gates, text) || aimed {
			return preToolDecision("deny", powerShellGateUnknown), nil
		}
		return map[string]any{"continue": true}, nil
	}
	words := parsed.Commands[0].Words
	name := powerShellProgramName(words[0])
	args := words[1:]
	var v larkVerdict
	gate := -1
	for i, g := range cfg.Gates {
		if name == powerShellProgramName(g.Command) || g.Script != "" && name == powerShellProgramName(g.Script) {
			gate = i
			break
		}
	}
	var call larkCall
	var deny string
	var ok bool
	if gate >= 0 {
		call, deny, ok = parseGateCall(cfg.Gates[gate], args, nil, nil, in.Cwd)
		call.Gate = gate
	} else if name == "lark-cli" {
		call, deny, ok = parseLarkCLIWithOpts(args, n.larkCLIRisk(cfg), larkDownloadOpts{cwd: in.Cwd, home: n.home, remote: n.isRemoteRuntimeSession(in.SessionID)})
	} else {
		if _, aimed := gateAimed(cfg.Gates, text); aimed {
			return preToolDecision("deny", "Use the configured command gate instead of accessing its API directly."), nil
		}
		if textMentionsGateOrCLI(cfg.Gates, text) {
			return preToolDecision("deny", powerShellGateUnknown), nil
		}
		return map[string]any{"continue": true}, nil
	}
	if deny != "" {
		return preToolDecision("deny", deny), nil
	}
	if !ok {
		return preToolDecision("deny", powerShellGateUnknown), nil
	}
	v.calls = []larkCall{call}
	out, err := n.larkCheckClassified(ctx, in.SessionID, in.Cwd, input.Command, ix, &v)
	if err != nil {
		return nil, err
	}
	if out.decision == "" {
		return map[string]any{"continue": true}, nil
	}
	return preToolDecision(out.decision, out.reason), nil
}
