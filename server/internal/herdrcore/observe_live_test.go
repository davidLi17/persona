//go:build hclive

package herdrcore

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/host"
)

// TestHerdrCoreLivePhoneProgram is a fixture process, launched only inside the
// owned core. It keeps painting while it waits for a submitted input line.
func TestHerdrCoreLivePhoneProgram(t *testing.T) {
	if os.Getenv("PERSONA_HC_PHONE_FIXTURE") != "1" {
		return
	}
	fmt.Print("\x1b]7501;state=blocked:app=claude-code\x1b\\")
	go func() {
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		fmt.Printf("\r\nINPUT:%s", line)
	}()
	for i := 0; i < 400; i++ {
		fmt.Printf("\x1b[2;1H\x1b[31mphone-live-%d\x1b[0m", i)
		time.Sleep(50 * time.Millisecond)
	}
}

func TestHerdrCoreLivePhoneObserve(t *testing.T) {
	bin := os.Getenv("HC_BIN")
	if bin == "" {
		t.Skip("set HC_BIN to test an owned instance")
	}
	dir := t.TempDir()
	session := fmt.Sprintf("persona-phone-%d", time.Now().UnixNano())
	t.Setenv("HC_SESSION", session)
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "config"))
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("HC_TERMINAL_ID", "")
	sock := filepath.Join(dir, "api.sock")
	if runtime.GOOS == "windows" {
		sock = pipeName(os.Getenv("USERNAME"), session)
	}
	t.Setenv("HC_SOCKET", sock)
	cmd := exec.Command(bin, "server", "start")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("start owned core: %v %s", err, out)
	}
	t.Cleanup(func() {
		if out, err := exec.Command(bin, "server", "stop").CombinedOutput(); err != nil {
			t.Errorf("stop owned core: %v %s", err, out)
		}
	})
	c := &Client{Socket: sock}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	t.Logf("owned core version=%s session=%s", c.Version(ctx), session)
	support := make(chan bool, 1)
	subDone := make(chan error, 1)
	go func() {
		subDone <- c.SubscribeWithObserverSupport(ctx, func(canObserve bool) { support <- canObserve }, nil)
	}()
	select {
	case canObserve := <-support:
		if !canObserve {
			t.Fatal("size notification feature missing")
		}
	case err := <-subDone:
		t.Fatalf("capability subscription failed: %v", err)
	case <-ctx.Done():
		t.Fatal("capability subscription did not start")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	term, err := c.Run(ctx, RunOpts{Argv: []string{exe, "-test.run=^TestHerdrCoreLivePhoneProgram$"}, Cwd: dir, Env: map[string]string{"PERSONA_HC_PHONE_FIXTURE": "1"}, NoParent: true})
	if err != nil {
		t.Fatal(err)
	}
	before, err := c.Get(ctx, term.Address)
	if err != nil {
		t.Fatal(err)
	}
	wctx, wcancel := context.WithCancel(ctx)
	frames := make(chan host.Frame, 100)
	done := make(chan error, 1)
	go func() {
		done <- c.Observe(wctx, term.Address, func(f host.Frame) {
			select {
			case frames <- f:
			case <-wctx.Done():
			}
		})
	}()
	defer wcancel()
	var first, last host.Frame
	for first.Seq == 0 || last.Seq <= first.Seq {
		select {
		case f := <-frames:
			b, _ := base64.StdEncoding.DecodeString(f.Data)
			if strings.Contains(string(b), "phone-live-") {
				if first.Seq == 0 {
					first = f
				}
				last = f
			}
		case err := <-done:
			t.Fatalf("stream ended: %v", err)
		case <-ctx.Done():
			t.Fatal("live update timed out")
		}
	}
	after, err := c.Get(ctx, term.Address)
	if err != nil {
		t.Fatal(err)
	}
	if before.Cols != after.Cols || before.Rows != after.Rows || last.Width != after.Cols || last.Height != after.Rows {
		t.Fatalf("observer changed size: before=%dx%d after=%dx%d frame=%dx%d", before.Cols, before.Rows, after.Cols, after.Rows, last.Width, last.Height)
	}
	t.Logf("live frames seq=%d..%d grid=%dx%d (unchanged)", first.Seq, last.Seq, last.Width, last.Height)
	colored, err := c.ReadANSI(ctx, term.Address)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(colored, "phone-live-") || (!strings.Contains(colored, "\x1b[31m") && !strings.Contains(colored, "\x1b[38;5;1m")) {
		t.Fatalf("colored read: %q", colored)
	}
	t.Log("colored read retained red SGR and live fixture text")
	plain, err := c.Read(ctx, term.Address, 0)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain, "INPUT:") {
		t.Fatal("passive viewer typed into fixture")
	}
	wcancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("idle observer did not cancel")
	}
	if err := c.Keys(ctx, term.Address, "你好"); !IsKind(err, "invalid_params") {
		t.Fatalf("arbitrary text key: %v", err)
	} // i18n-ignore
	t.Log("terminal.keys rejected arbitrary Unicode text with invalid_params")
	probe := func(observe bool) (net.Conn, uint32) {
		conn, err := c.dial(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		r := bufio.NewReader(conn)
		if err := writeRequest(conn, 1, "hello", map[string]any{"framed": true}); err != nil {
			t.Fatal(err)
		}
		if _, err := readLine(r, maxLine); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "terminal.attach", "params": map[string]any{"terminal": term.Address, "observe": observe, "resize_notifications": true, "history": 0, "cols": 47, "rows": 11}})
		if err := writeFrame(conn, wireFrame{data: b}); err != nil {
			t.Fatal(err)
		}
		f, err := readFrame(r)
		if err != nil {
			t.Fatal(err)
		}
		var resp response
		_ = json.Unmarshal(f.data, &resp)
		var out struct {
			Channel uint32 `json:"channel"`
		}
		if err := resp.decode(&out); err != nil {
			t.Fatal(err)
		}
		return conn, out.Channel
	}
	observer, ch := probe(true)
	if err := writeFrame(observer, wireFrame{ch, streamData, []byte("observer-input\r")}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	_ = observer.Close()
	plain, err = c.Read(ctx, term.Address, 0)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain, "INPUT:") {
		t.Fatal("observer input reached fixture")
	}
	t.Log("observe DATA input was ignored")
	active, ch := probe(false)
	after, err = c.Get(ctx, term.Address)
	if err != nil {
		t.Fatal(err)
	}
	if after.Cols != 47 || after.Rows != 11 {
		t.Fatalf("active attach grid=%dx%d", after.Cols, after.Rows)
	}
	if err := writeFrame(active, wireFrame{ch, streamData, []byte("active-draft")}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	plain, err = c.Read(ctx, term.Address, 0)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(plain, "INPUT:") {
		t.Fatal("raw DATA unexpectedly submitted")
	}
	if err := writeFrame(active, wireFrame{ch, streamData, []byte("\r")}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Second); ; {
		plain, err = c.Read(ctx, term.Address, 0)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(plain, "INPUT:active-draft") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("active input not received after Enter")
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = active.Close()
	t.Logf("active DATA can type without Enter, but attach changed grid %dx%d -> 47x11", before.Cols, before.Rows)
	if _, err := c.Kill(ctx, term.Address); err != nil {
		t.Fatal(err)
	}
}
