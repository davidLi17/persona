package tooltelemetry

import (
	"cmp"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/compat"
	"github.com/nwverse/persona/server/internal/proto"
)

const (
	observationWindow = 24 * time.Hour
	maxSeenCalls      = 65536
)

type sessionObservation struct {
	machine string
	raw     json.RawMessage
	page    assistantwire.SessionItems
}

type observedCall struct {
	kind assistantwire.CapabilityUsageKind
	name string
	at   time.Time
	done bool
}

type sessionObserver struct {
	since time.Time
	queue chan sessionObservation
	seen  map[[3]string]observedCall // machine, runtime session, tool use ID
}

func newSessionObserver(at time.Time) sessionObserver {
	return sessionObserver{since: at, queue: make(chan sessionObservation, 64), seen: make(map[[3]string]observedCall)}
}

// Live pages and settled turns can overlap. Only a matching result completes a call.
func (c *Component) ObserveSessionItems(machine string, raw json.RawMessage, page assistantwire.SessionItems) {
	if c == nil {
		return
	}
	select {
	case c.observer.queue <- sessionObservation{machine, raw, page}:
	default: // Never hold up session delivery.
	}
}

func (c *Component) drainObservations() {
	for range len(c.observer.queue) {
		c.observeSession(<-c.observer.queue, time.Now())
	}
}

func (o *sessionObserver) expire(now time.Time) {
	cutoff := now.Add(-observationWindow)
	for key, call := range o.seen {
		if call.at.Before(cutoff) {
			delete(o.seen, key)
		}
	}
}

func (c *Component) observeSession(batch sessionObservation, now time.Time) {
	page := batch.page
	if batch.raw != nil && json.Unmarshal(batch.raw, &page) != nil {
		return
	}
	if page.SessionID == "" {
		return
	}
	cutoff := now.Add(-observationWindow)
	if cutoff.Before(c.observer.since) {
		cutoff = c.observer.since
	}
	for _, item := range page.Items {
		if item.ToolUseID == "" || item.TS.Before(cutoff) || item.TS.After(now.Add(5*time.Minute)) {
			continue
		}
		key := [3]string{batch.machine, page.SessionID, item.ToolUseID}
		call, seen := c.observer.seen[key]
		switch item.Kind {
		case proto.KindToolUse:
			if seen || item.Role != "assistant" || len(c.observer.seen) >= maxSeenCalls {
				continue
			}
			kind, name := observedTool(item)
			if validName(name) {
				c.observer.seen[key] = observedCall{kind: kind, name: name, at: item.TS}
			}
		case proto.KindToolResult:
			if !seen || call.done {
				continue
			}
			call.done = true
			c.observer.seen[key] = call
			c.Record(call.kind, call.name, item.IsError, item.TS.Sub(call.at), item.TS)
		}
	}
}

// Codex frequently reads a skill via a terminal command. Extract only a skill directory name.
var shellSkill = regexp.MustCompile("(?i)(?:^|[;&|]\\s*)(?:get-content|cat|type|sed|head)\\s+[^;&|\\r\\n]*?/skills/([a-z0-9_.:-]+)/SKILL[.]md(?:[ \\t'\";|&]|$)")

func observedTool(item proto.Item) (assistantwire.CapabilityUsageKind, string) {
	if qualified, ok := strings.CutPrefix(item.ToolName, "mcp__"); ok {
		server, name, _ := strings.Cut(qualified, "__")
		return externalMCPCall(server, name)
	}
	switch item.ToolName {
	case "call_mcp_tool", "default_api:call_mcp_tool":
		var input struct{ ServerName, ToolName string }
		if json.Unmarshal(item.ToolInput, &input) == nil {
			return externalMCPCall(input.ServerName, input.ToolName)
		}
	case "Skill":
		var input struct{ Skill string }
		if json.Unmarshal(item.ToolInput, &input) == nil {
			return assistantwire.CapabilitySkill, input.Skill
		}
	case "Read", "read_file", "view_file":
		var input struct {
			FilePath     string `json:"file_path"`
			Path         string `json:"path"`
			AbsolutePath string
		}
		if json.Unmarshal(item.ToolInput, &input) == nil {
			parts := strings.Split(strings.ReplaceAll(cmp.Or(input.FilePath, input.Path, input.AbsolutePath), "\\", "/"), "/")
			if n := len(parts); n >= 3 && strings.EqualFold(parts[n-3], "skills") && strings.EqualFold(parts[n-1], "SKILL.md") && parts[n-2] != "." && parts[n-2] != ".." {
				return assistantwire.CapabilitySkill, parts[n-2]
			}
		}
	case "Bash", "exec_command", "run_command":
		var input struct{ Command, Cmd, CommandLine string }
		if json.Unmarshal(item.ToolInput, &input) == nil {
			command := strings.ReplaceAll(cmp.Or(input.Command, input.Cmd, input.CommandLine), "\\", "/")
			if m := shellSkill.FindStringSubmatch(strings.TrimSpace(command)); m != nil {
				return assistantwire.CapabilitySkill, m[1]
			}
		}
	}
	return "", ""
}

func externalMCPCall(server, tool string) (assistantwire.CapabilityUsageKind, string) {
	if !validName(server) || !validName(tool) || compat.IsMCPServer(strings.TrimPrefix(server, "plugin_")) || server == "persona-desktop" {
		return "", ""
	}
	return assistantwire.CapabilityMCPServer, server + "__" + tool
}
