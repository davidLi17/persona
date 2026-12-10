package node

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nwverse/persona/server/internal/osproc"
	"github.com/nwverse/persona/server/internal/proto"
)

func TestCLIProcessIdentityHelper(t *testing.T) {
	socket := os.Getenv("PERSONA_CLI_TEST_SOCKET")
	if socket == "" {
		return
	}
	for _, kind := range []string{"cli.tools", "cli.call"} {
		c, err := net.Dial("unix", socket)
		if err != nil {
			t.Fatal(err)
		}
		err = json.NewEncoder(c).Encode(map[string]any{"kind": kind, "name": "todo_list", "args": map[string]any{}, "session_id": "forged"})
		if err != nil {
			t.Fatal(err)
		}
		line, err := bufio.NewReader(c).ReadBytes('\n')
		c.Close()
		if err != nil || !strings.Contains(string(line), "verified-main") {
			t.Fatalf("%s: %s %v", kind, line, err)
		}
	}
	fmt.Println("CLI_PROCESS_OK")
}

// A real socket and real shell descendants exercise Windows peer PID lookup,
// which the old CLI never performed. Register only this test's live root process.
func TestCLIRealShellDescendants(t *testing.T) {
	n, hub := runtimeNode(t)
	n.procs["verified-main"] = &assistantProc{id: "verified-main", cmd: &exec.Cmd{Process: &os.Process{Pid: os.Getpid()}}, pidStart: procStartMark(os.Getpid())}
	hub.mu.Lock()
	hub.answer = func(method string, raw json.RawMessage) (any, error, bool) {
		if method != "cli.tools" && method != "mcp.call" {
			return nil, nil, false
		}
		var p map[string]any
		_ = json.Unmarshal(raw, &p)
		if p["session_id"] != "verified-main" || p["assistant"] != true {
			t.Errorf("wrong identity: %s", raw)
		}
		if method == "cli.tools" {
			return map[string]any{"tools": []proto.Tool{{Name: "todo_list", Description: "verified-main"}}}, nil, true
		}
		return proto.TextResult("verified-main", false), nil, true
	}
	hub.mu.Unlock()
	dir, err := os.MkdirTemp("", "cli-peer-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go n.serveSock(t.Context(), c)
		}
	}()
	exe := strings.ReplaceAll(os.Args[0], "\\", "/")
	for _, shell := range []string{"pwsh", "bash"} {
		t.Run(shell, func(t *testing.T) {
			shellExe := shell
			if shell == "bash" && runtime.GOOS == "windows" {
				git, err := exec.LookPath("git")
				if err != nil {
					t.Skip(err)
				}
				shellExe = filepath.Join(filepath.Dir(filepath.Dir(git)), "bin", "bash.exe")
			}
			if _, err := exec.LookPath(shellExe); err != nil {
				t.Skip(err)
			}
			var cmd *exec.Cmd
			if shell == "pwsh" {
				cmd = exec.CommandContext(t.Context(), shellExe, "-NoProfile", "-NonInteractive", "-Command", "& '"+strings.ReplaceAll(exe, "'", "''")+"' '-test.run=^TestCLIProcessIdentityHelper$'")
			} else {
				cmd = exec.CommandContext(t.Context(), shellExe, "-c", "'"+strings.ReplaceAll(exe, "'", "'\\''")+"' '-test.run=^TestCLIProcessIdentityHelper$'")
			}
			cmd.Env = append(os.Environ(), "PERSONA_CLI_TEST_SOCKET="+socket)
			cmd.SysProcAttr = osproc.HiddenGroupAttr()
			out, err := cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(out), "CLI_PROCESS_OK") {
				t.Fatalf("%v: %s", err, out)
			}
		})
	}
}
