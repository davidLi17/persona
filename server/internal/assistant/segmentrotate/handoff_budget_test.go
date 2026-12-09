package segmentrotate

import (
	"github.com/nwverse/persona/server/internal/textfmt"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestHandoffPreservesDenseMultibyteCheckpoint(t *testing.T) {
	summary := strings.Repeat("任务要求与验收条件。", 700)
	if len(summary) <= 12000 || len(summary) > SummaryMaxBytes {
		t.Fatal("invalid checkpoint size")
	}
	_, _, got, _, partial := BoundHandoff("codex", "model", summary, nil, false)
	if got != summary || partial {
		t.Fatal("checkpoint was truncated")
	}
	rendered := RenderBoundedHandoff("zh-Hans", "codex", "model", summary, nil, false, "continue")
	if !strings.Contains(rendered, summary) || !utf8.ValidString(rendered) {
		t.Fatal("rendered checkpoint was lost")
	}
	if SummaryMaxBytes != textfmt.HandoffSummaryMaxBytes || len(rendered) > BlockMaxBytes {
		t.Fatal("inconsistent handoff budget")
	}
}
