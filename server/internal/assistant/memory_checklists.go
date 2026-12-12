package assistant

import (
	"context"
	"fmt"
	"strings"

	"github.com/nwverse/persona/server/internal/lazyre"
	"github.com/nwverse/persona/server/internal/proto"
)

var (
	independentAcceptance = lazyre.New(`(?:另派|再派|单独派|额外派|加派|另找|另开|独立|专人|单独|派人|派一个|另安排).{0,14}(?:验收|复验|验证)`)
	checklistMarker       = lazyre.New(`^\s*(?:[-*+] |\[ \]|\d+[.)、] *|清单[：:])`)
	nonRequirement        = lazyre.New(`[「」“”>"？?]|已取代|已废止|被替代|旧规则|引用|示例|本次|这次|仅限|特例|例外|安全|强制|硬性|项目要求|如果|除非|\[[xX]\]`)
	skipAcceptance        = lazyre.New(`(?:不|无须|无需|免|别|禁止|取消|停止|省去|跳过).{0,10}(?:派|验收|复验|验证)`)
)

// A checklist is a location to inspect, never a source of new decisions.
func obsoleteStep(line string, d OwnerDecision) bool {
	if len(line) > 600 || nonRequirement.MatchString(line) {
		return false
	}
	if d.Choice == "self_test" && skipAcceptance.MatchString(line) {
		return false
	}
	if d.Replaces != "" && strings.Contains(line, d.Replaces) {
		return true
	}
	if !strings.Contains(line, "合并后") && !strings.Contains(line, "合入后") {
		return false
	}
	if d.Choice == "independent" {
		return strings.Contains(line, "自测") && skipAcceptance.MatchString(line)
	}
	return independentAcceptance.MatchString(line)
}

func (c *checklistScan) inspect(text string, ref improvementRef, d OwnerDecision, listOnly bool) {
	i := 0
	for line := range strings.SplitSeq(text, "\n") {
		i++
		if len(c.conflicts) >= 3 || i > 200 {
			return
		}
		if (listOnly && !checklistMarker.MatchString(line)) || !obsoleteStep(line, d) {
			continue
		}
		at := ref
		at.Label = fmt.Sprintf("%s · 第 %d 行", ref.Label, i)
		at.Excerpt = clip(strings.TrimSpace(line), 160)
		c.conflicts = append(c.conflicts, at)
	}
}

func checkTodo(t Todo, d OwnerDecision) checklistScan {
	out := checklistScan{decision: d.ID}
	ref := improvementRef{Kind: "todo", Todo: t.ID, Label: clip(t.Title, 80)}
	out.inspect(t.Notes, ref, d, false)
	if t.Supervision != nil {
		ref.Label += " · 验收清单"
		out.inspect(strings.Join(t.Supervision.DoneWhen, "\n"), ref, d, false)
	}
	return out
}

func (s *Service) checkConversation(ctx context.Context, machine string, chat proto.Session, d OwnerDecision) checklistScan {
	scan := checklistScan{at: chat.UpdatedAt, decision: d.ID}
	ref := improvementRef{Kind: "conversation", Machine: machine, Conversation: chat.SessionID, Label: "对话清单"}
	// Conversation checklists have no project attribution. Never apply them to
	// a named project, whose task records have an explicit project slug.
	if d.Project == "" && chat.Plan != nil {
		for i, x := range chat.Plan.Items {
			if x.Status != proto.PlanStepPending && x.Status != proto.PlanStepInProgress {
				continue
			}
			step := ref
			step.Label = fmt.Sprintf("对话清单 · 第 %d 项", i+1)
			scan.inspect(x.Text, step, d, false)
		}
	}
	var page struct {
		Items []proto.Item `json:"items"`
	}
	if err := s.call(ctx, machine, DeviceSessionItems, map[string]any{"session_id": chat.SessionID, "turns": 8, "lazy_images": true}, &page); err != nil {
		return checklistScan{}
	}
	for _, it := range page.Items {
		if it.FullSize > 0 || it.Wake || it.Injected != nil || it.Source != nil || it.Task != nil || it.Compact != nil || it.ToolUseID != "" || it.From != "" {
			continue
		}
		msg, ok := extensionMessage(it)
		if !ok {
			continue
		}
		location := ref
		location.Item, location.Seq = it.ID, it.Seq
		if it.Role == "user" {
			text := ownerMessageText(it)
			if text == "" {
				continue
			}
			if d.Conversation == chat.SessionID && d.MessageID != "" && it.ClientMsgID == d.MessageID && strings.Contains(text, d.Quote) {
				location.Label = "本人原话"
				scan.source = &location
				continue
			}
			msg.Text = text
		}
		if d.Project == "" {
			scan.inspect(msg.Text, location, d, true)
		}
	}
	return scan
}
