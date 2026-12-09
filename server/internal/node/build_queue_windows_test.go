package node

import (
	"os"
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
