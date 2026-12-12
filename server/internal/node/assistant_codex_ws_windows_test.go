package node

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/nwverse/persona/server/internal/proto"
	"golang.org/x/sys/windows"
)

// A separate executable under pwsh just like the real Windows launcher. Record
// every delivered input, including one whose acknowledgement never arrives.
func TestAssistantCodexWSChild(t *testing.T) {
	trace := os.Getenv("PERSONA_TEST_WS_TRACE")
	if trace == "" {
		return
	}
	home := os.Getenv("CODEX_HOME")
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(nil, 2<<20)
	for sc.Scan() {
		var m struct {
			ID     int
			Method string
			Params struct {
				ThreadID, Model string
				Input           []struct{ Text string }
			}
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.ID == 0 {
			continue
		}
		result := map[string]any{}
		turn := ""
		switch m.Method {
		case "initialize":
			result["codexHome"] = home
		case "thread/start":
			t.Fatal("must resume")
		case "thread/resume":
			if m.Params.ThreadID != testThread {
				t.Fatal("wrong thread")
			}
			if os.Getenv("PERSONA_TEST_WS_REFUSE") == "1" {
				if err := os.WriteFile(trace+".refused", []byte("resume refused"), 0600); err != nil {
					t.Fatal(err)
				}
				fmt.Printf("{\"id\":%d,\"error\":{\"code\":-1,\"message\":\"resume refused\"}}\n", m.ID)
				continue
			}
			result["thread"] = map[string]string{"id": testThread}
		case "thread/backgroundTerminals/list":
			result["data"] = []string{}
		case "turn/start":
			turn = m.Params.Input[len(m.Params.Input)-1].Text
			f, err := os.OpenFile(trace, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintln(f, os.Getpid(), m.Params.ThreadID, m.Params.Model, turn)
			f.Close()
			if turn == "lost-ack" {
				os.Exit(0)
			}
			result["turn"] = map[string]string{"id": turn}
		}
		b, _ := json.Marshal(map[string]any{"id": m.ID, "result": result})
		fmt.Println(string(b))
		if turn == "" {
			continue
		}
		if strings.HasPrefix(turn, "warn") {
			fmt.Printf("{\"method\":\"warning\",\"params\":{\"threadId\":%q,\"message\":\"Falling back from WebSockets to HTTPS transport.\"}}\n", testThread)
		}
		if turn == "log-only" {
			writeAssistantWSLog(t, home)
		}
		fmt.Printf("{\"method\":\"turn/completed\",\"params\":{\"threadId\":%q,\"turn\":{\"id\":%q,\"status\":\"completed\"}}}\n", testThread, turn)
	}
	os.Exit(0)
}

func writeAssistantWSLog(t *testing.T, home string) {
	dll := windows.NewLazySystemDLL("winsqlite3.dll")
	name, err := windows.BytePtrFromString(filepath.Join(home, "logs_2.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	var db uintptr
	rc, _, _ := dll.NewProc("sqlite3_open_v2").Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&db)), 6, 0)
	if rc != 0 {
		t.Fatalf("sqlite open: %d", rc)
	}
	defer dll.NewProc("sqlite3_close").Call(db)
	now := time.Now()
	stmt, err := windows.BytePtrFromString(fmt.Sprintf(
		"CREATE TABLE logs(thread_id TEXT, process_uuid TEXT, ts INTEGER, ts_nanos INTEGER, level TEXT, target TEXT, feedback_log_body TEXT);"+
			"CREATE INDEX idx_logs_thread_id_ts ON logs(thread_id,ts DESC,ts_nanos DESC);"+
			"INSERT INTO logs VALUES('%s','pid:%d:test',%d,%d,'WARN','codex_core::client','session_loop{}:run_sampling_request{turn_id=log-only model=test}:handle_response_stream_error{request=Sampling}: falling back to HTTP reason=\"io\"');",
		testThread, os.Getpid(), now.Unix(), now.Nanosecond()))
	if err != nil {
		t.Fatal(err)
	}
	if rc, _, _ := dll.NewProc("sqlite3_exec").Call(db, uintptr(unsafe.Pointer(stmt)), 0, 0, 0); rc != 0 {
		t.Fatalf("sqlite seed: %d", rc)
	}
}

func TestAssistantCodexWSWindowsTurns(t *testing.T) {
	n := codexTestNode(t)
	n.dir = filepath.Join(n.home, ".persona")
	n.codices = newCodexRegistry()
	n.codices.scan = func() []codexProcess { return nil }
	n.codices.checked = func() ([]codexProcess, bool) { return nil, true }
	fixtureCodexIndex(n.codices)
	hub := withFakeHub(t, n)
	cwd := t.TempDir()
	bin := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Link(exe, filepath.Join(bin, "codex.exe")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "cx_ws_test.ps1"), []byte("& \"$PSScriptRoot\\codex.exe\" '-test.run=^TestAssistantCodexWSChild$' @args\n"), 0600); err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(bin, "inputs")
	t.Setenv("PATH", bin+";"+os.Getenv("PATH"))
	t.Setenv("PERSONA_NODE_RUNNER_HOST", "0")
	t.Setenv("PERSONA_TEST_WS_TRACE", trace)
	t.Setenv("CODEX_HOME", n.codexHome())
	probedLaunchers(t, map[string]string{"cx_ws_test": "codex"})
	n.configureCodex(proto.CodexConfig{LegacyHome: n.codexHome()})
	writeOfflineAssistantHeader(t, n.home, testThread, cwd, nil)
	n.state.put(testThread, sessionState{Launcher: "cx_ws_test", Cwd: cwd, OriginKnown: true})
	t.Cleanup(n.stopAllAssistants)
	execution := modelExecution{Model: "test-model", Fingerprint: "ws-model", OriginKnown: true}
	send := func(text string) int {
		t.Helper()
		id, err := n.assistantSend(t.Context(), testThread, cwd, "cx_ws_test", text, nil, "", "", execution)
		if err != nil || id != testThread {
			t.Fatalf("send %s: id %q, err %v", text, id, err)
		}
		p := codexTaskProcess(n, id)
		if p == nil {
			t.Fatal("lost process")
		}
		waitFor(t, "completed "+text, func() bool {
			p.mu.Lock()
			defer p.mu.Unlock()
			return !p.busy && p.reading.Load() == 0 && p.tasksEmptyLocked()
		})
		p.cx.mu.Lock()
		defer p.cx.mu.Unlock()
		if p.cx.ws.pid == 0 || p.cx.ws.pid == p.cmd.Process.Pid {
			t.Fatal("did not identify native app-server")
		}
		return p.cx.ws.pid
	}
	notices := func() int { hub.mu.Lock(); defer hub.mu.Unlock(); return len(hub.notices) }
	a := send("normal")
	if send("warn-first") != a || notices() != 0 {
		t.Fatal("ordinary turn restarted or first fallback notified")
	}
	t.Setenv("PERSONA_TEST_WS_REFUSE", "1")
	if send("retained") != a || notices() != 0 {
		t.Fatal("failed resume displaced the resident")
	}
	if _, err := os.Stat(trace + ".refused"); err != nil {
		t.Fatalf("the replacement did not attempt resume: %v", err)
	}
	t.Setenv("PERSONA_TEST_WS_REFUSE", "0")
	b := send("log-only")
	if b == a {
		t.Fatal("no new client after warning")
	}
	waitFor(t, "persistent fallback notice", func() bool { return notices() == 1 })
	c := send("warn-third")
	if c == b {
		t.Fatal("no new client after log-only fallback")
	}
	d := send("recovered")
	if d == c || send("warn-new") != d || notices() != 1 {
		t.Fatal("unexpected replacement or duplicate alert")
	}
	e := send("warn-again")
	if e == d {
		t.Fatal("no replacement during second incident")
	}
	waitFor(t, "new incident", func() bool { return notices() == 2 })
	if _, err := n.assistantSend(t.Context(), testThread, cwd, "cx_ws_test", "lost-ack", nil, "", "", execution); err == nil {
		t.Fatal("missing acknowledgement reported success")
	}
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for i, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 4 || fields[1] != testThread || fields[2] != "test-model" {
			t.Fatalf("identity or model changed: %q", line)
		}
		if pids := []int{a, a, a, b, c, d, d, e}; i < len(pids) && fields[0] != fmt.Sprint(pids[i]) {
			t.Fatalf("turn %d reached process %s, want %d", i, fields[0], pids[i])
		}
		got = append(got, fields[3])
	}
	if !slices.Equal(got, []string{"normal", "warn-first", "retained", "log-only", "warn-third", "recovered", "warn-new", "warn-again", "lost-ack"}) {
		t.Fatalf("input order: %v", got)
	}
	hub.mu.Lock()
	defer hub.mu.Unlock()
	for _, notice := range hub.notices {
		var msg map[string]string
		if json.Unmarshal(notice, &msg) != nil || msg["session_id"] != testThread || msg["body"] == "" {
			t.Fatalf("notice: %s", notice)
		}
	}
}
