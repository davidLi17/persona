package node

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nwverse/persona/server/internal/proto"
	"github.com/nwverse/persona/server/internal/transcript"
)

func TestRewindClaudeExactTargetHistory(t *testing.T) {
	for _, tc := range []struct {
		name, target, prompt, code, draft string
		occ, index                        int
		hidden                            bool
	}{
		{name: "first duplicate", target: "u1#0", index: 0},
		{name: "ID wins over duplicate text coordinates", target: "u1#0", prompt: "repeat", occ: 1, index: 0},
		{name: "second duplicate with zero occurrence", target: "u2#0", prompt: "repeat", index: 1},
		{name: "missing target", target: "missing#0", code: rewindMismatch, index: -1},
		{name: "assistant target", target: "a1#0", code: rewindUnsupported, index: -1},
		{name: "local command", target: "cmd#0", code: rewindUnsupported, index: -1},
		{name: "hidden duplicate", target: "u2#0", hidden: true, code: rewindMismatch, index: -1},
		{name: "hidden ID with valid text coordinates", target: "u2#0", prompt: "repeat", occ: 1, hidden: true, code: rewindMismatch, index: -1},
		{name: "preserves existing draft", target: "u1#0", draft: "unfinished input", code: "input_draft", index: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lines := []string{
				`{"type":"user","uuid":"u1","parentUuid":null,"message":{"role":"user","content":"repeat"}}`,
				`{"type":"assistant","uuid":"a1","parentUuid":"u1","message":{"role":"assistant","content":[{"type":"text","text":"answer one"}]}}`,
				`{"type":"system","subtype":"local_command","uuid":"cmd","parentUuid":"a1","content":"<command-name>/rename</command-name><command-args>sample</command-args>"}`,
				`{"type":"user","uuid":"u2","parentUuid":"cmd","message":{"role":"user","content":"repeat"}}`,
				`{"type":"assistant","uuid":"a2","parentUuid":"u2","message":{"role":"assistant","content":[{"type":"text","text":"answer two"}]}}`,
				`{"type":"user","uuid":"u3","parentUuid":"a2","message":{"role":"user","content":"last"}}`,
			}
			p := filepath.Join(t.TempDir(), "simulated.jsonl")
			if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			f := transcript.NewFile(p)
			if _, err := f.Refresh(); err != nil {
				t.Fatal(err)
			}
			if tc.hidden {
				if _, ok := f.RewoundAt("u2"); !ok {
					t.Fatal("failed to hide target")
				}
			}
			sim := newClaudeSim(simPrompt{"repeat", noCode}, simPrompt{"repeat", noCode}, simPrompt{"last", noCode})
			sim.box = tc.draft
			n := rewindNode(t, sim, "claude", proto.StatusIdle)
			n.files = map[string]*transcript.File{"s1": f}
			n.metas, n.watches = map[string]quickMeta{}, map[string]*watch{}
			res, err := n.rewind(context.Background(), "s1", rewindOpts{TargetItemID: tc.target, Prompt: tc.prompt, Occurrence: tc.occ, Restore: RestoreConversation})
			if tc.code != "" {
				if code := rewindCode(t, err); code != tc.code {
					t.Fatalf("code %s, want %s", code, tc.code)
				}
				if sim.pressed() != "" || len(sim.text) != 0 {
					t.Fatalf("refused target touched pane: %s %v", sim.pressed(), sim.text)
				}
				if sim.box != tc.draft {
					t.Fatalf("changed existing draft: %q", sim.box)
				}
			} else {
				if err != nil || res["prompt"] != "repeat" || sim.rewound != tc.index {
					t.Fatalf("selected %d, want %d: %v %v", sim.rewound, tc.index, res, err)
				}
				items, _, _ := f.Page(0, 100)
				want := ""
				if tc.index == 1 {
					want = "repeat|answer one|/rename sample"
				}
				var text []string
				for _, item := range items {
					if item.Kind == proto.KindText {
						text = append(text, item.Text)
					}
				}
				if got := strings.Join(text, "|"); got != want {
					t.Fatalf("wrong retained branch: %q, want %q", got, want)
				}
			}
		})
	}
}

func TestCodexRewindFreshHistoryValidation(t *testing.T) {
	for _, stale := range []bool{false, true} {
		t.Run(map[bool]string{false: "ID with zero occurrence", true: "history replaced while joining"}[stale], func(t *testing.T) {
			n := remoteTestNode(t)
			home := t.TempDir()
			peer, _ := connectRemoteFixture(t, n, home, "rewind-history", remoteRaw)
			turns := []historyTurn{{thread: remoteRaw, id: "a", ordinal: 0, status: "completed", items: [][2]string{userItem("ua", "repeat")}}, {thread: remoteRaw, id: "b", ordinal: 1, status: "completed", items: [][2]string{userItem("ub", "repeat")}}}
			id := paginatedCodex(t, n, home, remoteRaw, turns)
			// A continuation uses the durable database projection instead of the old rollout file.
			src, _ := n.codexSource(id)
			segment := strings.TrimSuffix(src.path, ".jsonl") + "_" + remoteOther + ".jsonl"
			header := fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q,"history_base":{"thread_id":%q,"end_ordinal_exclusive":2}}}`+"\n", remoteRaw, remoteRaw)
			if err := os.WriteFile(segment, []byte(header), 0o600); err != nil {
				t.Fatal(err)
			}
			writeCodexApp(t, home, home, fmt.Sprintf("UPDATE threads SET rollout_path = '%s'", segment))
			invalidateCodexPaginated(home)
			if err := n.refreshCodexAppHistory(id); err != nil {
				t.Fatal(err)
			}
			f, err := n.file(id)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := f.RefreshSpan(); err != nil {
				t.Fatal(err)
			}
			items, _, _ := f.Page(0, 100)
			target := ""
			for _, it := range items {
				if it.Role == "user" && it.Kind == proto.KindText {
					target = it.ID
					break
				}
			}
			if target == "" {
				t.Fatal("target missing from test history")
			}
			expected := f.End().History
			mutated := false
			peer.mu.Lock()
			peer.response = func(method string, p map[string]any) (any, bool) {
				switch method {
				case "thread/turns/list":
					if stale && !mutated {
						turns[1].id = "b2"
						writeCodexHistory(t, home, turns)
						invalidateCodexPaginated(home)
						mutated = true
					}
					rows := []codexRewindTurn{}
					for _, turn := range turns {
						rows = append(rows, rewindTurn(turn.id, "repeat"))
					}
					return map[string]any{"data": rows}, true
				case "thread/revert", "thread/rollback":
					turns = nil
					writeCodexHistory(t, home, turns)
					return map[string]any{}, true
				}
				return nil, false
			}
			peer.mu.Unlock()
			opts := rewindOpts{TargetItemID: target, Prompt: "repeat", Restore: RestoreConversation, ExpectedHistory: expected}
			if stale {
				opts.Prompt, opts.Occurrence = "repeat", 1
			}
			_, err = n.rewind(context.Background(), id, opts)
			if stale {
				if peer.count("thread/revert") != 0 || peer.count("thread/rollback") != 0 {
					t.Fatalf("changed history reached native mutation: revert=%d rollback=%d", peer.count("thread/revert"), peer.count("thread/rollback"))
				}
				if code := rewindCode(t, err); code != rewindMismatch {
					t.Fatalf("code %s", code)
				}
			} else if err != nil || peer.count("thread/revert") != 1 {
				t.Fatalf("ID rewind: %v; revert count %d", err, peer.count("thread/revert"))
			}
		})
	}
}
