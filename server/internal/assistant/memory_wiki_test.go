package assistant

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func wikiRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
func wikiPut(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestOwnerWikiLocalEngine(t *testing.T) {
	launcher, err := exec.LookPath("agent-wiki.cmd")
	if err != nil {
		t.Skip("installed Windows agent-wiki required")
	}
	root := t.TempDir()
	home, repo := filepath.Join(root, "clients"), filepath.Join(root, "private")
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	cfgData, _ := json.Marshal(map[string]string{"repo": repo})
	wikiPut(t, filepath.Join(home, ".local/bin/agent-wiki.cmd"), wikiRead(t, launcher))
	wikiPut(t, filepath.Join(home, ".config/agent-wiki/config.json"), string(cfgData))
	w := installedWiki()
	if w.repo != repo || w.home != home || w.python == "" {
		t.Fatal("expected isolated Wiki installation")
	}
	run := func(exe string, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), exe, args...)
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v %s", exe, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git := func(args ...string) string { return run("git", append([]string{"-C", w.repo}, args...)...) }
	run(w.python, "-I", "-B", "-X", "utf8", "-c", "import runpy,sys; sys.path.insert(0,sys.argv.pop(1)); runpy.run_module('agent_wiki',run_name='__main__')", w.source, "init", w.repo)
	git("init", "-q")
	git("config", "user.name", "Test")
	git("config", "user.email", "test@example.org")
	git("config", "core.hooksPath", filepath.Join(root, "no-hooks"))
	git("config", "commit.gpgsign", "false")
	policy := filepath.Join(w.repo, "meta", "policy.json")
	var cfg map[string]any
	if err := json.Unmarshal([]byte(wikiRead(t, policy)), &cfg); err != nil {
		t.Fatal(err)
	}
	targets := []string{".agents/skills/terms", ".codex/skills/terms", ".claude/skills/terms"}
	cfg["skills"] = map[string]any{"terms": map[string]any{"source": "skills/terms", "targets": targets}}
	data, _ := json.Marshal(cfg)
	wikiPut(t, policy, string(data))
	wikiPut(t, filepath.Join(w.repo, "skills/terms/SKILL.md"), "source")
	for _, target := range targets {
		wikiPut(t, filepath.Join(w.home, target, "SKILL.md"), "edited")
	}
	file := filepath.Join(w.repo, "topics/memory/preferences.md")
	const exception = "引用段落保留原文。"
	const oldLanguage = "默认用英文回答。" + exception
	const label = "（来自 Persona 本人确认记录）"
	const legacy = oldLanguage + label + " " + label
	longBody := strings.Repeat("保留原有设置。", 50) + "不得丢弃的末条条件。"
	wikiPut(t, file, "# Preferences\n\n### memory.preference.language · 回复语言\n"+legacy+"\n\n### memory.preference.format · 打印格式\n"+longBody+"\n")
	wikiPut(t, filepath.Join(w.repo, "topics/memory/projects.md"), "# Projects\n\n### memory.project.sample · 示例 · 打包\n使用项目指定的包管理器。\n")
	git("add", ".")
	git("commit", "-qm", "seed")
	ctx := t.Context()
	s := newServiceOn(t, newFakeHub().withMachine(), &memStore{})
	setSettings(t, s, func(v *Settings) { v.MachineID, v.MainMachineID, v.Main = "server", "server", "main1" })
	projectInput := string(ownerEvidence(OwnerDecision{Project: "示例"}, nil).Catalog)
	unrelated := string(ownerEvidence(OwnerDecision{Project: "另一个项目"}, nil).Catalog)
	if !strings.Contains(projectInput, "使用项目指定的包管理器") || strings.Contains(projectInput, oldLanguage) || unrelated != "[]" {
		t.Fatal("Wiki text must be restricted to the current scope")
	}
	save := func(c ownerChange) OwnerDecision {
		t.Helper()
		list, err := s.CurrentOwnerDecisions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		d := OwnerDecision{Quote: c.Evidence, At: time.Now().UTC(), Conversation: "main1", MessageID: randomHex(8)}
		in := ownerEvidence(d, list)
		changes := in.validate(d, []ownerChange{c})
		if len(changes) != 1 || !wikiAllowedWithID(changes[0]) {
			t.Fatalf("judgment rejected %s, catalog size %d", c.Topic, len(in.Catalog))
		}
		saved, err := s.saveOwnerChanges(ctx, changes)
		if err != nil || len(saved) != 1 {
			t.Fatalf("save: %v, stored %d", err, len(saved))
		}
		syncOwnerWiki(ctx, s, saved[0])
		return saved[0]
	}
	panel := func(d OwnerDecision, want string) {
		t.Helper()
		res := serveAs(s, roleFull, http.MethodGet, panelPath, "")
		var out struct{ Items []improvement }
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &out) != nil {
			t.Fatalf("panel %d", res.Code)
		}
		for _, item := range out.Items {
			if item.ID == d.ID && strings.Contains(item.WikiStatus, want) {
				t.Logf("%s %s", d.Topic, item.WikiStatus)
				return
			}
		}
		t.Fatalf("want %s, status %q", want, ownerWikiStatus(ctx, s, d))
	}
	match := func(c *ownerChange) string {
		t.Helper()
		var catalog []struct{ Anchor, Revision, Title, Body string }
		input := ownerEvidence(OwnerDecision{Quote: c.Evidence}, nil)
		if err := json.Unmarshal(input.Catalog, &catalog); err != nil {
			t.Fatal(err)
		}
		for _, r := range catalog {
			if r.Title == c.WikiTitle {
				c.WikiAnchor, c.WikiRevision = r.Anchor, r.Revision
				return r.Body
			}
		}
		t.Fatal("missing candidate")
		return ""
	}
	score := 83
	c := ownerChange{Source: "owner", Safe: true, Durable: true, Evidence: "以后导出表格默认用制表符分隔。", Kind: "decision", Scope: "personal", Topic: "table_separator", Relation: "new", Choice: "导出表格默认使用制表符。", Score: &score, ScoreReason: "减少导入错误", WikiEligible: true, WikiTitle: "表格分隔符", WikiAnchor: "new"}
	first := save(c)
	panel(first, "已同步四端")
	head := git("rev-parse", "HEAD")
	syncOwnerWiki(ctx, s, first)
	// Simulate an interrupted receipt write. The engine must resume without a second commit.
	if again := w.write(ctx, first, wikiReceipt{}); again.State != "synced" || git("rev-parse", "HEAD") != head {
		t.Fatalf("duplicate: %+v", again)
	}
	t.Log("repeat kept HEAD", head)
	editReason := func(d OwnerDecision, reason, status string) OwnerDecision {
		t.Helper()
		view, err := s.EditOwnerDecision(ctx, d.ID, OwnerDecisionPatch{Reason: &reason}, OwnerDecisionEditSource{Panel: true})
		s.tasks.outcomeRuns.Wait()
		if err != nil || view.ID == d.ID || view.Reason != reason {
			t.Fatalf("edit: %+v %v", view, err)
		}
		current, err := s.CurrentOwnerDecisions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range current {
			if row.ID == view.ID {
				syncOwnerWiki(ctx, s, d)
				panel(row, status)
				return row
			}
		}
		t.Fatal("missing edited decision")
		return OwnerDecision{}
	}
	first = editReason(first, "便于导入", "已同步四端")
	if data := wikiRead(t, file); strings.Count(data, "memory.persona."+wikiKey(first)) != 1 || !strings.Contains(data, "便于导入") {
		t.Fatal("generated anchor was not edited in place")
	}
	match(&c)
	c.Evidence, c.Choice = "以后改用逗号分隔。", "导出表格使用逗号。"
	c.Relation, c.ReplacesID = "replace", first.ID
	changed := save(c)
	panel(changed, "已同步四端")
	syncOwnerWiki(ctx, s, first)
	body := wikiRead(t, file)
	if strings.Count(body, c.WikiAnchor) != 1 || strings.Contains(body, "制表符") || !strings.Contains(body, "逗号") {
		t.Fatal(body)
	}
	// Adopt the model-selected native stable id, not a second Persona section.
	c.Topic, c.Relation, c.ReplacesID = "language", "new", ""
	c.WikiTitle, c.Evidence = "回复语言", "以后默认中文回复。"
	prior := match(&c)
	if prior != oldLanguage {
		t.Fatal("model input lacks the exception from the original Wiki")
	}
	// Simulate the model editing the complete Wiki text from the shared input.
	c.Choice = strings.Replace(prior, "英文", "中文", 1)
	t.Log("ownerEvidence included original exception")
	entry := filepath.Join(w.home, ".codex/AGENTS.md")
	original := wikiRead(t, entry)
	wikiPut(t, entry, "manual edit")
	pending := save(c)
	panel(pending, "本地改动")
	if wikiRead(t, file) != body || wikiRead(t, entry) != "manual edit" {
		t.Fatal("overwrote a local edit")
	}
	wikiPut(t, entry, original)
	// Advance only the retry deadline in this isolated store, then reload.
	var receipts wikiReceipts
	if _, err := s.store().Setting(ctx, wikiReceiptsKey, &receipts); err != nil {
		t.Fatal(err)
	}
	r := receipts[wikiKey(pending)]
	r.RetryAt = time.Now().Add(-time.Second)
	receipts[wikiKey(pending)] = r
	if err := s.store().PutSetting(ctx, wikiReceiptsKey, receipts); err != nil {
		t.Fatal(err)
	}
	s.memoryWiki.snapshot.Store(nil)
	s.reviewImprovements(ctx)
	panel(pending, "已同步四端")
	body = wikiRead(t, file)
	if strings.Count(body, "memory.preference.language") != 1 || strings.Contains(body, "英文") || !strings.Contains(body, "中文") || !strings.Contains(body, exception) {
		t.Fatal(body)
	}
	for _, target := range targets {
		if wikiRead(t, filepath.Join(w.home, target, "SKILL.md")) != "edited" {
			t.Fatal(target)
		}
	}
	sha := git("rev-parse", "--short", "HEAD")
	for _, target := range []string{".codex/AGENTS.md", ".claude/CLAUDE.md", ".gemini/config/rules/agent-wiki-core.md", ".dsh/AGENTS.md"} {
		if !strings.Contains(wikiRead(t, filepath.Join(w.home, target)), sha) {
			t.Fatal(target)
		}
	}
	t.Log("four entries matched", sha, "three edited skills preserved")
	pending = editReason(pending, "便于阅读", "已同步四端")
	pending = editReason(pending, "便于分享", "已同步四端")
	body = wikiRead(t, file)
	// The other label belongs to table_separator, the only other synced topic.
	if strings.Count(body, label) != 2 || strings.Count(body, "memory.preference.language") != 1 || !strings.Contains(body, exception) ||
		!strings.Contains(body, "依据为便于分享 "+label) || strings.Contains(body, "便于阅读") || strings.Contains(match(&c), label) {
		t.Fatal("lost exception, duplicated entry or leaked attribution into model input")
	}
	t.Log("two edits kept one attribution per Wiki entry, none in semantic input")
	sha = git("rev-parse", "--short", "HEAD")
	partial := c
	partial.Topic, partial.WikiTitle, partial.Evidence, partial.Choice = "print_format", "打印格式", "今后打印用横向。", "横向打印。"
	if match(&partial) != "" || partial.WikiRevision != "withheld" {
		t.Fatal("partial content was exposed as complete")
	}
	panel(save(partial), "已保留原文")
	if wikiRead(t, file) != body || git("rev-parse", "--short", "HEAD") != sha {
		t.Fatal("incomplete source replaced")
	}
	t.Log("withheld body preserved in full, including its final condition")
	match(&c)
	wikiPut(t, file, strings.Replace(body, "中文", "手工修改", 1))
	git("commit", "-qam", "manual")
	head = git("rev-parse", "HEAD")
	pending = editReason(pending, "便于校对", "已保留原文")
	if !strings.Contains(wikiRead(t, file), "手工修改") || git("rev-parse", "HEAD") != head {
		t.Fatal("edit overwrote manual change")
	}
	c.Relation, c.ReplacesID, c.Evidence, c.Choice = "replace", pending.ID, "以后改用日语。", "默认用日语回答。"
	panel(save(c), "已保留原文")
	if !strings.Contains(wikiRead(t, file), "手工修改") || git("rev-parse", "HEAD") != head {
		t.Fatal("overwrote newer source")
	}
}

func wikiAllowedWithID(d OwnerDecision) bool {
	d.ID = "pending"
	return wikiAllowed(d)
}

func TestOwnerWikiNoPropagation(t *testing.T) {
	score := 71
	base := ownerChange{Source: "owner", Safe: true, Durable: true, Evidence: "以后图例放在右下角。", Kind: "knowledge", Scope: "personal", Topic: "legend", Relation: "new", Choice: "图例放右下角。", Score: &score, ScoreReason: "便于查找", WikiEligible: true, WikiTitle: "图例位置", WikiAnchor: "new"}
	for name, alter := range map[string]func(*ownerChange){
		"inference":        func(c *ownerChange) { c.Source = "assistant" },
		"temporary":        func(c *ownerChange) { c.Durable = false },
		"sensitive":        func(c *ownerChange) { c.Safe = false },
		"credential":       func(c *ownerChange) { c.Choice = "password=" + strings.Repeat("x", 12) },
		"local":            func(c *ownerChange) { c.WikiEligible = false },
		"ambiguous":        func(c *ownerChange) { c.WikiAnchor = "" },
		"injected heading": func(c *ownerChange) { c.Choice += "\n### fake" },
	} {
		t.Run(name, func(t *testing.T) {
			c := base
			alter(&c)
			in := ownerEvidence(OwnerDecision{Quote: c.Evidence}, nil)
			in.Catalog = json.RawMessage("[]")
			for _, d := range in.validate(OwnerDecision{Quote: c.Evidence, Conversation: "main", MessageID: "1", At: time.Now()}, []ownerChange{c}) {
				if wikiAllowedWithID(d) {
					t.Fatal("unsafe publication")
				}
			}
		})
	}
}
