package nodeclient

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPowerShellPreHookAlwaysReachesASTGate(t *testing.T) {
	input := json.RawMessage(`{"hook_event_name":"PreToolUse","tool_name":"PowerShell","tool_input":{"command":"& $program"}}`)
	if !mentionsGateWord(input, "cua-driver,op") || !runsCua(input) {
		t.Fatal("a PowerShell expression was filtered before its AST policy")
	}
	input = json.RawMessage(`{"hook_event_name":"PostToolUse","tool_name":"PowerShell","tool_input":{"command":"& $program"}}`)
	if mentionsGateWord(input, "cua-driver,op") || runsCua(input) {
		t.Fatal("post hook became a blocking pre hook")
	}
}

func TestPowerShellHookTransportFailsClosed(t *testing.T) {
	old := shellPolicyReadyWait
	shellPolicyReadyWait = 100 * time.Millisecond
	t.Cleanup(func() { shellPolicyReadyWait = old })
	const input = `{"hook_event_name":"PreToolUse","tool_name":"PowerShell","tool_input":{"command":"& $program"}}`
	for _, tc := range []struct {
		name         string
		lines        []string
		wait         time.Duration
		wantContinue bool
	}{
		{name: "missing socket"},
		{name: "old handler", lines: []string{`{"output":null}`}},
		{name: "initial blackhole", wait: 300 * time.Millisecond},
		{name: "ack then disconnect", lines: []string{`{"shell_policy_ready":true}`}},
		{name: "ack invalid JSON", lines: []string{`{"shell_policy_ready":true}`, `{`}},
		{name: "ack missing output", lines: []string{`{"shell_policy_ready":true}`, `{}`}},
		{name: "ack null output", lines: []string{`{"shell_policy_ready":true}`, `{"output":null}`}},
		{name: "ack malformed output", lines: []string{`{"shell_policy_ready":true}`, `{"output":"ignored text"}`}},
		{name: "checked local continue", lines: []string{`{"shell_policy_ready":true}`, `{"output":{"continue":true}}`}, wantContinue: true},
		{name: "approval may wait after ack", lines: []string{`{"shell_policy_ready":true}`, `{"output":{"continue":true}}`}, wait: 200 * time.Millisecond, wantContinue: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := os.MkdirTemp("", "nc-ps-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			t.Setenv("PERSONA_HOME", dir)
			if tc.name != "missing socket" {
				if err := os.MkdirAll(filepath.Dir(SocketPath()), 0700); err != nil {
					t.Fatal(err)
				}
				ln, err := net.Listen("unix", SocketPath())
				if err != nil {
					t.Fatal(err)
				}
				defer ln.Close()
				done := make(chan struct{})
				t.Cleanup(func() { <-done })
				go func() {
					defer close(done)
					c, err := ln.Accept()
					if err != nil {
						return
					}
					defer c.Close()
					_, _ = bufio.NewReader(c).ReadBytes('\n')
					for i, line := range tc.lines {
						if i == 1 && tc.wait > 0 {
							time.Sleep(tc.wait)
						}
						_, _ = c.Write([]byte(line + "\n"))
					}
					if len(tc.lines) == 0 {
						time.Sleep(tc.wait)
					}
				}()
			}
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			start := time.Now()
			out := Hook(ctx, json.RawMessage(input), "")
			if tc.wantContinue {
				if string(out) != `{"continue":true}` {
					t.Fatalf("changed ordinary permission flow: %s", out)
				}
			} else if !strings.Contains(string(out), `"permissionDecision":"deny"`) {
				t.Fatalf("policy failed open: %s", out)
			}
			if time.Since(start) > time.Second {
				t.Fatal("initial policy failure silently waited for approval")
			}
		})
	}
	for _, invalid := range []string{`null`, `{}`, `"text"`, `{"continue":false}`, `{"hookSpecificOutput":{"permissionDecision":"allow"}}`} {
		if !strings.Contains(string(checkedPowerShellHookOutput(json.RawMessage(invalid))), `"permissionDecision":"deny"`) {
			t.Fatalf("invalid policy output accepted: %s", invalid)
		}
	}
	t.Setenv("PERSONA_HOME", t.TempDir())
	if out := Hook(context.Background(), json.RawMessage(`{"hook_event_name":"PreToolUse","tool_name":"Bash"}`), ""); out != nil {
		t.Fatal("legacy Bash no-node behavior changed")
	}
}
