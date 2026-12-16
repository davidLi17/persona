package node

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/nwverse/persona/server/internal/chatsearch"
)

func TestFileMayMatchPlainZstAndCancel(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "chat.jsonl")
	content := "{\"text\":\"nothing relevant here\"}\n{\"text\":\"fix RELAY_RETRY_BUDGET now\"}\n"
	if err := os.WriteFile(plain, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	zstPath := filepath.Join(dir, "chat.jsonl.zst")
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(zstPath, enc.EncodeAll([]byte(content), nil), 0o600); err != nil {
		t.Fatal(err)
	}
	enc.Close()

	hit := newSearchPrefilter(chatsearch.Words("relay_retry_budget"))
	miss := newSearchPrefilter(chatsearch.Words("zzzzabsenttoken"))
	ctx := context.Background()
	for _, p := range []string{plain, zstPath} {
		if !searchFileMayMatch(ctx, p, hit) {
			t.Fatalf("FileMayMatch(%s, hit) = false, want true", p)
		}
		if searchFileMayMatch(ctx, p, miss) {
			t.Fatalf("FileMayMatch(%s, miss) = true, want false", p)
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if searchFileMayMatch(canceled, plain, hit) {
		t.Fatal("FileMayMatch with cancelled context should return false")
	}
	if !searchFileMayMatch(ctx, filepath.Join(dir, "missing.jsonl"), miss) {
		t.Fatal("FileMayMatch on unreadable file must return true so caller reports the read error")
	}
}
