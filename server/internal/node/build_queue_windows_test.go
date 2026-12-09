package node

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsBuildQueueEnvironmentIsScopedAndCaseInsensitive(t *testing.T) {
	dir := t.TempDir()
	base := []string{"Path=C:\\tools", "EXAMPLE=kept"}
	out := withBuildQueueEnv(base, dir)
	bin := queueEnvValue(out, buildQueueBinEnv)
	if bin == "" || !strings.HasPrefix(queueEnvValue(out, "path"), bin+";") || queueEnvValue(out, "EXAMPLE") != "kept" {
		t.Fatal(out)
	}
	if base[0] != "Path=C:\\tools" || len(base) != 2 {
		t.Fatal("input environment mutated", base)
	}
	count := 0
	for _, kv := range out {
		key, _, _ := strings.Cut(kv, "=")
		if strings.EqualFold(key, "PATH") {
			count++
		}
	}
	if count != 1 {
		t.Fatal("duplicate Windows PATH", out)
	}
	exe, _ := os.Executable()
	current, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"go", "npm", "npx", "pnpm"} {
		info, err := os.Stat(filepath.Join(bin, tool+".exe"))
		if err != nil || !os.SameFile(info, current) {
			t.Fatalf("%s shim does not share executable storage: %v", tool, err)
		}
	}
	if after, err := ensureBuildQueue(dir); err != nil || after != bin {
		t.Fatal("non-idempotent installation", after, err)
	}
}

func TestWindowsBuildQueueAcrossVolumes(t *testing.T) {
	root := os.Getenv("PERSONA_TEST_QUEUE_OTHER_VOLUME")
	if root == "" {
		t.Skip("PERSONA_TEST_QUEUE_OTHER_VOLUME not set")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if strings.EqualFold(filepath.VolumeName(exe), filepath.VolumeName(root)) {
		t.Fatal("test needs another volume")
	}
	dir, err := os.MkdirTemp(root, "queue-cross-volume-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	bin, err := ensureBuildQueue(dir)
	if err != nil {
		t.Fatal(err)
	}
	carrier, err := os.Stat(filepath.Join(filepath.Dir(bin), "personad.exe"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"go", "npm", "npx", "pnpm"} {
		info, err := os.Stat(filepath.Join(bin, tool+".exe"))
		if err != nil || !os.SameFile(info, carrier) {
			t.Fatalf("%s does not share one cross-volume copy: %v", tool, err)
		}
	}
	t.Logf("four native aliases share one cross-volume carrier (%d bytes)", carrier.Size())
}

func TestWindowsAgentStartKeepsShellProfilePath(t *testing.T) {
	n := &Node{dir: t.TempDir()}
	line := n.agentStartCommand("Write-Output ('PROFILE_PATH=' + $env:PATH)", powerShellQuote, windowsPowerShellPane)
	if !strings.Contains(line, " + $env:PATH;") || !strings.Contains(line, "PERSONA_BUILD_QUEUE_BIN") {
		t.Fatalf("Agent start does not retain its PowerShell profile PATH: %s", line)
	}
	out, err := exec.Command("pwsh", "-NoProfile", "-Command", `$env:PATH='profile-only;'+$env:PATH; `+line).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "profile-only;") || !strings.Contains(string(out), filepath.Join(n.dir, "cache", "build-queue")) {
		t.Fatalf("Agent command lost the terminal profile PATH: %v", err)
	}
}
