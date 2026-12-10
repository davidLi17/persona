//go:build windows

package node

import (
	"github.com/nwverse/persona/server/internal/host"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestWindowsTerminalSocketPeerPID(t *testing.T) {
	dir, err := os.MkdirTemp("", "pt-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "p.sock"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	if err := listener.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		c, err := net.Dial("unix", listener.Addr().String())
		if err == nil {
			defer c.Close()
			b := make([]byte, 1)
			_, err = c.Read(b)
		}
		result <- err
	}()
	peer, err := listener.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	pid, err := ccPluginPeerPID(peer)
	if err != nil || pid != os.Getpid() {
		t.Fatalf("Windows kernel peer PID=%d err=%v, want %d", pid, err, os.Getpid())
	}
	n, _ := testNode(t)
	n.logger = log.New(io.Discard, "", 0)
	n.runtimes = newRuntimeRegistry()
	n.procs["victim"] = &assistantProc{id: "victim", cmd: &exec.Cmd{Process: &os.Process{Pid: 2147483646}}}
	if _, asst, _ := n.mcpSession(peer, sockRequest{Assistant: true, SessionID: "victim"}); asst {
		t.Fatal("a known assistant name bypassed the real Windows peer PID")
	}
	n.procs["victim"] = &assistantProc{id: "victim", cmd: &exec.Cmd{Process: &os.Process{Pid: os.Getpid()}}}
	if id, asst, _ := n.mcpSession(peer, sockRequest{Assistant: true, SessionID: "forged-other"}); !asst || id != "victim" {
		t.Fatalf("real assistant lost identity: %s %v", id, asst)
	}
	n.agents["worker"] = host.Agent{Agent: "codex", PaneID: "hc:worker", ForegroundPID: os.Getpid()}
	n.state.put("worker", sessionState{SupervisedTask: true})
	if id, asst := n.cliAssistantCaller(peer); asst || id != "" {
		t.Fatalf("formal Worker inherited assistant CLI identity: %s %v", id, asst)
	}
	if id, asst, _ := n.mcpSession(peer, sockRequest{Assistant: true, SessionID: "victim"}); asst || id != "worker" {
		t.Fatalf("formal worker inherited assistant identity: %s %v", id, asst)
	}
	if _, err := peer.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}
