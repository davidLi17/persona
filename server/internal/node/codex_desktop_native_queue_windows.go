//go:build windows

package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Check the package identity before executing a path obtained from the process list.
var queuePackageFamily = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetPackageFamilyName")

func windowsQueuePackage(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var name [128]uint16
	size := uint32(len(name))
	result, _, _ := queuePackageFamily.Call(uintptr(h), uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&name[0])))
	return result == 0 && windows.UTF16ToString(name[:]) == "OpenAI.Codex_2p2nqsd0c76g0"
}

// Use the running packaged server, never another installed version or a PATH CLI.
// A standalone invocation of the very same binary cannot drain the App's queue.
func windowsQueueServer(pid int) string {
	var mine, other uint32
	if windows.ProcessIdToSessionId(uint32(os.Getpid()), &mine) != nil ||
		windows.ProcessIdToSessionId(uint32(pid), &other) != nil || mine != other {
		return ""
	}
	cli, err := processExecPath(pid)
	if err != nil {
		return ""
	}
	parent, err := parentPID(pid)
	if err != nil {
		return ""
	}
	gui, err := processExecPath(parent)
	if err != nil || !windowsQueuePair(gui, cli) || !windowsQueuePackage(parent) {
		return ""
	}
	return cli
}

func windowsQueuePair(gui, cli string) bool {
	app := filepath.Dir(gui)
	pkg := strings.ToLower(filepath.Base(filepath.Dir(app)))
	return strings.EqualFold(filepath.Base(app), "app") &&
		strings.HasPrefix(pkg, "openai.codex_") && strings.HasSuffix(pkg, "__2p2nqsd0c76g0") &&
		(strings.EqualFold(filepath.Base(gui), "ChatGPT.exe") || strings.EqualFold(filepath.Base(gui), "Codex.exe")) &&
		strings.EqualFold(cli, filepath.Join(app, "resources", "codex.exe"))
}

// Remember which server passed the queue probe for the default profile. A list
// that timed out reading history must not touch the same directory again.
type windowsQueueOwner struct {
	home, cli string
	pid       int
}

var defaultQueueOwner atomic.Pointer[windowsQueueOwner]

var codexQueueDuringRefresh = func(home string) bool {
	owner := defaultQueueOwner.Load()
	return owner != nil && strings.EqualFold(home, owner.home) &&
		strings.EqualFold(windowsQueueServer(owner.pid), owner.cli) && codexLinkRegistered()
}

var codexDesktopQueueCLI = func(home string) string {
	if home == "" || !codexGlobalStateExists(home) {
		return ""
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	target := canonicalCodexHome(home, user)
	if target == "" {
		return ""
	}
	defaultHome := filepath.Join(user, ".codex")
	for _, p := range scanCodexProcesses() {
		if !p.desktop || p.endpoint != "stdio://" {
			continue
		}
		if !strings.EqualFold(canonicalCodexHome(firstNonEmpty(p.home, defaultHome), user), target) {
			continue
		}
		if cli := windowsQueueServer(p.pid); cli != "" {
			if _, err := codexQueueHelp(context.Background(), cli, home); err == nil {
				if strings.EqualFold(target, canonicalCodexHome(defaultHome, user)) {
					defaultQueueOwner.Store(&windowsQueueOwner{home: home, cli: cli, pid: p.pid})
				}
				return cli
			}
		}
	}
	return ""
}

// The system protocol opens the default profile. Other profiles need an existing App writer.
func codexQueueCanOpen(cli, home string) bool {
	user, err := os.UserHomeDir()
	return cli != "" && err == nil &&
		strings.EqualFold(canonicalCodexHome(home, user), canonicalCodexHome(filepath.Join(user, ".codex"), user)) &&
		codexLinkRegistered()
}

// FileProcessIdsUsingFileInformation returns a ULONG count followed by aligned ULONG_PTRs.
// Only query a held lock, and verify the process belongs to the running App.
func windowsQueueLockServer(src codexSource) string {
	f, err := os.Open(filepath.Join(src.home, "thread-writer-locks", src.thread+".lock"))
	if err != nil {
		return ""
	}
	defer f.Close()
	const fileProcessIdsUsingFileInformation = 47
	var info struct {
		Count uint32
		PIDs  [16]uintptr
	}
	var status windows.IO_STATUS_BLOCK
	err = windows.NtQueryInformationFile(windows.Handle(f.Fd()), &status, (*byte)(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)), fileProcessIdsUsingFileInformation)
	if err != nil || info.Count > uint32(len(info.PIDs)) {
		return ""
	}
	for _, pid := range info.PIDs[:info.Count] {
		if cli := windowsQueueServer(int(pid)); cli != "" {
			return cli
		}
	}
	return ""
}

var codexQueueDesktopWriter = func(ctx context.Context, _ string, src codexSource) bool {
	return ctx.Err() == nil && rolloutUUID(src.thread) && codexWriterLockHeldOS(src) && windowsQueueLockServer(src) != ""
}

var openCodexQueueThread = func(ctx context.Context, cli string, src codexSource) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !rolloutUUID(src.thread) {
		return errors.New("invalid Codex desktop thread ID")
	}
	if codexWriterLockHeldOS(src) {
		if strings.EqualFold(windowsQueueLockServer(src), cli) && cli != "" {
			return nil
		}
		return errors.New("the Codex app does not own this thread's writer lock")
	}
	if !codexQueueCanOpen(cli, src.home) {
		return errors.New("no desktop owner for this Codex thread")
	}
	return openCodexThread(src.thread)
}
