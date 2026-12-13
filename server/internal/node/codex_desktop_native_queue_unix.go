//go:build !windows

package node

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// A bundle on disk alone cannot confirm a running queue consumer during a scan gap.
func codexQueueDuringRefresh(string) bool { return false }

var codexDesktopQueueCLI = func(home string) string {
	if home == "" {
		return ""
	}
	userHome, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	defaultHome := canonicalCodexHome(filepath.Join(userHome, ".codex"), userHome)
	// A bundle can open the default profile. A different profile needs a live desktop route of its own.
	live := false
	if canonicalCodexHome(home, userHome) != defaultHome {
		live = codexDesktopQueueProfileLive(home, defaultHome, userHome)
		if !live {
			return ""
		}
	}
	ctx := context.Background()
	for _, cli := range bundledCodexCLIs() {
		if _, err := codexQueueHelp(ctx, cli, home); err == nil {
			return cli
		}
	}
	if !live && !codexDesktopQueueProfileLive(home, defaultHome, userHome) {
		return ""
	}
	// A PATH CLI cannot open the desktop app. Use it only with a live route for this home.
	if cli := agentExecutableOnDisk("codex"); cli != "" {
		if _, err := codexQueueHelp(ctx, cli, home); err == nil {
			return cli
		}
	}
	return ""
}

func codexDesktopQueueProfileLive(home, defaultHome, userHome string) bool {
	if codexDesktopBusAvailable(home) {
		return true
	}
	target := canonicalCodexHome(home, userHome)
	for _, p := range scanCodexProcesses() {
		if p.desktop && canonicalCodexHome(firstNonEmpty(p.home, defaultHome), userHome) == target && codexQueueDesktopProcess(p.pid, "") {
			return true
		}
	}
	return false
}

// A bundled app-server launched by Persona is not a desktop owner. Verify the GUI process or its ancestry.
func codexQueueDesktopProcess(pid int, app string) bool {
	for pid > 1 && pid != os.Getpid() {
		path, err := processExecPath(pid)
		if err != nil {
			return false
		}
		if runtime.GOOS == "darwin" {
			bundle := codexQueueApp(path)
			if (app == "" || app == bundle) && (filepath.Base(bundle) == "Codex.app" || filepath.Base(bundle) == "ChatGPT.app") &&
				(path == filepath.Join(bundle, "Contents/MacOS/ChatGPT") || path == filepath.Join(bundle, "Contents/MacOS/Codex")) {
				return true
			}
		} else if codexDesktopAppGUI(path) {
			return true
		}
		parent, err := parentPID(pid)
		if err != nil || parent == pid {
			return false
		}
		pid = parent
	}
	return false
}

var codexQueueDesktopWriter = func(ctx context.Context, app string, src codexSource) bool {
	if !rolloutUUID(src.thread) || !codexWriterLockHeldOS(src) {
		return false
	}
	lock := filepath.Join(src.home, "thread-writer-locks", src.thread+".lock")
	lsof := "lsof"
	if runtime.GOOS == "darwin" {
		lsof = "/usr/sbin/lsof"
	}
	probe, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	out, _ := exec.CommandContext(probe, lsof, "-nP", "-t", "--", lock).Output()
	for _, field := range strings.Fields(string(out)) {
		pid, _ := strconv.Atoi(field)
		if codexQueueDesktopProcess(pid, app) {
			return true
		}
	}
	return false
}

func codexQueueCanOpen(cli, home string) bool {
	userHome, err := os.UserHomeDir()
	return runtime.GOOS == "darwin" && codexQueueApp(cli) != "" && err == nil &&
		canonicalCodexHome(home, userHome) == canonicalCodexHome(filepath.Join(userHome, ".codex"), userHome)
}

// Target the same bundle as the sender CLI even when a second app handles codex:// links.
var openCodexQueueThread = func(ctx context.Context, cli string, src codexSource) error {
	// A loaded thread already has an owner to drain the queue. Only open a window
	// when necessary, so a phone send to another loaded chat leaves the Mac's focus alone.
	if codexQueueLegacyOwner(ctx, "", src) {
		return nil
	}
	if !codexQueueCanOpen(cli, src.home) {
		return errors.New("no desktop owner for this Codex thread")
	}
	return exec.CommandContext(ctx, "/usr/bin/open", "-a", codexQueueApp(cli), "codex://threads/"+src.thread).Run()
}
