package toolcli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/nwverse/persona/server/internal/proto"
)

type cliProblem struct {
	Code        string         `json:"code"`
	Message     string         `json:"message"`
	Hint        string         `json:"hint"`
	NextCommand string         `json:"next_command"`
	Details     map[string]any `json:"details"`
}

func safeToolName(name string) bool {
	if name == "" {
		return false
	}
	for _, c := range name {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
			return false
		}
	}
	return true
}

func (f failer) problem(exit int, msg string, retry int) cliProblem {
	p := cliProblem{Code: "TOOL_FAILED", Message: msg, Hint: "Read the tool help and check the current state before retrying a write.", Details: map[string]any{}}
	if f.tool != "" {
		p.NextCommand = "personad tool " + f.tool + " --help"
	}
	lower := strings.ToLower(msg)
	switch exit {
	case exitUsage:
		p.Code, p.Hint = "CLI_INPUT_ERROR", "Supply one tool name and a valid JSON object; check its required parameters."
		if p.NextCommand == "" {
			p.NextCommand = "personad tool --help"
		}
	case exitUnavailable:
		p.Code, p.Hint, p.NextCommand = "TOOL_UNAVAILABLE", "Check the Persona connection and run from this session's verified process.", ""
	case exitRateLimited:
		p.Code, p.Hint, p.NextCommand = "RATE_LIMITED", "Wait for the reported retry interval before trying again.", ""
	case exitDeclined:
		p.Code, p.Hint, p.NextCommand = "PERMISSION_DENIED", "Check this session's permissions or the owner's decision; do not retry a declined write automatically.", ""
	case exitUnanswered:
		p.Code, p.Hint, p.NextCommand = "UNANSWERED", "The confirmation received no answer. Check its state before asking again.", ""
	case exitInterrupted:
		p.Code, p.Hint, p.NextCommand = "INTERRUPTED", "The pending call was cancelled. Check whether an approved write already completed.", ""
	}
	switch {
	case strings.Contains(lower, "no answer within"), strings.Contains(lower, "deadline exceeded"), strings.Contains(lower, "timed out"), strings.Contains(msg, "超时"):
		p.Code, p.Hint, p.NextCommand = "TIMEOUT", "Check the connection and the tool's state. For a long question use wait=false if its help offers that option.", ""
	case strings.Contains(lower, "offline"), strings.Contains(msg, "离线"), strings.Contains(lower, "no phone"):
		p.Code, p.Hint, p.NextCommand = "DEVICE_OFFLINE", "Reconnect the phone or target device, then check its status before retrying.", ""
	case strings.Contains(lower, "permission"), strings.Contains(lower, "not allowed"), strings.Contains(msg, "无权"), strings.Contains(msg, "权限"), strings.Contains(msg, "只能在助手"):
		p.Code, p.Hint, p.NextCommand = "PERMISSION_DENIED", "Run in the authorized Persona session. An Agent cannot use the assistant's identity.", ""
	case strings.Contains(lower, "required"), strings.Contains(lower, "missing"), strings.Contains(lower, "not json"), strings.Contains(lower, "not a json"), strings.Contains(msg, "必填"):
		if exit == exitUsage || exit == exitFailed {
			p.Code, p.Hint = "CLI_INPUT_ERROR", "Read the parameter schema, provide the required fields, and pass complex JSON through UTF-8 stdin."
		}
	}
	if retry > 0 {
		p.Details["retry_after"] = retry
	}
	return p
}

func (f failer) emit(exit int, p cliProblem) int {
	if f.text {
		fmt.Fprintf(f.stderr, "%s: %s\nHint: %s\n", p.Code, p.Message, p.Hint)
		if p.NextCommand != "" {
			fmt.Fprintf(f.stderr, "Next: %s\n", p.NextCommand)
		}
	} else {
		enc := json.NewEncoder(f.stderr)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(map[string]any{"ok": false, "error": p})
	}
	return exit
}

func (f failer) resultFailure(ctx context.Context, res proto.ToolResult) int {
	exit, retry := classify(res)
	var rendered bytes.Buffer
	if err := writeResult(&rendered, res); err != nil {
		return f.fail(exitFailed, err.Error(), 0)
	}
	p := f.problem(exit, strings.TrimSuffix(rendered.String(), "\n"), retry)
	p.Details["result"] = res
	if p.Code == "CLI_INPUT_ERROR" {
		exit = exitUsage
	}
	if f.tool != "" && (strings.Contains(strings.ToLower(p.Message), "unknown tool") || strings.Contains(strings.ToLower(p.Message), "is not available")) {
		// Only a catalog this caller can actually read may supply a correction.
		if tools, err := toolCatalog(ctx); err == nil {
			f.suggest(&p, tools)
			if p.Code == "TOOL_NOT_FOUND" {
				exit = exitUnavailable
			}
		}
	}
	return f.emit(exit, p)
}

// Names are short ASCII identifiers. A small edit distance avoids guessing a
// different operation when the requested name is genuinely unavailable.
func (f failer) suggest(p *cliProblem, tools []proto.Tool) {
	best, distance := "", 3
	for _, tool := range tools {
		d := editDistance(f.tool, tool.Name)
		if d == 0 {
			return
		}
		if d < distance {
			best, distance = tool.Name, d
		}
	}
	if best != "" {
		p.Code, p.Hint = "TOOL_NOT_FOUND", "Did you mean "+best+"? Read its help before calling it."
		p.NextCommand = "personad tool " + best + " --help"
		p.Details["suggestion"] = best
	} else {
		p.Code, p.Hint, p.NextCommand = "TOOL_NOT_FOUND", "List the tools available to this session.", "personad tool --list"
	}
}

func editDistance(a, b string) int {
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		previous := row[0]
		row[0] = i + 1
		for j := range len(b) {
			cost := 0
			if a[i] != b[j] {
				cost = 1
			}
			old := row[j+1]
			row[j+1] = min(row[j+1]+1, row[j]+1, previous+cost)
			previous = old
		}
	}
	return row[len(b)]
}
