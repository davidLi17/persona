package node

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nwverse/persona/server/internal/herdr"
)

// Windows launchers use PowerShell and Go native argument quoting.
func msysCmdLine(*exec.Cmd) {}

// loginShellProgram selects the same verified PowerShell 7 installation used by
// Windows launcher, model and terminal paths. Explicit invalid configuration fails.
func loginShellProgram() string                            { path, _ := windowsPowerShell(); return path }
func windowsLoginShell() (string, error)                   { return windowsPowerShell() }
func checkedClassicPowerShell(path string) (string, error) { return checkedPowerShell(path) }

func codexStartShellProgram() string { return loginShellProgram() }

// shellFlag is the command mode for a PowerShell script. Profiles remain enabled.
func shellFlag(string) string { return "-Command" }

// PERSONA_PWSH is an explicit executable override. Herdr's configured PowerShell
// comes next so service and interactive launches use the same installation.
func windowsPowerShell() (string, error) {
	if configured := os.Getenv("PERSONA_PWSH"); configured != "" {
		return checkedPowerShell(configured)
	}
	home, _ := os.UserHomeDir()
	if configured := herdr.TerminalDefaultShell(home); windowsShellName(configured) == "pwsh" {
		return checkedPowerShell(configured)
	}
	if path, err := exec.LookPath("pwsh.exe"); err == nil {
		return checkedPowerShell(path)
	}
	for _, base := range []string{os.Getenv("ProgramW6432"), os.Getenv("ProgramFiles"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft")} {
		if base == "" || !filepath.IsAbs(base) {
			continue
		}
		path := filepath.Join(base, "PowerShell", "7", "pwsh.exe")
		if _, err := os.Stat(path); err == nil {
			return checkedPowerShell(path)
		}
	}
	return "", fmt.Errorf("PowerShell 7 (pwsh.exe) is required on Windows; install it or set PERSONA_PWSH to its executable")
}

var powerShellVersions sync.Map

func checkedPowerShell(path string) (string, error) {
	if windowsShellName(path) != "pwsh" {
		return "", fmt.Errorf("PERSONA_PWSH must name PowerShell 7's pwsh.exe")
	}
	resolved, err := exec.LookPath(path)
	if err != nil {
		return "", fmt.Errorf("PowerShell 7 executable is unavailable: %w", err)
	}
	st, err := os.Stat(resolved)
	if err != nil || st.IsDir() {
		return "", fmt.Errorf("PowerShell 7 executable is unavailable: %s", resolved)
	}
	key := fmt.Sprintf("%s:%d:%d", strings.ToLower(resolved), st.Size(), st.ModTime().UnixNano())
	if _, ok := powerShellVersions.Load(key); !ok {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, resolved, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", "if ($PSVersionTable.PSVersion.Major -lt 7) { exit 1 }")
		if err := cmd.Run(); err != nil {
			return "", fmt.Errorf("PowerShell 7 verification failed: %w", err)
		}
		powerShellVersions.Store(key, true)
	}
	return resolved, nil
}
