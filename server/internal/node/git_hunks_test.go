package node

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nwverse/persona/server/internal/osproc"
)

func TestGitHunkDispatchAndRepoPaths(t *testing.T) {
	f := newPullFixture(t)
	ctx := context.Background()
	putFile(t, f.local, "app.txt", "changed\n")
	patch := "--- a/app.txt\n+++ b/app.txt\n@@ -1 +1 @@\n-first\n+changed\n"
	for _, op := range []string{"stage", "unstage", "discard"} {
		raw, _ := json.Marshal(map[string]any{"cwd": f.local, "paths": []string{"app.txt"}, "patch": patch, "unstage": op == "unstage", "discard": op == "discard"})
		if _, err := f.node.gitWrite(ctx, methodGitStage, raw); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		cached := runPullGit(t, f.local, "diff", "--cached")
		if (op == "stage") != strings.Contains(cached, "+changed") {
			t.Fatalf("%s: index %q", op, cached)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(f.local, "app.txt")); string(data) != "first\n" {
		t.Fatalf("discard: %q", data)
	}
	for _, path := range []string{"../outside.txt", filepath.Join(filepath.Dir(f.local), "outside.txt")} {
		unsafe := strings.ReplaceAll(patch, "app.txt", path)
		if _, err := f.node.gitStageHunk(ctx, f.local, []string{path}, unsafe, false, true); err == nil {
			t.Fatalf("accepted outside path %q", path)
		}
	}
	if _, err := f.node.gitStageHunk(ctx, f.local, []string{"app.txt"}, "", false, true); err == nil {
		t.Fatal("discard without patch staged an entire file")
	}
}

func TestPrivateFilePlatformMode(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "key")
	if err := os.WriteFile(file, []byte(strings.Repeat("k", 32)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(file, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := readModelSettingsKey(file)
	if (err != nil) != osproc.PosixFileMode {
		t.Fatalf("mode check on this platform: %v", err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	err = privateDir(dir)
	if (err != nil) != osproc.PosixFileMode {
		t.Fatalf("private directory mode check: %v", err)
	}
}
