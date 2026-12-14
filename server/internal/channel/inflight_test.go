package channel

import (
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
	"github.com/nwverse/persona/server/internal/transcript"
)

func TestReadTurnWaitsForRecentToolTail(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		at   time.Time
		tail []proto.Item
		look Look
		wait bool
	}{
		{name: "tool call", at: now, tail: []proto.Item{toolUse}, wait: true},
		{name: "tool result", at: now, tail: []proto.Item{toolUse, toolResult}, wait: true},
		{name: "compaction", at: now, tail: []proto.Item{toolResult, {Role: "system", Kind: proto.KindNotice, Text: transcript.CompactedNotice}}, wait: true},
		{name: "thinking", at: now, tail: []proto.Item{toolResult, {Role: "assistant", Kind: proto.KindThinking}}, wait: true},
		{name: "undated", tail: []proto.Item{toolResult}},
		{name: "inactive", at: now.Add(-4 * time.Minute), tail: []proto.Item{toolResult}},
		{name: "duration", at: now, tail: []proto.Item{toolResult, {Role: "system", Kind: "turn_duration"}}},
		{name: "typed duration", at: now, tail: []proto.Item{toolResult, {Role: "system", Kind: proto.KindNotice, TurnDuration: &proto.TurnDuration{}}}},
		{name: "stopped", at: now, tail: []proto.Item{toolResult, {Role: "system", Kind: proto.KindNotice, Text: transcript.InterruptedNotice}}},
		{name: "failed", at: now, tail: []proto.Item{toolResult}, look: Look{Failed: true}},
		{name: "offline", at: now, tail: []proto.Item{toolResult}, look: Look{Offline: true}},
		{name: "finished", at: now, tail: []proto.Item{toolUse, toolResult, agentSays("Final answer."), {Role: "system", Kind: "turn_duration"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := []proto.Item{userSays("message-1", "Check it."), agentSays("Checking.")}
			for _, it := range tc.tail {
				it.TS = tc.at
				items = append(items, it)
			}
			r := &Run{MsgIDs: []string{"message-1"}, Seen: true}
			rd, err := ReadTurn(t.Context(), &pagedSource{page: 2, items: numbered(items...)}, r)
			if err != nil || !rd.Found {
				t.Fatalf("reading %+v, %v", rd, err)
			}
			look := tc.look
			look.Now, look.Exists = now, true
			res := r.Decide(rd, look)
			if (res == nil) != tc.wait {
				t.Fatalf("wait = %v, want %v; result %+v", res == nil, tc.wait, res)
			}
			if tc.name == "finished" && res.Answer != "Final answer." {
				t.Fatalf("answer %+v", res)
			}
		})
	}
}
