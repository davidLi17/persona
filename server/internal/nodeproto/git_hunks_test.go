package nodeproto

import (
	"slices"
	"testing"
)

func TestGitHunksAnnouncedAndOptional(t *testing.T) {
	if !slices.Contains(Announced, GitHunks) || slices.Contains(Required, GitHunks) {
		t.Fatal("hunk support must be announced without requiring an old node to upgrade")
	}
}
