package tokenuse

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
)

// Both MCP and personad tool persist text in the parent Claude transcript.
// Keep the provider's non-overlapping counts on that result, not in the
// executor's context-window size. Transcript readers remove the accounting line.
const advisorMarker = "<persona-advisor-usage>"
const advisorEnd = "</persona-advisor-usage>"

type advisorReceipt struct {
	Agent string           `json:"agent"`
	Usage proto.TokenUsage `json:"usage"`
}

func AdvisorReceipt(agent string, u proto.TokenUsage) string {
	if u.Input+u.Output+u.CacheRead+u.CacheWrite == 0 {
		return ""
	}
	data, _ := json.Marshal(advisorReceipt{agent, u})
	return advisorMarker + string(data) + advisorEnd + "\n"
}

func ReadAdvisorResult(text string) (string, Record, bool) {
	head, rest, ok := strings.Cut(text, advisorMarker)
	if !ok || !strings.Contains(head, "已咨询顾问（") {
		return text, Record{}, false
	}
	data, body, ok := strings.Cut(rest, advisorEnd)
	var a advisorReceipt
	if !ok || json.Unmarshal([]byte(data), &a) != nil {
		return text, Record{}, false
	}
	u := a.Usage
	if !proto.ValidModelID(u.Model) || u.Input < 0 || u.Output < 0 || u.CacheRead < 0 || u.CacheWrite < 0 {
		return text, Record{}, false
	}
	r := Record{Agent: a.Agent, Model: u.Model, Tokens: Tokens{Input: u.Input, Output: u.Output, CacheRead: u.CacheRead, CacheWrite: u.CacheWrite}}
	return head + strings.TrimLeft(body, "\r\n"), r, !r.Tokens.Zero()
}

// The same result supplies the node's meter, deduplicated by its tool call ID.
func advisorLine(line []byte) (Record, bool) {
	var e struct {
		Type      string    `json:"type"`
		Timestamp time.Time `json:"timestamp"`
		Message   struct {
			Content []struct {
				Type    string          `json:"type"`
				ID      string          `json:"tool_use_id"`
				Content json.RawMessage `json:"content"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil || e.Type != "user" {
		return Record{}, false
	}
	for _, b := range e.Message.Content {
		if b.Type != "tool_result" || b.ID == "" {
			continue
		}
		var text string
		if json.Unmarshal(b.Content, &text) != nil {
			var parts []struct {
				Text string `json:"text"`
			}
			if json.Unmarshal(b.Content, &parts) != nil {
				continue
			}
			for _, part := range parts {
				if strings.Contains(part.Text, advisorMarker) {
					text = part.Text
					break
				}
			}
		}
		if _, r, ok := ReadAdvisorResult(text); ok {
			r.Time, r.Key = e.Timestamp, "advisor:"+b.ID
			return r, true
		}
	}
	return Record{}, false
}

func hasAdvisorReceipt(line []byte) bool {
	return bytes.Contains(line, []byte("persona-advisor-usage")) && bytes.Contains(line, []byte(`"tool_result"`))
}
