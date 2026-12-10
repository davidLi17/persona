package assistantskills

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/nwverse/persona/server/internal/osproc"
	"golang.org/x/sys/windows"
)

func linkSkillDir(target, link string) error {
	err := os.Symlink(target, link)
	if !errors.Is(err, windows.ERROR_PRIVILEGE_NOT_HELD) {
		return err
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(link), target)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	cmd := exec.Command("pwsh", "-NoProfile", "-NonInteractive", "-Command",
		`$ErrorActionPreference='Stop'; New-Item -ItemType Junction -Path `+quote(link)+` -Target `+quote(target)+` | Out-Null`)
	cmd.SysProcAttr = osproc.HiddenGroupAttr()
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("link skill directory: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
