package assistant

import "testing"

func TestManagerWindowsPathIdentity(t *testing.T) {
	if got := stateDirOn(`c:/Users/Me`, `C:\State`, "assistant"); got != `C:\State\assistant` {
		t.Fatal(got)
	}
	if taskDirCacheKey("pc", `c:/Code/App/`) != taskDirCacheKey("pc", `C:\code\app`) || cleanScopePath(`c:/Code/App/`) != cleanScopePath(`C:\code\app`) {
		t.Fatal("cache/overlap identity differs by path spelling")
	}
	if !nodePathWithin(`c:\CODE\App`, `C:/code`) || nodePathWithin(`C:\Code2`, `C:/Code`) || nodePathWithin(`/tmp/a/b`, `/tmp/a\b`) {
		t.Fatal("directory containment lost component or Unix filename semantics")
	}
	if !dirsOverlap(`c:/Code/App`, `C:\CODE`) || !sameDir(`c:/Code/App/`, `C:\code\app`) || !underDir(`c:/Code/App`, `C:\CODE`) || underDir(`C:\Code`, `c:/code`) {
		t.Fatal("workspace mention/overlap comparisons missed Windows path aliases")
	}
	got, err := cleanAttachments([]string{`C:\Uploads\File.png`, `c:/uploads/FILE.png`})
	if err != nil || len(got) != 1 {
		t.Fatalf("attachment path aliases were not deduplicated: %v %v", got, err)
	}
}
