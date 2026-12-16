package node

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/host"
)

// TestPortsHelper is the child TestScanListenersFindsAChildsServer starts: it serves a page on loopback, prints its
// port and waits until killed.
func TestPortsHelper(t *testing.T) {
	if os.Getenv("PERSONA_PORTS_HELPER") == "" {
		t.Skip("helper process only")
	}
	ln, err := net.Listen("tcp", os.Getenv("PERSONA_PORTS_HELPER"))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Println("port", ln.Addr().(*net.TCPAddr).Port)
	_ = http.Serve(ln, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<title>Child</title>")
	}))
}

// On Windows the scan finds a server a pane's process started (its child, on IPv4 and on IPv6), from the system's
// tables, with no ps or lsof on PATH; a process outside the pane is not the pane's.
func TestScanListenersFindsAChildsServer(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // nothing to run: the scan must not need a program
	for _, addr := range []string{"127.0.0.1:0", "[::1]:0"} {
		t.Run(addr, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestPortsHelper$")
			cmd.Env = append(os.Environ(), "PERSONA_PORTS_HELPER="+addr)
			out, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
			port := 0
			lines := make(chan string, 1)
			go func() {
				sc := bufio.NewScanner(out)
				for sc.Scan() {
					if v, ok := strings.CutPrefix(sc.Text(), "port "); ok {
						lines <- v
						return
					}
				}
			}()
			select {
			case v := <-lines:
				port, _ = strconv.Atoi(v)
			case <-time.After(30 * time.Second):
				t.Fatal("the helper did not listen")
			}
			// The pane: the test process is its shell, the helper its child.
			procs, err := listProcs(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			table, err := winListeners()
			if err != nil {
				t.Fatal(err)
			}
			found, err := scanListeners(context.Background(), procs, map[string][]int{"w1:p1": {1 << 30, os.Getpid()}}, nil, nil, table)
			if err != nil {
				t.Fatal(err)
			}
			ls := found["w1:p1"]
			i := slices.IndexFunc(ls, func(l listener) bool { return l.port == port })
			if i < 0 {
				t.Fatalf("port %d not found in %+v", port, ls)
			}
			if ls[i].pid != cmd.Process.Pid || ls[i].cmd == "" {
				t.Fatalf("listener = %+v, want pid %d", ls[i], cmd.Process.Pid)
			}
			if got := probePort(context.Background(), port, ls[i].addr); !got.http || got.title != "Child" {
				t.Fatalf("probe %+v", got)
			}
			// Feed the real child's listener through the transcript path. A stable kick
			// must leave the published service intact without listing processes.
			h := &procHost{bareHost: bareHost{kind: host.Herdr}, pids: []int{os.Getpid()}}
			n := &Node{hosts: host.NewRegistry(h), agents: map[string]host.Agent{"one": {PaneID: "w1:p1", Agent: "codex"}}, logger: log.Default()}
			read := func() ([]listener, error) { return []listener{ls[i]}, nil }
			if !n.scanPortsWithTable(t.Context(), true, read) || n.scanPortsWithTable(t.Context(), true, read) {
				t.Fatal("only discovery should change the port list")
			}
			if ps := n.portsOf("w1:p1"); len(ps) != 1 || ps[0].Title != "Child" || n.ports.stats.processes.calls != 1 {
				t.Fatalf("cached ports=%v, process scans=%d", ps, n.ports.stats.processes.calls)
			}
			if !n.scanPortsWithTable(t.Context(), true, func() ([]listener, error) { return nil, nil }) || len(n.portsOf("w1:p1")) != 0 {
				t.Fatal("removed listener still listed")
			}
			// Another pane, rooted at a sibling of the helper (not its ancestor), does not get it.
			sib := exec.Command(os.Args[0], "-test.run=^TestProcHelper$")
			sib.Env = append(os.Environ(), "PERSONA_PROC_HELPER=1")
			if err := sib.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = sib.Process.Kill(); _ = sib.Wait() })
			if procs, err = listProcs(context.Background()); err != nil { // the table again: it has the sibling now
				t.Fatal(err)
			}
			other, err := scanListeners(context.Background(), procs, map[string][]int{"w2:p1": {1 << 30, sib.Process.Pid}}, nil, nil, table)
			if err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(other["w2:p1"], func(l listener) bool { return l.port == port }) {
				t.Fatalf("a sibling's pane got the helper's port: %+v", other["w2:p1"])
			}
		})
	}
}

func TestWindowsPortKicks(t *testing.T) {
	ctx := context.Background()
	h := &procHost{bareHost: bareHost{kind: host.Herdr}, pids: []int{os.Getpid()}}
	n := &Node{hosts: host.NewRegistry(h), agents: map[string]host.Agent{"one": {PaneID: "w:p1", Agent: "codex"}}, logger: log.Default()}
	n.ports.kick = make(chan struct{}, 1)
	table := []listener{{pid: os.Getpid(), port: 8000, addr: "127.0.0.1"}, {pid: os.Getpid(), port: 8001, addr: "::1"}}
	var failure error
	read := func() ([]listener, error) { return slices.Clone(table), failure }
	check := func(why string, kicked, full bool) {
		t.Helper()
		s := &n.ports.stats
		before, reads := s.processes.calls, s.listeners.calls
		n.scanPortsWithTable(ctx, kicked, read)
		if (s.processes.calls > before) != full || s.listeners.calls != reads+1 {
			t.Fatalf("%s: process scans %d, table reads %d", why, s.processes.calls-before, s.listeners.calls-reads)
		}
	}
	check("first", true, true)
	slices.Reverse(table)
	check("same listeners", true, false)
	table[0].port++
	check("port", true, true)
	table[0].addr = "::"
	check("address", true, true)
	table[0].pid = 1 << 30
	check("pid", true, true)
	check("unchanged", true, false)
	failure = fmt.Errorf("table unavailable")
	check("failed read", true, false)
	failure = nil
	check("after failure", true, true)
	n.ports.probes = map[string]portProbe{"pending": {pending: true, tries: 4}}
	check("pending", true, true)
	n.recheckPorts()
	check("preview", true, true)
	check("timer", false, true)
	n.ports.fullAt = time.Now().Add(-portSweep)
	check("sweep due under kicks", true, true)
	n.agents["two"] = host.Agent{PaneID: "w:p2", Agent: "claude"}
	check("start", true, true)
	delete(n.agents, "one")
	check("exit", true, true)
	n.agents["two"] = host.Agent{PaneID: "w:p1", Agent: "claude"}
	check("moved", true, true)
	n.agents["two"] = host.Agent{PaneID: "w:p1", Agent: "claude", ForegroundPID: os.Getpid()}
	check("new foreground", true, true)
	n.portOwnersChanged()
	check("restarted between scans", true, true)
	check("stable again", true, false)
	delete(n.agents, "two")
	n.scanPortsWithTable(ctx, true, read)
	if len(n.ports.roots) > 0 || len(n.ports.table) > 0 {
		t.Fatal("last pane not cleared")
	}
}
