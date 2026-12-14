package node

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestPowerShellProbeStubsShadowAgentOnPath(t *testing.T) {
	ps := powerShell7ForTest(t)
	bin := t.TempDir()
	for _, name := range []string{"claude", "codex", "traex", "agy", "omp"} {
		if err := os.WriteFile(filepath.Join(bin, name+".cmd"), []byte("@echo off\r\nexit /b 9\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, name := range []string{"claude", "codex", "traex", "agy", "omp"} {
		t.Run(name, func(t *testing.T) {
			out, err := exec.Command(ps, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", probeScript(name, "--version", "a b")).Output()
			if err != nil {
				t.Fatalf("probe: %v", err)
			}
			p, ok := parseProbe(string(out))
			if !ok || p.Agent != name || p.File != "" || len(p.Args) != 2 || p.Args[0] != "--version" || p.Args[1] != "a b" {
				t.Fatalf("agent=%q file=%q args=%q found=%v; want agent %s and literal arguments", p.Agent, p.File, p.Args, ok, name)
			}
		})
	}
}

func TestPowerShellProbeKeepsNonAgentFile(t *testing.T) {
	ps := powerShell7ForTest(t)
	bin := t.TempDir()
	path := filepath.Join(bin, "custom-launcher.cmd")
	if err := os.WriteFile(path, []byte("@echo off\r\nexit /b 9\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := exec.Command(ps, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", probeScript("custom-launcher", "--version")).Output()
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	p, ok := parseProbe(string(out))
	if ok || p.File != path || p.Agent != "" {
		t.Fatalf("agent=%q file=%q found=%v; want the original file %q", p.Agent, p.File, ok, path)
	}
}
