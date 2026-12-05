package node

import (
	"path/filepath"
	"testing"

	"github.com/nwverse/persona/server/internal/proto"
)

func TestPowerShellLegacyProfileEmptyEnvUsesDefault(t *testing.T) {
	// A managed in-memory fixture bypasses user launcher/profile discovery.
	// The trusted NoProfile shell command reads only this explicitly empty variable.
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	n := &Node{home: t.TempDir(), dir: t.TempDir()}
	n.setManaged([]proto.ManagedLauncher{{Name: "profile-fixture", BaseURL: "https://example.invalid", Model: "fixture"}})
	got, err := n.assistantProfileSelection(t.Context(), "", "profile-fixture", "legacy", false)
	if err != nil || got != "default" {
		t.Fatalf("legacy selection = %q, %v; want default", got, err)
	}
	profile := filepath.Join(t.TempDir(), "profile with trailing space ")
	t.Setenv("CLAUDE_CONFIG_DIR", profile)
	got, err = n.assistantProfileSelection(t.Context(), "", "profile-fixture", "legacy", false)
	if err != nil || got != profile {
		t.Fatalf("profile bytes changed: %q, %v; want %q", got, err, profile)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "relative-profile")
	if _, err := n.assistantProfileSelection(t.Context(), "", "profile-fixture", "legacy", false); err == nil {
		t.Fatal("relative config_dir was accepted")
	}
}
