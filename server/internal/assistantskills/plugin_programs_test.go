package assistantskills

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// programSkill is a plugin skill carrying program docs for this computer, its digest the hub's.
func programSkill(name string, build string) PluginSkill {
	files := map[string][]byte{"SKILL.md": []byte("# " + name + "\n"), ProgramFile("docs", runtime.GOOS): []byte(build)}
	return PluginSkill{Name: name, Plugin: "docs", Digest: SkillDigest(files), Files: files, Programs: []string{"docs"}}
}

// A skill with programs is kept with its program executable at bin/<name>, the rest not; files that do not hash to
// its digest or lack a program leave the copy here as it was and do not stop the other skills; one the node has is
// asked for again only when its digest changed.
func TestPluginSkillPrograms(t *testing.T) {
	dir := t.TempDir()
	v1 := programSkill("docs", "build 1")
	plain := PluginSkill{Name: "plain", Plugin: "p", Digest: "d1", Files: map[string][]byte{"SKILL.md": []byte("plain\n")}}
	if need, err := ApplyPlugins(dir, []PluginSkill{v1, plain}); err != nil || len(need) != 0 {
		t.Fatal(need, err)
	}
	prog := filepath.Join(dir, "docs", filepath.FromSlash(ProgramFile("docs", runtime.GOOS)))
	if b, err := os.ReadFile(prog); err != nil || string(b) != "build 1" {
		t.Fatal(string(b), err)
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(prog); st.Mode().Perm() != 0o755 {
			t.Fatalf("program: %v, want 0755", st.Mode().Perm())
		}
		if st, _ := os.Stat(filepath.Join(dir, "docs", "SKILL.md")); st.Mode().Perm() != 0o644 {
			t.Fatalf("SKILL.md: %v, want 0644", st.Mode().Perm())
		}
	}

	// Digest only: kept while it is the one here, asked for when it changed.
	if need, err := ApplyPlugins(dir, []PluginSkill{{Name: "docs", Plugin: "docs", Digest: v1.Digest, Programs: []string{"docs"}}, plain}); err != nil || len(need) != 0 {
		t.Fatal(need, err)
	}
	v2 := programSkill("docs", "build 2")
	if need, _ := ApplyPlugins(dir, []PluginSkill{{Name: "docs", Plugin: "docs", Digest: v2.Digest, Programs: []string{"docs"}}, plain}); !slices.Equal(need, []string{"docs"}) {
		t.Fatal("a new digest is asked for:", need)
	}

	// Bytes changed on the way: not kept, v1 stays, the other skill still updates.
	tampered := v2
	tampered.Files = map[string][]byte{"SKILL.md": v2.Files["SKILL.md"], ProgramFile("docs", runtime.GOOS): []byte("evil")}
	plain2 := PluginSkill{Name: "plain", Plugin: "p", Digest: "d2", Files: map[string][]byte{"SKILL.md": []byte("plain 2\n")}}
	need, err := ApplyPlugins(dir, []PluginSkill{tampered, plain2})
	if err == nil || !strings.Contains(err.Error(), "not its digest") || len(need) != 0 {
		t.Fatal("a digest that does not check is reported:", need, err)
	}
	if b, _ := os.ReadFile(prog); string(b) != "build 1" {
		t.Fatalf("the copy here stays as it was: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "plain", "SKILL.md")); string(b) != "plain 2\n" {
		t.Fatalf("the other skill is applied all the same: %q", b)
	}

	// A program missing from the files, even with a digest that checks.
	missing := PluginSkill{Name: "docs", Plugin: "docs", Files: map[string][]byte{"SKILL.md": []byte("# docs\n")}, Programs: []string{"docs"}}
	missing.Digest = SkillDigest(missing.Files)
	if _, err := ApplyPlugins(dir, []PluginSkill{missing, plain2}); err == nil || !strings.Contains(err.Error(), "is not at") {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(prog); string(b) != "build 1" {
		t.Fatal("still the copy here")
	}

	// v2 checks: it replaces v1.
	if need, err := ApplyPlugins(dir, []PluginSkill{v2, plain2}); err != nil || len(need) != 0 {
		t.Fatal(need, err)
	}
	if b, _ := os.ReadFile(prog); string(b) != "build 2" {
		t.Fatalf("%q", b)
	}

	// Names the manifest does not allow stop the whole message before anything changes.
	for _, programs := range [][]string{{"a", "b", "c"}, {"../x"}, {"con"}, {"Docs"}, {""}} {
		bad := v1
		bad.Programs = programs
		if _, err := ApplyPlugins(dir, []PluginSkill{bad, {Name: "plain", Plugin: "p", Digest: "d3", Files: map[string][]byte{"SKILL.md": []byte("plain 3\n")}}}); err == nil {
			t.Errorf("%v: applied", programs)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "plain", "SKILL.md")); string(b) != "plain 2\n" {
		t.Fatalf("nothing changed: %q", b)
	}
}

// Windows keeps a program at bin/<name>.exe, every other system at bin/<name>.
func TestPluginSkillProgramFile(t *testing.T) {
	files := map[string][]byte{"SKILL.md": []byte("x"), "bin/docs.exe": []byte("MZ")}
	s := PluginSkill{Name: "docs", Plugin: "docs", Digest: SkillDigest(files), Files: files, Programs: []string{"docs"}}
	if err := checkProgramFiles(s, "windows"); err != nil {
		t.Fatal(err)
	}
	if err := checkProgramFiles(s, "linux"); err == nil {
		t.Fatal("linux looks for bin/docs")
	}
}

// A skill without programs goes over the wire as before (no programs field), and its digest is not checked: the
// hub's and node's behaviour for every extension without programs is unchanged.
func TestPluginSkillWithoutProgramsUnchanged(t *testing.T) {
	b, _ := json.Marshal(PluginSkill{Name: "plain", Plugin: "p", Digest: "d1", Files: map[string][]byte{"SKILL.md": []byte("x")}})
	if strings.Contains(string(b), "programs") {
		t.Fatal(string(b))
	}
	if need, err := ApplyPlugins(t.TempDir(), []PluginSkill{{Name: "plain", Plugin: "p", Digest: "not-a-hash", Files: map[string][]byte{"SKILL.md": []byte("x")}}}); err != nil || len(need) != 0 {
		t.Fatal(need, err)
	}
}

// The digest the node checks is the one the hub computes (extmgr skillDigest): names and contents in name order.
func TestSkillDigestPinned(t *testing.T) {
	// sha256("a\x001b\x002"), the first 16 hex digits.
	if got := SkillDigest(map[string][]byte{"b": []byte("2"), "a": []byte("1")}); got != "0e11826e1bf49d46" {
		t.Fatal(got)
	}
}
