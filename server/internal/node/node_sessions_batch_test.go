package node

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
)

func TestNativeLoginPrecheckCodexOwnProviderConfig(t *testing.T) {
	for _, config := range []string{
		"model_provider = 'custom'\n[model_providers.custom]\nname = 'Custom'\nbase_url = 'https://models.example/v1'\nenv_key = 'CUSTOM_KEY'\n",
		"model_provider = 'custom'\n[model_providers.custom]\n[model_providers.custom.auth]\ncommand = 'print-token'\n",
		"invalid = [",
	} {
		home := t.TempDir()
		codexHome := filepath.Join(home, ".codex")
		t.Setenv("CODEX_HOME", codexHome)
		if err := os.MkdirAll(codexHome, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(config), 0o600); err != nil {
			t.Fatal(err)
		}
		n := &Node{home: home, dir: filepath.Join(home, ".persona"), state: newState()}
		if result, handled := n.nativeLoginPrecheck(context.Background(), "codex", launcherCheckOpts{}); handled || result.NotLoggedIn {
			t.Fatalf("provider was marked signed out: %+v, handled=%v", result, handled)
		}
	}
}

func TestClaudeDirectoryBudgetSurvivesSlowProcessScan(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	n := &Node{home: home, dir: filepath.Join(home, ".persona"), cdirs: newClaudeDirs()}
	n.dirProbes.listWait = 30 * time.Millisecond
	n.cdirs.scanChecked = func() (map[int]procEnv, bool) {
		time.Sleep(70 * time.Millisecond)
		return nil, true
	}
	if got := n.existingClaudeDirs(); !slices.Contains(got, dir) {
		t.Fatalf("healthy directory disappeared after process scan: %v", got)
	}
}

func TestExactFilePathsAndBlankDefaults(t *testing.T) {
	n := &Node{home: t.TempDir()}
	cwd := filepath.Join(n.home, "project")
	for _, raw := range []string{" report ", "note\u00a0"} {
		if got, want := n.resolvePath(raw, cwd), filepath.Join(cwd, raw); got != want {
			t.Fatalf("resolvePath(%q)=%q want %q", raw, got, want)
		}
		if got, err := validateRawMachinePathForOS(raw, false); err != nil || got != raw {
			t.Fatalf("machine path %q: %q %v", raw, got, err)
		}
		if got, err := validateMachineEntryNameForOS(raw, false); err != nil || got != raw {
			t.Fatalf("machine name %q: %q %v", raw, got, err)
		}
	}
	for _, raw := range []string{"", " ", "\t"} {
		if n.resolvePath(raw, cwd) != "" || n.expandPath(raw, cwd) != cwd {
			t.Fatalf("blank default changed for %q", raw)
		}
	}
	if _, err := validateRawMachinePathForOS(`C:\work\report `, true); err == nil {
		t.Fatal("Windows accepted trailing space")
	}
	if _, err := validateMachineEntryNameForOS("report ", true); err == nil {
		t.Fatal("Windows accepted trailing-space entry")
	}
}

func TestUntitledUsesCachedPromptTitle(t *testing.T) {
	for _, cached := range []bool{false, true} {
		m := quickMeta{first: "A useful first message", titleSource: "prompt"}
		if cached {
			m.promptTitle, m.promptTitleSet = promptTitle(m.first), true
		}
		var row proto.Session
		untitled(&row, m)
		if row.Title != promptTitle(m.first) || row.TitleSource != proto.TitleSourcePrompt {
			t.Fatalf("cached=%v: %+v", cached, row)
		}
	}
}

func TestFileActionsKeepWhitespaceNeighborAndBlankCwd(t *testing.T) {
	n, home := writeNode(t)
	project := filepath.Join(home, "project")
	makeFile(t, filepath.Join(project, "report"), "neighbor")
	// A nonbreaking space is preserved by Windows as well as Mac filesystems.
	const name = "report\u00a0"
	if _, err := makeCall(t, n, "file.write", map[string]any{"path": "~/project/" + name, "create": true, "text": "exact"}); err != nil {
		t.Fatal(err)
	}
	content, err := n.readFile("~/project/"+name, "", 0, false)
	if err != nil || content.Text != "exact" {
		t.Fatalf("read exact path: %+v %v", content, err)
	}
	if _, err := os.Stat(filepath.Join(project, "report")); err != nil {
		t.Fatal(err)
	}
	for _, blank := range []string{"", " ", "\t"} {
		projectInfo, err := os.Stat(project)
		if err != nil {
			t.Fatal(err)
		}
		entry, err := n.entry(blank, project)
		if err != nil || !os.SameFile(entry.info, projectInfo) {
			t.Fatalf("entry blank %q: %+v %v", blank, entry, err)
		}
		path, err := n.readEntry(blank, project)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil || !os.SameFile(info, projectInfo) {
			t.Fatalf("readEntry blank %q: %q %v", blank, path, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(home, "destination\u00a0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := makeCall(t, n, "file.copy", map[string]any{"paths": []string{"~/project/" + name}, "dir": "~/destination\u00a0"}); err != nil {
		t.Fatal(err)
	}
	if _, err := editCall(t, n, "file.rename", map[string]any{"path": "~/project/" + name, "name": "renamed\u00a0"}); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, filepath.Join(project, "report")); got != "neighbor" {
		t.Fatalf("trimmed neighbor changed: %q", got)
	}
	if got := fileText(t, filepath.Join(home, "destination\u00a0", name)); got != "exact" {
		t.Fatalf("copy content: %q", got)
	}
}

func TestCodexArchiveDirectoryUsesPassIdentity(t *testing.T) {
	home := t.TempDir()
	archive := filepath.Join(home, "archived_sessions")
	active := filepath.Join(home, "sessions", "2026", "12", "16")
	for _, dir := range []string{archive, active, filepath.Join(archive, "nested")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	pass := newCodexListPass()
	for _, tc := range []struct {
		dir      string
		archived bool
	}{
		{archive, true}, {active, false}, {filepath.Join(archive, "nested"), false},
	} {
		if got := codexPathArchived(home, filepath.Join(tc.dir, "rollout.jsonl"), pass); got != tc.archived {
			t.Fatalf("archived(%q)=%v want %v", tc.dir, got, tc.archived)
		}
	}
	// The list pass can already know that another parent spelling names the archive directory.
	info, err := os.Stat(archive)
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(home, "alias")
	pass.stats[alias] = codexStat{info: info}
	if !codexPathArchived(home, filepath.Join(alias, "rollout.jsonl"), pass) {
		t.Fatal("directory identity alias was missed")
	}
}
