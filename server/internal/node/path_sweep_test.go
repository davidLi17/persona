package node

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nwverse/persona/server/internal/assistantskills"
)

func TestNodeDirectoryComparisonsWindows(t *testing.T) {
	for _, pair := range [][2]string{{`c:/Code/./App`, `C:\code`}, {`C:\App`, `c:/`}, {`//Server/Share/App`, `\\server\share`}} {
		if !within(pair[0], pair[1]) || !pathWithin(pair[0], pair[1]) {
			t.Fatalf("directory containment missed %q under %q", pair[0], pair[1])
		}
	}
	if within(`C:\code2`, `c:/code`) || pathWithin(`D:\code`, `C:\`) {
		t.Fatal("unrelated directory matched")
	}
	if got := homeRelative(`c:/Users/ME/Code`, `C:\Users\me`); got != "~/Code" {
		t.Fatal(got)
	}
	if !workspaceStillListed([]string{"worktree c:/Work/App/"}, `C:\work\app`) {
		t.Fatal("missing worktree registration did not match Git's spelling")
	}
	if runtime.GOOS == "windows" {
		p := t.TempDir()
		if !workspaceSamePath(p, filepath.ToSlash(p)) {
			t.Fatal("existing checkout did not match Git's spelling")
		}
	}
}

func TestWindowsFileOperationsRejectSelf(t *testing.T) {
	n, home := writeNode(t)
	makeFile(t, filepath.Join(home, "project", "sub", "file.txt"), "content")
	src := filepath.Join(home, "project")
	dest := filepath.ToSlash(filepath.Join(src, "sub"))
	for _, method := range []string{"file.move", "file.copy"} {
		call := editCall
		if method == "file.copy" {
			call = makeCall
		}
		_, err := call(t, n, method, map[string]any{"paths": []string{src}, "dir": dest})
		if err == nil || !strings.Contains(err.Error(), "into itself") {
			t.Fatalf("%s nested destination: %v", method, err)
		}
	}
}

func TestSkillCatalogWindowsSpellings(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("exercises the native Windows filesystem")
	}
	managed, _ := fakeClaudeManagedSettings(t)
	writeFile(t, managed, `{"hooks":{}}`)
	n := codexTestNode(t)
	cwd, profile := t.TempDir(), t.TempDir()
	writeFile(t, filepath.Join(profile, "skills", "example", "SKILL.md"), "---\nname: example\ndescription: Example\n---\n")
	in := skillCatalogRequest{Owner: "manager", Machine: "pc", Cwd: cwd, Launcher: "claude", ConfigDir: profile}
	before, err := n.skillCatalog(context.Background(), in)
	find := func(entries []assistantskills.Entry) assistantskills.Entry {
		for _, e := range entries {
			if e.Name == "example" && e.Source == "user" {
				return e
			}
		}
		return assistantskills.Entry{}
	}
	selected := find(before.Skills)
	if err != nil || selected.ID == "" {
		t.Fatalf("test skill missing from catalog: %v", err)
	}
	in.Cwd = strings.ToUpper(filepath.ToSlash(cwd)) + "/./"
	in.ConfigDir = strings.ToUpper(filepath.ToSlash(profile))
	after, err := n.skillCatalog(context.Background(), in)
	if err != nil || selected.ID != find(after.Skills).ID {
		t.Fatalf("selection changed with the directory spelling: %v", err)
	}
	text := `<persona-context kind="skill" title="example" ref="` + selected.ID + `">example</persona-context>`
	if _, err := assistantskills.Resolve(text, after.Skills); err != nil {
		t.Fatal(err)
	}
}
