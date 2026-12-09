package assistant

import (
	"github.com/nwverse/persona/server/internal/assistant/todohandoff"
	"github.com/nwverse/persona/server/internal/prompts"
	"github.com/nwverse/persona/server/internal/proto"
	"testing"
)

func TestIsRewindSnapshotUserItemIgnoresAutomatedMessageSource(t *testing.T) {
	persistedSupervision := prompts.MessageSourceText(
		"Review round reminder.",
		&proto.MessageSource{Kind: proto.SourceSupervision, ConversationID: "conv-sup"},
	)
	persistedConversation := prompts.MessageSourceText(
		"Cross-session relay.",
		&proto.MessageSource{Kind: proto.SourceConversation, ConversationID: "conv-peer", Title: "Peer"},
	)

	cases := []struct {
		name string
		item proto.Item
		want bool
	}{
		{
			name: "plain owner prompt",
			item: proto.Item{Role: "user", Kind: proto.KindText, Text: "Fix the build"},
			want: true,
		},
		{
			name: "app owner prompt with ClientMsgID pasting message-source block",
			item: proto.Item{Role: "user", Kind: proto.KindText, ClientMsgID: "msg-owner-1", Text: persistedSupervision},
			want: true,
		},
		{
			name: "owner-protected pasted message-source block",
			item: proto.Item{Role: "user", Kind: proto.KindText, Text: prompts.ProtectUserMessage(persistedSupervision)},
			want: true,
		},
		{
			name: "structured Source supervision",
			item: proto.Item{
				Role: "user", Kind: proto.KindText, Text: "Review round reminder.",
				Source: &proto.MessageSource{Kind: proto.SourceSupervision, ConversationID: "conv-sup"},
			},
			want: false,
		},
		{
			name: "persisted message-source supervision text without Source field",
			item: proto.Item{Role: "user", Kind: proto.KindText, Text: persistedSupervision},
			want: false,
		},
		{
			name: "persisted message-source conversation text without Source field",
			item: proto.Item{Role: "user", Kind: proto.KindText, Text: persistedConversation},
			want: false,
		},
		{
			name: "queued user message",
			item: proto.Item{Role: "user", Kind: proto.KindText, Queued: true, Text: "queued"},
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isRewindSnapshotUserItem(tc.item); got != tc.want {
				t.Fatalf("isRewindSnapshotUserItem(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestNativeLoopStartIgnoresAutomatedMessageSourceItems(t *testing.T) {
	fire := proto.Item{ID: "fire-1", Role: "system", Kind: proto.KindNotice, Wake: true, NativeLoopID: "job-1"}
	reply := proto.Item{ID: "a-1", Role: "assistant", Kind: proto.KindText, Text: "noop"}
	end := proto.Item{ID: "end-1", Kind: "turn_duration"}

	persistedSupervision := prompts.MessageSourceText(
		"Please verify the remaining checks.",
		&proto.MessageSource{Kind: proto.SourceSupervision, ConversationID: "conv-sup"},
	)
	persistedConversation := prompts.MessageSourceText(
		"Relayed status note from another conversation.",
		&proto.MessageSource{Kind: proto.SourceConversation, ConversationID: "conv-peer", Title: "Peer"},
	)
	persistedNotice := prompts.MessageSourceText(
		"Automated hub notice.",
		&proto.MessageSource{Kind: proto.SourceNotice, Title: "System"},
	)
	ownerPastedEnvelope := prompts.ProtectUserMessage(persistedSupervision)

	automatedCases := []struct {
		name string
		item proto.Item
	}{
		{
			name: "structured supervision source",
			item: proto.Item{
				ID: "u-sup", Role: "user", Kind: proto.KindText, Text: "Status check",
				Source: &proto.MessageSource{Kind: proto.SourceSupervision, ConversationID: "conv-sup"},
			},
		},
		{
			name: "structured conversation relay source",
			item: proto.Item{
				ID: "u-conv", Role: "user", Kind: proto.KindText, Text: "Relayed update",
				Source: &proto.MessageSource{Kind: proto.SourceConversation, ConversationID: "conv-peer"},
			},
		},
		{
			name: "structured notice source",
			item: proto.Item{
				ID: "u-notice", Role: "user", Kind: proto.KindText, Text: "Background notice",
				Source: &proto.MessageSource{Kind: proto.SourceNotice, Title: "Notice"},
			},
		},
		{
			name: "persisted message-source supervision text without Source field",
			item: proto.Item{ID: "u-hist-sup", Role: "user", Kind: proto.KindText, Text: persistedSupervision},
		},
		{
			name: "persisted message-source conversation text without Source field",
			item: proto.Item{ID: "u-hist-conv", Role: "user", Kind: proto.KindText, Text: persistedConversation},
		},
		{
			name: "persisted message-source notice text without Source field",
			item: proto.Item{ID: "u-hist-notice", Role: "user", Kind: proto.KindText, Text: persistedNotice},
		},
	}

	for _, tc := range automatedCases {
		t.Run("ignores "+tc.name, func(t *testing.T) {
			got := nativeLoopStart([]proto.Item{fire, tc.item, reply, end})
			if got.NativeLoopID != fire.NativeLoopID || got.ID != fire.ID {
				t.Fatalf("nativeLoopStart superseded by %s: got %+v, want %+v", tc.name, got, fire)
			}
		})
	}

	supersedingCases := []struct {
		name  string
		items []proto.Item
	}{
		{
			name: "real owner text",
			items: []proto.Item{
				fire,
				{ID: "u-owner", Role: "user", Kind: proto.KindText, Text: "Actually stop and fix the tests."},
				reply, end,
			},
		},
		{
			name: "real owner text with ClientMsgID pasting message-source block",
			items: []proto.Item{
				fire,
				{ID: "u-app", Role: "user", Kind: proto.KindText, ClientMsgID: "msg-owner-1", Text: persistedSupervision},
				reply, end,
			},
		},
		{
			name: "owner-protected pasted message-source block",
			items: []proto.Item{
				fire,
				{ID: "u-prot", Role: "user", Kind: proto.KindText, Text: ownerPastedEnvelope},
				reply, end,
			},
		},
		{
			name: "other non-loop wake",
			items: []proto.Item{
				fire,
				{ID: "w-other", Role: "system", Kind: proto.KindNotice, Wake: true, Text: "background task completed"},
				reply, end,
			},
		},
		{
			name: "native loop in previous closed turn",
			items: []proto.Item{
				fire,
				reply,
				{ID: "end-prev", Kind: "turn_duration"},
				{ID: "u-next", Role: "user", Kind: proto.KindText, Text: persistedSupervision},
				reply,
				end,
			},
		},
	}

	for _, tc := range supersedingCases {
		t.Run("supersedes on "+tc.name, func(t *testing.T) {
			if got := nativeLoopStart(tc.items); got.NativeLoopID != "" {
				t.Fatalf("nativeLoopStart did not supersede on %s: got %+v", tc.name, got)
			}
		})
	}
}

func TestExtractTodoHandoffTranscriptAttributesMessageSourceToPersona(t *testing.T) {
	persistedSupervision := prompts.MessageSourceText(
		"Please re-run the test suite.",
		&proto.MessageSource{Kind: proto.SourceSupervision, ConversationID: "conv-sup"},
	)
	persistedRelay := prompts.MessageSourceText(
		"Relayed note from another thread.",
		&proto.MessageSource{Kind: proto.SourceConversation, ConversationID: "conv-peer", Title: "Peer"},
	)

	items := []proto.Item{
		{Role: "user", Kind: proto.KindText, ClientMsgID: "msg-owner-1", Text: "Fix the failing build"},
		{
			Role: "user", Kind: proto.KindText, Text: "Structured supervision check.",
			Source: &proto.MessageSource{Kind: proto.SourceSupervision, ConversationID: "conv-sup"},
		},
		{Role: "user", Kind: proto.KindText, Text: persistedSupervision},
		{Role: "user", Kind: proto.KindText, Text: persistedRelay},
		{Role: "user", Kind: proto.KindText, Text: prompts.ProtectUserMessage(persistedSupervision)},
		{Role: "user", Kind: proto.KindText, From: "reviewer", Text: "Peer review comment"},
	}

	_, _, _, turns := todohandoff.ExtractTranscript(items)
	wantSpeakers := []string{"user", "persona", "persona", "persona", "user", "agent:reviewer"}
	if len(turns) != len(wantSpeakers) {
		t.Fatalf("got %d turns, want %d: %+v", len(turns), len(wantSpeakers), turns)
	}
	for i, want := range wantSpeakers {
		if turns[i].Speaker != want {
			t.Errorf("turn %d speaker = %q, want %q (text=%q)", i, turns[i].Speaker, want, turns[i].Text)
		}
	}
}
