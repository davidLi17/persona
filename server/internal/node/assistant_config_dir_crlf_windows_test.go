package node

import (
	"path/filepath"
	"testing"

	"github.com/nwverse/persona/server/internal/proto"
)

func TestPowerShellLegacyProfileEmptyEnvUsesDefault(t *testing.T) {
	// The in-memory managed fixture skips Claude launcher/auth discovery.
	// The fixed command reads the overridden variable through normal loginShell startup.
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	n := &Node{home: t.TempDir(), dir: t.TempDir()}
	n.setManaged([]proto.ManagedLauncher{{Name: "profile-fixture", BaseURL: "https://example.invalid", Model: "fixture"}})
	got, err := n.assistantProfileSelection(t.Context(), "", "profile-fixture", "legacy", false)
	if err != nil || got != "default" {
		t.Fatalf("legacy selection = %q, %v; want default", got, err)
	}
	if dir, ok := loginShellConfigDir(t.Context()); !ok || dir != "" {
		t.Fatalf("empty login-shell profile = %q, %v", dir, ok)
	}
	profile := filepath.Join(t.TempDir(), "profile 'quoted' $literal %RAW% 中文 ")
	t.Setenv("CLAUDE_CONFIG_DIR", profile)
	got, err = n.assistantProfileSelection(t.Context(), "", "profile-fixture", "legacy", false)
	if err != nil || got != profile {
		t.Fatalf("profile bytes changed: %q, %v; want %q", got, err, profile)
	}
	if dir, ok := loginShellConfigDir(t.Context()); !ok || dir != profile {
		t.Fatalf("login-shell profile bytes changed: %q, %v; want %q", dir, ok, profile)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "relative-profile")
	if _, err := n.assistantProfileSelection(t.Context(), "", "profile-fixture", "legacy", false); err == nil {
		t.Fatal("relative config_dir was accepted")
	}
}

func TestWindowsConfigDirProtocolNoise(t *testing.T) {
	marker := "__PERSONA_LEGACY_PROFILE__"
	for name, prefix := range map[string]string{
		"crlf": "", "bom": "\ufeff", "ansi": "\x1b[32m",
		"bom_ansi": "\ufeff\x1b[0m", "ansi_bom": "\x1b[1;32m\ufeff",
	} {
		t.Run(name, func(t *testing.T) {
			for _, value := range []string{"", `C:\profile 'quoted' $literal %RAW% 中文 `, `$env:USERPROFILE\profile`, `"C:\quoted"`, "C:\\data\\\ufeff\x1b[0m\r"} {
				got, ok := configDirProtocolValue(prefix+marker+value+"\r", marker)
				if !ok || got != value {
					t.Fatalf("protocol changed value bytes: %q, %v; want %q", got, ok, value)
				}
			}
			if _, ok := configDirProtocolValue("unframed text "+prefix+marker+"default", marker); ok {
				t.Fatal("unrelated text was accepted as a protocol prefix")
			}
		})
	}
}

func TestWindowsLauncherProbeProtocolNoise(t *testing.T) {
	value := "C:\\profile 'quoted' $literal %RAW% 中文 \ufeff\x1b[0m "
	for name, prefix := range map[string]string{
		"crlf": "", "bom": "\ufeff", "ansi": "\x1b[32m",
		"bom_ansi": "\ufeff\x1b[0m", "ansi_bom": "\x1b[1;32m\ufeff",
	} {
		t.Run(name, func(t *testing.T) {
			out := prefix + probeMarker + " base KEEP=old\x00\r\n" +
				prefix + probeMarker + " agent claude\r\n" +
				prefix + probeMarker + " env KEEP=new\x00CLAUDE_CONFIG_DIR=" + value + "\x00\r\n"
			p, ok := parseProbe(out)
			if !ok || p.Agent != "claude" || p.Env["CLAUDE_CONFIG_DIR"] != value || p.Env["KEEP"] != "new" {
				t.Fatal("probe framing changed the NUL payload or configuration value")
			}
		})
	}
}
