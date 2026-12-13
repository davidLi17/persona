package node

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
	"github.com/nwverse/persona/server/internal/rpc"
)

// Only the process is warm. The phone extension sends its own trimmed transcript
// and current screenshot, so each step gets a fresh ephemeral thread.
type phoneCodexSlot struct {
	mu            sync.Mutex
	server        *codexStdio
	launcher, dir string
	idle          *time.Timer
}

func (s *phoneCodexSlot) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reset()
}

func (s *phoneCodexSlot) reset() {
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	if s.server != nil {
		s.server.close()
		s.server = nil
	}
	if s.dir != "" {
		os.RemoveAll(s.dir)
		s.dir = ""
	}
}

func (s *phoneCodexSlot) start(ctx context.Context, n *Node, launcher string) error {
	root, err := mkModelRunTempDir()
	if err != nil {
		return err
	}
	s.dir = root
	cwd := filepath.Join(root, "work")
	home := filepath.Join(root, "home")
	for _, dir := range []string{cwd, home} {
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
	}
	// app-server lacks exec's --ignore-user-config. Use a private home without
	// user rules, hooks, plugins or MCP definitions. Let Codex use its own login.
	life, cancel := context.WithCancel(context.Background())
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	args := codexModelIsolation([]string{"app-server", "--stdio"})
	cmd, err := n.modelRunCodexCommand(life, launcher, args, cwd, nil)
	if err != nil {
		cancel()
		return err
	}
	cmd.Stdin = nil
	userHome, err := os.UserHomeDir()
	if err != nil {
		cancel()
		return err
	}
	original := cmp.Or(envValue(cmd.Env, "CODEX_HOME"), filepath.Join(userHome, ".codex"))
	link := os.Symlink
	if runtime.GOOS == "windows" {
		// The service account cannot create symlinks. Both locations are
		// on the user's profile volume. A hard link retains the login file ACL.
		link = os.Link
	}
	if err := link(filepath.Join(original, "auth.json"), filepath.Join(home, "auth.json")); err != nil {
		cancel()
		return err
	}
	cmd.Env = append(withoutEnv(cmd.Env, []string{"CODEX_HOME"}), "CODEX_HOME="+home)
	s.launcher = launcher
	s.server, err = openCodexStdio(life, cancel, cmd, "persona_phone")
	return err
}

func (s *phoneCodexSlot) run(ctx context.Context, n *Node, p proto.ModelRunParams, timedOut error) (proto.ModelRunAnswer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return proto.ModelRunAnswer{}, timedOut
	}
	if s.idle != nil {
		s.idle.Stop()
		s.idle = nil
	}
	if s.launcher != p.Launcher {
		s.reset()
	}
	started := time.Now()
	reused := s.server != nil
	if !reused {
		if err := s.start(ctx, n, p.Launcher); err != nil {
			s.reset()
			return proto.ModelRunAnswer{}, fmt.Errorf("model.run: start Codex: %w", err)
		}
	}
	initTime := time.Since(started)
	a, err := s.turn(ctx, n, p)
	n.logf("phone model.run pid=%d reused=%t startup=%s elapsed=%s images=%d", s.server.cmd.Process.Pid, reused, initTime.Round(time.Millisecond), time.Since(started).Round(time.Millisecond), len(p.Images))
	if err != nil || ctx.Err() != nil {
		s.reset()
		if ctx.Err() != nil {
			return proto.ModelRunAnswer{}, timedOut
		}
		return proto.ModelRunAnswer{}, err
	}
	var timer *time.Timer
	timer = time.AfterFunc(time.Minute, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.idle == timer {
			s.reset()
		}
	})
	s.idle = timer
	return a, nil
}

func (s *phoneCodexSlot) turn(ctx context.Context, n *Node, p proto.ModelRunParams) (proto.ModelRunAnswer, error) {
	c := s.server
	stop := context.AfterFunc(ctx, c.cancel)
	defer stop()
	params := map[string]any{"cwd": c.cmd.Dir, "ephemeral": true, "approvalPolicy": "never", "sandbox": "read-only", "baseInstructions": p.System}
	if p.Model != "" {
		params["model"] = p.Model
	}
	if p.Speed != "" {
		params["serviceTier"] = p.Speed
	}
	if p.Effort != "" {
		params["config"] = map[string]string{"model_reasoning_effort": p.Effort}
	}
	var opened struct {
		Thread                              struct{ ID string }
		Model, ServiceTier, ReasoningEffort string
	}
	if err := c.call(ctx, "thread/start", params, &opened); err != nil {
		return proto.ModelRunAnswer{}, err
	}
	n.logf("phone Codex pid=%d model=%s effort=%s serviceTier=%s", c.cmd.Process.Pid, opened.Model, opened.ReasoningEffort, opened.ServiceTier)
	id := opened.Thread.ID
	if id == "" || (p.Model != "" && opened.Model != p.Model) || (p.Speed != "" && codexTierID(opened.ServiceTier) != codexTierID(p.Speed)) || (p.Effort != "" && opened.ReasoningEffort != p.Effort) {
		return proto.ModelRunAnswer{}, fmt.Errorf("model.run: unexpected Codex selection model=%s effort=%s speed=%s", opened.Model, opened.ReasoningEffort, opened.ServiceTier)
	}
	input := []map[string]string{{"type": "text", "text": p.Prompt}}
	for _, url := range p.Images {
		if !strings.HasPrefix(url, "data:image/") {
			return proto.ModelRunAnswer{}, errors.New("model.run: expected inline image")
		}
		input = append(input, map[string]string{"type": "image", "url": url})
	}
	if err := c.call(ctx, "turn/start", map[string]any{"threadId": id, "input": input}, nil); err != nil {
		return proto.ModelRunAnswer{}, err
	}
	ans := proto.ModelRunAnswer{Model: opened.Model}
	for c.lines.Scan() {
		var e struct {
			Method string
			ID     json.RawMessage
			Params struct {
				ThreadID   string
				Item       struct{ Type, Text string }
				TokenUsage struct {
					Last struct{ InputTokens, CachedInputTokens, OutputTokens int }
				}
				Turn struct {
					Status string
					Error  struct {
						Message        string
						CodexErrorInfo json.RawMessage
					}
				}
			}
		}
		if json.Unmarshal(c.lines.Bytes(), &e) != nil {
			continue
		}
		if e.ID != nil {
			return ans, errors.New("model.run: unexpected Codex server request")
		}
		if e.Params.ThreadID != id {
			continue
		}
		switch e.Method {
		case "item/completed":
			if e.Params.Item.Type == "agentMessage" {
				ans.Text = e.Params.Item.Text
			}
		case "thread/tokenUsage/updated":
			u := e.Params.TokenUsage.Last
			ans.Usage.InputTokens = max(0, u.InputTokens-u.CachedInputTokens)
			ans.Usage.CacheReadInputTokens = u.CachedInputTokens
			ans.Usage.OutputTokens = u.OutputTokens
		case "turn/completed":
			if e.Params.Turn.Status != "completed" {
				failure := e.Params.Turn.Error
				msg := checkOutput(failure.Message)
				code := codexLimitCode(codexErrorInfoCode("", "", failure.CodexErrorInfo), msg)
				if isCodexLoggedOut(msg) {
					code = proto.CodeModelRunLoggedOut
				}
				if code != "" {
					return ans, &rpc.Error{Code: code, Message: "model.run: " + msg}
				}
				return ans, fmt.Errorf("model.run: Codex %s: %s", e.Params.Turn.Status, msg)
			}
			return ans, c.call(ctx, "thread/unsubscribe", map[string]any{"threadId": id}, nil)
		}
	}
	return ans, errors.New("model.run: Codex closed before answering")
}
