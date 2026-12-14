package node

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/nwverse/persona/server/internal/proto"
)

// The child is this test executable, so the CLI check also runs natively on Windows.
func init() {
	raw := os.Getenv("NODE_TEST_LARK_CARD_CLI")
	if raw == "" {
		return
	}
	args := os.Args[1:]
	at := slices.Index(args, "api")
	if at < 0 || len(args) != at+5 || args[at+1] != "GET" || !slices.Equal(args[at+3:], []string{"--as", "user"}) {
		os.Exit(21)
	}
	var replies map[string]string
	if json.Unmarshal([]byte(raw), &replies) != nil {
		os.Exit(22)
	}
	reply, ok := replies[args[at+2]]
	if !ok {
		os.Exit(23)
	}
	_, _ = os.Stdout.WriteString(reply)
	os.Exit(0)
}

func TestLarkCardCLIShapes(t *testing.T) {
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	reply := larkCall{Gate: -1, Method: "POST", Path: "/messages/om_1/replies", Body: `{"text":"yes"}`}
	send := larkCall{Gate: -1, Method: "POST", Path: "/conversations/oc_1/messages", Body: `{"text":"hello"}`}
	item := `{"message_id":"om_1","chat_id":"oc_1","thread_id":"omt_1","sender":{"id":"ou_1"},"body":{"content":"{\"text\":\"Ship Friday?\"}"}}`
	for _, tt := range []struct {
		name          string
		call          larkCall
		message, chat string
		want          larkCardContext
	}{
		{"enveloped reply", reply, `{"ok":true,"identity":"user","data":{"items":[{"message_id":"om_other"},` + item + `]}}`, `{"ok":true,"identity":"user","data":{"name":"Release Room"}}`, larkCardContext{OK: true, Chat: "Release Room", ReplyText: "Ship Friday?", InTopic: true}},
		{"bare reply", reply, `{"items":[` + item + `]}`, `{"name":"Release Room"}`, larkCardContext{OK: true, Chat: "Release Room", ReplyText: "Ship Friday?", InTopic: true}},
		{"legacy reply", reply, `{"message":{"chat_id":"oc_1","sender":{"name":"Example User"},"body":{"content":"{\"text\":\"Ship Friday?\"}"}}}`, `{"chat":{"name":"Release Room"}}`, larkCardContext{OK: true, Chat: "Release Room", ReplySender: "Example User", ReplyText: "Ship Friday?"}},
		{"send", send, "", `{"ok":true,"data":{"name":"Release Room"}}`, larkCardContext{OK: true, Chat: "Release Room"}},
		{"other message", reply, `{"data":{"items":[{"message_id":"om_other"}]}}`, "", larkCardContext{}},
		{"deleted", reply, `{"data":{"items":[{"message_id":"om_1","deleted":true}]}}`, "", larkCardContext{}},
		{"unsafe chat", reply, `{"data":{"items":[{"message_id":"om_1","chat_id":"../secret","body":{"content":"{\"text\":\"hi\"}"}}]}}`, "", larkCardContext{}},
		{"unreadable", reply, `not-json`, "", larkCardContext{}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			data, _ := json.Marshal(map[string]string{"/open-apis/im/v1/messages/om_1": tt.message, "/open-apis/im/v1/chats/oc_1": tt.chat})
			t.Setenv("NODE_TEST_LARK_CARD_CLI", string(data))
			cfg := proto.AssistantLark{CLI: &proto.LarkCLI{Bin: bin, Profile: "example"}}
			got := larkContextFromCLI(context.Background(), &Node{}, cfg, tt.call)
			if got != tt.want {
				t.Fatalf("context = %+v, want %+v", got, tt.want)
			}
		})
	}
}
