package node

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCheckpointRefPublicationSettlesFailedWrites(t *testing.T) {
	r := newReviewRepo(t, map[string]string{"a.txt": "one\n"})
	head := strings.TrimSpace(r.git("rev-parse", "HEAD"))
	ref := checkpointRefName("settle", 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	wroteThenFailed := func(ctx context.Context, dir string, env []string, args ...string) (string, error) {
		if ctx.Err() != nil {
			t.Fatal("caller cancellation reached publication")
		}
		out, err := gitWithEnv(ctx, dir, env, args...)
		if err == nil && args[0] == "update-ref" {
			return out, errors.New("stopped after commit")
		}
		return out, err
	}
	if keep, err := createCheckpointRef(ctx, wroteThenFailed, r.dir, ref, head, time.Second*10); !keep || err != nil {
		t.Fatalf("written ref: keep=%v err=%v", keep, err)
	}
	if got := strings.TrimSpace(r.git("rev-parse", ref)); got != head {
		t.Fatalf("ref=%s want %s", got, head)
	}
	for _, tc := range []struct {
		name            string
		readFails, keep bool
	}{
		{"absent", false, false},
		{"unreadable", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			failed := func(_ context.Context, _ string, _ []string, args ...string) (string, error) {
				if args[0] == "update-ref" || tc.readFails {
					return "", errors.New("git failed")
				}
				return "", nil
			}
			if keep, err := createCheckpointRef(context.Background(), failed, r.dir, ref, head, time.Second); keep != tc.keep || err == nil {
				t.Fatalf("keep=%v err=%v want keep=%v and error", keep, err, tc.keep)
			}
		})
	}
}

func TestCheckpointRepairsOnlyMissingCheckpointRefsOnce(t *testing.T) {
	r := newReviewRepo(t, map[string]string{"a.txt": "one\n"})
	common := strings.TrimSpace(r.git("rev-parse", "--absolute-git-dir"))
	missing := strings.Repeat("1", 40)
	writeRef := func(ref string) {
		t.Helper()
		path := filepath.Join(common, filepath.FromSlash(ref))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(missing+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	broken := checkpointRefName("broken", 1)
	valid := checkpointRefName("valid", 1)
	r.git("update-ref", valid, "HEAD")
	writeRef(broken)
	writeRef("refs/persona/base/other")
	packed := checkpointRefName("packed", 1)
	if err := os.WriteFile(filepath.Join(common, "packed-refs"), []byte(missing+" "+packed+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dropBrokenCheckpointRefsOnce(context.Background(), gitWithEnv, gitWithEnvInput, r.dir, common, t.Logf)
	refs := r.git("for-each-ref", "--format=%(refname)", "refs/persona/")
	if strings.Contains(refs, broken) || strings.Contains(refs, packed) || !strings.Contains(refs, valid) || !strings.Contains(refs, "refs/persona/base/other") {
		t.Fatalf("remaining refs: %s", refs)
	}
	writeRef(broken)
	dropBrokenCheckpointRefsOnce(context.Background(), gitWithEnv, gitWithEnvInput, r.dir, common, t.Logf)
	if _, err := os.Stat(filepath.Join(common, filepath.FromSlash(broken))); err != nil {
		t.Fatal("once-only repair ran twice:", err)
	}
}
