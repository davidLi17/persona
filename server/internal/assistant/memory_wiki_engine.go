package assistant

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

//go:embed memory_wiki.py
var wikiBridge string

type localWiki struct {
	python, source, repo, home string
}

// Use the installed v1 launcher's interpreter and module directory without
// executing a batch file. Neither the model nor a project supplies paths.
func installedWiki() localWiki {
	home, err := os.UserHomeDir()
	if runtime.GOOS != "windows" || err != nil {
		return localWiki{}
	}
	data, err := os.ReadFile(filepath.Join(home, ".local", "bin", "agent-wiki.cmd"))
	if err != nil || !bytes.Contains(data, []byte("rem agent-wiki managed launcher v1")) {
		return localWiki{}
	}
	w := localWiki{home: home}
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r", ""), "\n") {
		if src, ok := strings.CutPrefix(line, `set "PYTHONPATH=`); ok {
			w.source = strings.TrimSuffix(src, `;%PYTHONPATH%"`)
		}
		if py, ok := strings.CutSuffix(line, `" -B -m agent_wiki %*`); ok {
			w.python = strings.TrimPrefix(py, `"`)
		}
	}
	var config struct{ Repo string }
	data, err = os.ReadFile(filepath.Join(home, ".config", "agent-wiki", "config.json"))
	if err != nil || json.Unmarshal(data, &config) != nil {
		return localWiki{}
	}
	w.repo = config.Repo
	for _, path := range []string{w.python, w.source, w.repo, w.home} {
		if !filepath.IsAbs(path) || strings.HasPrefix(filepath.VolumeName(path), `\\`) {
			return localWiki{}
		}
	}
	if !strings.EqualFold(filepath.Base(w.python), "python.exe") {
		return localWiki{}
	}
	return w
}

func (w localWiki) run(ctx context.Context, input any) []byte {
	if w.python == "" {
		return nil
	}
	body, err := json.Marshal(input)
	if err != nil {
		return nil
	}
	cmd := exec.CommandContext(ctx, w.python, "-I", "-B", "-X", "utf8", "-c", wikiBridge, w.source, w.repo, w.home)
	cmd.Dir = w.source
	cmd.Stdin = bytes.NewReader(body)
	// Private file contents and errors must never be echoed to logs or the UI.
	out, err := cmd.Output()
	if err != nil || !json.Valid(out) {
		return nil
	}
	return out
}

func (w localWiki) catalog(project string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var rows []map[string]string
	if json.Unmarshal(w.run(ctx, map[string]string{"catalog": project}), &rows) != nil {
		return ""
	}
	// Keep headings available for matching even when a body must be withheld.
	// Leave room within the semantic input's 16 KiB budget for the index.
	remaining := 8192
	for _, row := range rows {
		body := row["body"]
		if len(body) > remaining || lessonHasSecret(body) || hasOutboundPrivacySignal(body) {
			delete(row, "body")
			row["revision"] = "withheld"
			continue
		}
		remaining -= len(body)
	}
	raw, _ := json.Marshal(rows)
	return string(raw)
}

func (w localWiki) write(ctx context.Context, d OwnerDecision, previous wikiReceipt) wikiReceipt {
	material := strings.Join([]string{d.Quote, d.Project, d.Choice, d.Condition, d.Alternative, d.ReviewWhen, d.Reason, d.WikiTitle}, "\n")
	if lessonHasSecret(material) || hasOutboundPrivacySignal(material) {
		return wikiReceipt{State: "blocked"}
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	// A direct edit inherits the original model's target, which can still
	// say "new" or name the pre-sync revision. Only advance that target to
	// this topic's last verified write. The bridge checks the actual file
	// against this receipt under the engine lock, never against a fresh read.
	if d.Correction != "" && previous.Anchor != "" && previous.Revision != "" {
		if d.WikiAnchor == "new" && previous.Anchor == "memory.persona."+wikiKey(d) {
			d.WikiAnchor = previous.Anchor
		}
		if d.WikiAnchor != previous.Anchor {
			return wikiReceipt{State: "conflict"}
		}
		d.WikiRevision = "full-" + previous.Revision
	}
	var result wikiReceipt
	request := map[string]string{
		"key": wikiKey(d), "scope": d.Scope, "project": d.Project,
		"anchor": d.WikiAnchor, "revision": d.WikiRevision, "title": d.WikiTitle,
		"previous": previous.Anchor, "expected": previous.Revision,
		"choice": d.Choice, "condition": d.Condition, "alternative": d.Alternative,
		"review": d.ReviewWhen, "reason": d.Reason,
	}
	if json.Unmarshal(w.run(ctx, request), &result) != nil {
		return wikiReceipt{}
	}
	return result
}
