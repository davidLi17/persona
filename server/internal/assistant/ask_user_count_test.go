package assistant

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/jsonsubset"
)

func TestAskUserQuestionCount(t *testing.T) {
	tools := toolsNamed([]string{"ask_user"})
	if len(tools) != 1 {
		t.Fatalf("expected ask_user tool, got %d", len(tools))
	}
	schema, err := jsonsubset.Compile(tools[0].InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{0, 1, 2, 3, 4, 5, 6} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			questions := make([]map[string]any, n)
			for i := range questions {
				questions[i] = map[string]any{"question": fmt.Sprintf("Question %d?", i), "options": []map[string]string{{"label": "A"}, {"label": "B"}}}
			}
			args := map[string]any{"questions": questions, "decision_scope": "internal"}
			raw, err := json.Marshal(args)
			if err != nil {
				t.Fatal(err)
			}
			_, _, _, parseErr := parseAskUserArgs(raw, time.Now())
			want := n >= 1 && n <= 5
			if got := parseErr == nil; got != want {
				t.Errorf("server accepted = %v, error = %v", got, parseErr)
			}
			value, err := jsonsubset.Decode(raw)
			if err != nil {
				t.Fatal(err)
			}
			if got := jsonsubset.Validate(schema, value) == ""; got != want {
				t.Errorf("schema accepted = %v", got)
			}
		})
	}
	for _, n := range []int{1, 2, 4, 5} {
		options := make([]map[string]string, n)
		for i := range options {
			options[i] = map[string]string{"label": fmt.Sprint(i)}
		}
		args := map[string]any{"questions": []any{map[string]any{"question": "Question?", "options": options}}}
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		value, err := jsonsubset.Decode(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got, want := jsonsubset.Validate(schema, value) == "", n >= 2 && n <= 4; got != want {
			t.Errorf("schema accepted %d options = %v", n, got)
		}
	}
}
