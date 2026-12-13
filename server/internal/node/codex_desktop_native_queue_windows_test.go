package node

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
	"golang.org/x/sys/windows"
)

func TestCodexDesktopWindowsQueuePackage(t *testing.T) {
	app := filepath.Join(t.TempDir(), "OpenAI.Codex_26.1209.2770.0_x64__2p2nqsd0c76g0", "app")
	gui := filepath.Join(app, "ChatGPT.exe")
	cli := filepath.Join(app, "resources", "codex.exe")
	if !windowsQueuePair(gui, cli) || windowsQueuePair(cli, cli) || windowsQueuePair(gui, filepath.Join(t.TempDir(), "codex.exe")) || windowsQueuePair(filepath.Join(app, "pwsh.exe"), cli) {
		t.Fatal("queue must use the CLI of the running packaged GUI")
	}
}

func TestCodexDesktopWindowsQueueForeignWriter(t *testing.T) {
	noFakeCodexBus(t)
	src := codexSource{home: t.TempDir(), thread: newUUID()}
	dir := filepath.Join(src.home, "thread-writer-locks")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, src.thread+".lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{}); err != nil {
		t.Fatal(err)
	}
	openCodexThread = func(string) error { t.Fatal("opened a thread held by another process"); return nil }
	if !codexWriterLockHeldOS(src) || codexQueueDesktopWriter(t.Context(), "", src) || openCodexQueueThread(t.Context(), "codex.exe", src) == nil {
		t.Fatal("foreign lock treated as a desktop owner")
	}
}

func windowsQueueChat(t *testing.T) (*Node, codexSource, func()) {
	t.Helper()
	noFakeCodexBus(t)
	t.Setenv("CODEX_HOME", "")
	n := remoteTestNode(t)
	home := n.codexHome()
	path := writeAppRollout(t, home, appChat, t.TempDir(), time.Now())
	appendLines(t, path, event("task_started"))
	if err := os.WriteFile(filepath.Join(home, ".codex-global-state.json"), []byte("{\"projectless-thread-ids\":[\""+appChat+"\"]}"), 0600); err != nil {
		t.Fatal(err)
	}
	id := n.registerCodex(home, appChat, path)
	src, _ := n.codexSource(id)
	oldCLI, oldWriter := codexDesktopQueueCLI, codexQueueDesktopWriter
	t.Cleanup(func() { codexDesktopQueueCLI, codexQueueDesktopWriter = oldCLI, oldWriter })
	live := true
	oldRefresh := codexQueueDuringRefresh
	codexQueueDuringRefresh = func(h string) bool { return live && h == src.home }
	t.Cleanup(func() { codexQueueDuringRefresh = oldRefresh })
	codexDesktopQueueCLI = func(h string) string {
		if live && h == src.home {
			return "codex.exe"
		}
		return ""
	}
	codexQueueDesktopWriter = func(_ context.Context, _ string, s codexSource) bool { return s.thread == appChat }
	return n, src, func() { live = false }
}

func TestCodexDesktopWindowsQueueDuringTurnRefresh(t *testing.T) {
	n, src, exit := windowsQueueChat(t)
	if row := appChatRow(t, n); row.Status != proto.StatusWorking || !row.Capabilities.Send {
		t.Fatalf("before refresh: %+v", row)
	}
	// The transcript refresh holds the home's cache while the list reads the title.
	appendLines(t, src.path, event("task_complete"))
	n.codices.config.Homes = nil // Keep this pass on the registered thread, without starting another scan.
	cache := rolloutCacheFor(src.home)
	during := func() proto.Session {
		cache.mu.Lock()
		defer cache.mu.Unlock()
		pass := newCodexListPass()
		rows := n.codexSessionsIn(map[string]bool{}, pass)
		if len(rows) != 1 || !pass.unavailable[rows[0].SessionID] {
			t.Fatalf("missed refresh window: %d rows", len(rows))
		}
		return rows[0]
	}
	row := during()
	if c := row.Capabilities; c == nil || !c.Send || !c.Read || c.Interrupt || c.Model != nil || row.ReadOnlyReason != "" || row.SpaceKind != "codex_app" {
		t.Errorf("during refresh: status=%s caps=%+v space=%q", row.Status, c, row.SpaceKind)
	}
	if row := appChatRow(t, n); !row.Capabilities.Send || row.Status == proto.StatusWorking {
		t.Fatalf("after refresh: %+v", row)
	}
	exit()
	if during().Capabilities.Send {
		t.Fatal("restored stale send authority after App exit")
	}
}

func TestCodexDesktopWindowsQueueCapabilities(t *testing.T) {
	n, src, exit := windowsQueueChat(t)
	row := appChatRow(t, n)
	c := row.Capabilities
	if row.Status != proto.StatusWorking || c == nil || !c.Send || c.Interrupt || c.Model != nil || len(row.Efforts) > 0 || row.ReadOnlyReason != "" || codexDesktopBusAvailable(src.home) {
		t.Fatalf("queue-only row: %s caps=%+v efforts=%v reason=%q", row.Status, c, row.Efforts, row.ReadOnlyReason)
	}
	exit()
	if row := appChatRow(t, n); row.Capabilities.Send || row.ReadOnlyReason == "" || codexDesktopAvailable(src.home) {
		t.Fatal("still sendable after App exit")
	}
}

func TestCodexDesktopWindowsNativeQueue(t *testing.T) {
	for _, mode := range []string{"queue-add", "queue-pending", "queue-mismatch"} {
		t.Run(mode, func(t *testing.T) {
			noFakeCodexBus(t)
			cli, seen := windowsDesktopSeedCLI(t, mode)
			src := codexSource{home: t.TempDir(), thread: newUUID()}
			src.path, _ = appRollout(t, turnStarted)
			oldCLI, oldOpen := codexDesktopQueueCLI, openCodexQueueThread
			t.Cleanup(func() { codexDesktopQueueCLI, openCodexQueueThread = oldCLI, oldOpen })
			codexDesktopQueueCLI = func(string) string { return cli }
			openCodexQueueThread = func(_ context.Context, bin string, dst codexSource) error {
				if bin != cli || dst.thread != src.thread {
					t.Fatal("wrong desktop destination")
				}
				return nil
			}
			ctx, queued := withSendQueued(context.WithValue(t.Context(), sendTraceKey{}, "mobile-send"))
			err := (&Node{}).sendCodexDesktop(ctx, src, "hello", nil)
			want := mode != "queue-mismatch"
			if *queued != want || (err == nil) != want || maybeDelivered(err) != (mode == "queue-mismatch") {
				t.Fatalf("queued=%t err=%v", *queued, err)
			}
			record := readWindowsDesktopSeed(t, seen)
			adds := 0
			for _, call := range record.Calls {
				if call["method"] == "thread/queue/add" {
					adds++
					params := call["params"].(map[string]any)
					if params["clientUserMessageId"] != "mobile-send" || params["threadId"] != src.thread {
						t.Fatalf("wrong queue parameters: %v", params)
					}
				}
			}
			if (adds == 1) != (mode != "queue-pending") || adds > 1 {
				t.Fatalf("queue writes=%d", adds)
			}
		})
	}
}
