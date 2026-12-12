package node

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/prompts"
)

// Exercise the instructions and evidence available to the model, without starting a worker.
func TestAssistantDecisionMemoryAcrossChats(t *testing.T) {
	const (
		legacy = "- [习惯](habits.md) — 回复风格\n"
		link   = "- [派 Worker](dispatch.md) — 只读调查如何选人\n"
		note   = `---
name: dispatch
description: 只读调查如何选人
metadata:
  type: feedback
---
决定：派甲做只读调查。
原因：甲熟悉这个项目。
适用条件：甲有可用额度。
重看时机：每次派工前查额度。
用户指定的备选：`
	)
	for _, tc := range []struct {
		name, fallback, current, rule string
	}{
		{"reuse", "甲额度用尽时派乙。", "甲剩余 3 次，授权有效", "条件不变且仍获授权就沿用"},
		{"fallback", "甲额度用尽时派乙。", "甲剩余 0 次，乙可用且获授权", "只执行用户明确指定、当前适用且仍获授权的备选"},
		{"ask", "无。", "甲剩余 0 次，助手建议派乙", "条件变了无可用备选、授权失效或事实不明时，先问用户"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newOneMemoryNode(t)
			writeNote(t, f.shared, "habits.md", "先说结论", time.Time{})
			writeNote(t, f.shared, "MEMORY.md", legacy, time.Time{})
			md := prompts.RenderAssistantClaudeMD(prompts.AssistantClaudeMD{WorkGuide: true})
			if err := writeAssistantInstructionFiles(f.cwd, md); err != nil {
				t.Fatal(err)
			}

			// Chat A uses the shared memory tools, preserving the existing index.
			f.state.put("chat-a", sessionState{Cwd: f.cwd})
			a := f.runtimeInstructionsWithTools(f.cwd, f.memoryForUse(f.cwd), true)
			if !strings.Contains(a, "memory_write") || !strings.Contains(a, strings.TrimSpace(legacy)) || strings.Contains(a, "dispatch.md") {
				t.Fatal("chat A did not get the original index and memory tools")
			}
			write := func(name, content string) {
				t.Helper()
				raw, err := json.Marshal(map[string]string{"name": name, "content": content})
				if err != nil {
					t.Fatal(err)
				}
				if res := f.assistantMemoryTool(t.Context(), toolMemoryWrite, "chat-a", raw); res.IsError {
					t.Fatalf("writing %s: %v", name, res)
				}
			}
			write("dispatch.md", note+tc.fallback)
			write("MEMORY.md", legacy+link)

			// Chat B starts a fresh Codex thread. Only the index travels at startup.
			cwd, dir := f.codexDirs(f.cwd)
			_, conn, server := newFakeCodex(t, f.Node, cwd)
			conn.memDir = dir
			server.results["thread/start"] = map[string]any{"thread": map[string]string{"id": testThread}}
			server.results["turn/start"] = map[string]any{"turn": map[string]string{"id": "turn-b"}}
			if err := conn.start(t.Context(), "", cwd, false); err != nil {
				t.Fatal(err)
			}
			if err := conn.deliver(t.Context(), tc.current, "派 Worker 做这个项目的只读调查", nil); err != nil {
				t.Fatal(err)
			}
			if turns := server.sent("turn/start"); len(turns) != 1 || !strings.Contains(string(turns[0].Params), tc.current) {
				t.Fatal("chat B did not get the current quota")
			}
			var start struct{ DeveloperInstructions string }
			if err := json.Unmarshal(server.sent("thread/start")[0].Params, &start); err != nil {
				t.Fatal(err)
			}
			dev := start.DeveloperInstructions
			if !strings.Contains(dev, strings.TrimSpace(legacy+link)) || strings.Contains(dev, "甲熟悉这个项目") {
				t.Fatal("expected both index entries and no decision body at startup")
			}
			instructions := readNote(t, cwd, "AGENTS.md") + dev
			for _, want := range []string{"原因、适用条件、何时重看", "未指定写无", "剩余额度等动态值用时现查", "按索引读决定正文", "假设和助手建议不算", tc.rule} {
				if !strings.Contains(instructions, want) {
					t.Fatalf("missing decision guidance %q", want)
				}
			}
			_, target, _ := strings.Cut(dev, "[派 Worker](")
			name, _, _ := strings.Cut(target, ")")
			body := readNote(t, dir, name)
			if body != note+tc.fallback || readNote(t, dir, "habits.md") != "先说结论" {
				t.Fatal("decision or previous note changed across chats")
			}
			t.Logf("chat B: %s\n%s\n%s", tc.current, body, tc.rule)
		})
	}
}
