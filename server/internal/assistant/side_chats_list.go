package assistant

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/nwverse/persona/sdk/go/wire"
	"github.com/nwverse/persona/server/internal/proto"
)

type sideChatSummary struct {
	SessionID          string    `json:"session_id"`
	Machine            string    `json:"machine"`
	Title              string    `json:"title"`
	OpenedAt           time.Time `json:"opened_at"`
	UpdatedAt          time.Time `json:"updated_at"`
	Status             string    `json:"status"`
	Archived           bool      `json:"archived,omitempty"`
	LastReply          string    `json:"last_reply"`
	PreviewUnavailable bool      `json:"preview_unavailable,omitempty"`
}

func (s *Service) toolSideChatsList(ctx context.Context, machine, self string, args json.RawMessage) (string, error) {
	if terminalIdentity(ctx, machine, self) != "" || !(ownerWordsHost{s}).OwnersOwn(ctx) {
		return "", errors.New("side_chats_list is only available in the owner's assistant conversations")
	}
	var a struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return "", err
	}
	id := cmp.Or(strings.TrimSpace(a.ID), self)
	if id != self {
		machine = ""
	}
	parent, err := s.accessibleConversationOnMachine(ctx, machine, self, id)
	if err != nil {
		return "", err
	}
	// openAside records the public source id before copying the transcript.
	// ParentAgentID also links ordinary children and can be a node-local id.
	origins, err := s.directionOriginRecords(ctx)
	if err != nil {
		return "", err
	}
	rows, err := s.sessions(ctx, parent.MachineID)
	if err != nil {
		return "", err
	}
	out := make([]sideChatSummary, 0)
	for _, c := range rows {
		o := origins[c.SessionID]
		if o.Origin != OriginAside || o.Ref != parent.SessionID || c.SessionID == parent.SessionID ||
			!c.Assistant || c.IsDeleted() || spaceOf(c) != spaceOf(parent) ||
			(o.MachineID != "" && !s.sameMachine(o.MachineID, parent.MachineID)) ||
			(c.MachineID != "" && !s.sameMachine(c.MachineID, parent.MachineID)) {
			continue
		}
		c.MachineID = parent.MachineID
		opened := o.At
		if opened.IsZero() || o.By == originByBackfill {
			opened = c.StartedAt()
		}
		row := sideChatSummary{SessionID: c.SessionID, Machine: c.MachineID, Title: conversationName(c, ""),
			OpenedAt: opened, UpdatedAt: c.UpdatedAt, Status: cmp.Or(c.Status, proto.StatusUnknown), Archived: c.Archived}
		if c.Starting {
			row.Status = "starting"
		}
		// The latest turn may still be waiting for an answer. LastText alone
		// can be the parent's last answer, inherited when the chat was copied.
		items, err := s.conversationItems(ctx, c, 2)
		if err != nil {
			row.PreviewUnavailable = true
		} else {
			row.LastReply = sideChatReply(items, opened)
		}
		out = append(out, row)
	}
	slices.SortStableFunc(out, func(a, b sideChatSummary) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	data, err := json.Marshal(out)
	return string(data), err
}

func sideChatReply(items []proto.Item, opened time.Time) string {
	for i := len(items) - 1; i >= 0; i-- {
		it := items[i]
		if it.Role != "assistant" || it.Kind != proto.KindText || (!it.TS.IsZero() && it.TS.Before(opened)) {
			continue
		}
		text := clip(oneLine(wire.AssistantCardText(it.Text)), 180)
		if text == "" {
			continue
		}
		runes := []rune(text)
		sentences := 0
		for j := range runes {
			if isSentenceEndRune(runes, j) {
				sentences++
				if sentences == 2 {
					return string(runes[:j+1])
				}
			}
		}
		return text
	}
	return ""
}
