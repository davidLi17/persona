package voice

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestKeyCommandUsesPersonaPowerShellOnWindows(t *testing.T) {
	ps, err := exec.LookPath("pwsh.exe")
	if err != nil {
		t.Skip("PowerShell 7 is not installed")
	}
	ps, err = filepath.Abs(ps)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PERSONA_PWSH", ps)
	t.Setenv("HERDR_CONFIG_PATH", filepath.Join(t.TempDir(), "no-config.toml"))
	p := &Provider{ID: "fixture", KeyCommand: "Write-Output ('fixture-key:' + $env:PERSONA_PWSH)"}
	got, err := p.credential(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if want := "fixture-key:" + ps; got != want {
		t.Fatalf("PowerShell command output = %q, want %q", got, want)
	}
}
