package node

import (
	"path/filepath"
	"testing"
)

func TestWindowsOnboardingShellConfigDirPreservesPath(t *testing.T) {
	// Only synthetic, absent configuration paths are inspected. The fixed read
	// uses normal loginShell startup, without invoking Claude or reading its auth.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CODE_CUSTOM_OAUTH_URL", "")
	profile := filepath.Join(t.TempDir(), "absent 'quoted' $literal %RAW% 中文 ")
	t.Setenv("CLAUDE_CONFIG_DIR", profile)
	if got := shellClaudeConfigDir(t.Context()); got != profile {
		t.Fatalf("shell profile bytes changed: got %q, want %q", got, profile)
	}
	n := &Node{}
	if got, want := n.claudeOnboardingConfig(t.Context()), filepath.Join(profile, ".claude.json"); got != want {
		t.Fatalf("onboarding selected %q, want %q", got, want)
	}
}
