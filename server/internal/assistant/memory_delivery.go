package assistant

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/lazyre"
	"github.com/nwverse/persona/server/internal/proto"
)

type testRunKey struct {
	todo, machine, session string
	linked, done           time.Time
}

var (
	testCommand     = lazyre.New(`^(?:go (?:-C \S+ )?test|(?:npm|pnpm|bun|yarn) (?:run )?test|(?:python3? -m )?pytest|cargo test|dotnet test|(?:npx )?vitest run)(?: |$)`)
	extraAcceptance = lazyre.New(`(?:独立验收|单独验收|合并后.{0,8}(?:复验|验收|验证)|另派.{0,8}验收)`)
)

// Only owner-authored task instructions can exempt an assignment. A worker's
// note, report or rationale never grants an exception.
func acceptanceOverride(t Todo) bool {
	override := func(text string) bool {
		return !skipAcceptance.MatchString(text) && independentAcceptance.MatchString(text)
	}
	if b := t.Brief; b != nil {
		if q := b.Request; b.StartedBy == briefByOwner && q != nil && !q.Part && len(q.Via) == 0 && override(q.Text) {
			return true
		}
		for _, e := range b.Log {
			if e.Approval != nil && override(e.Approval.Text) {
				return true
			}
		}
	}
	if t.Supervision != nil {
		for _, x := range t.Supervision.OwnerWork {
			if x.Instruction != nil && override(x.Instruction.Excerpt) {
				return true
			}
		}
	}
	return false
}

func taskEvidence(t Todo, what string) improvementRef {
	return improvementRef{Kind: "todo", Todo: t.ID, Label: clip(t.Title, 80) + " · " + what}
}

func completeDelivery(t Todo) bool {
	b := t.Brief
	if t.DoneAt == nil || t.Cancelled() || t.Delivery.held() || b == nil || b.Reconstructed || b.Result == nil || b.Result.Todo != t.ID ||
		b.Result.Verdict != reviewAccepted || len(b.Criteria) == 0 || b.Result.At.Before(t.CreatedAt) ||
		(t.ReopenedAt != nil && b.Result.At.Before(*t.ReopenedAt)) {
		return false
	}
	for _, c := range b.Criteria {
		if !slices.ContainsFunc(b.Result.Criteria, func(k BriefCriterion) bool {
			return k.Criterion == c && k.State == criterionMet && strings.TrimSpace(k.Evidence) != ""
		}) {
			return false
		}
	}
	return true
}

func linkedAcceptance(t, x Todo) bool {
	return t.ID != x.ID && (x.PartOf == t.ID || slices.Contains(x.After, t.ID) || x.PRURL == t.PRURL) &&
		(extraAcceptance.MatchString(x.Title) || strings.HasPrefix(x.Title, "验收")) && !skipAcceptance.MatchString(x.Title)
}

// Newest comparable delivery wins, including an incomplete one. Matching a
// word in a report is not a merge, an assignment or a passing test.
func (s *Service) checkDelivery(ctx context.Context, d OwnerDecision, tasks []Todo, row *improvement, prev, next *improvementCache, scan bool) {
	for _, t := range tasks {
		if !t.CreatedAt.After(d.At) || t.Project != d.Project || t.Cancelled() || t.StartError != "" || t.StageKind == "general" ||
			t.Brief != nil && t.Brief.WorkModeNow == assistantwire.WorkModeResearch ||
			extraAcceptance.MatchString(t.Title) || acceptanceOverride(t) {
			continue
		}
		if t.PRURL == "" || t.PRStatus == nil || t.PRStatus.URL != t.PRURL || t.PRStatus.State != "merged" {
			if t.StageKind == "code" && (t.PRURL != "" || t.Stage == "merge") {
				row.Evidence = []improvementRef{taskEvidence(t, "待核对合并记录")}
				return
			}
			continue
		}
		merged := t.PRStatus.terminalAt
		if merged.IsZero() {
			merged = t.PRStatus.CheckedAt
		}
		if merged.Before(t.CreatedAt) {
			continue
		}
		row.Evidence = []improvementRef{taskEvidence(t, "已合并，待核对交付")}
		if t.DoneAt == nil {
			return
		}
		var dev []TodoAgent
		var reviewer *TodoAgent
		for _, a := range t.Agents {
			if a.StartError != "" || a.SessionID == "" || a.MachineID == "" || a.LinkedAt.Before(t.CreatedAt) {
				return
			}
			if a.Source == sourceReview {
				if !a.LinkedAt.Before(merged) {
					reviewer = &a
				}
				continue
			}
			dev = append(dev, a)
		}
		if len(dev) == 0 {
			return
		}
		isDeveloper := func(a TodoAgent) bool {
			return slices.ContainsFunc(dev, func(w TodoAgent) bool { return w.MachineID == a.MachineID && w.SessionID == a.SessionID })
		}
		if reviewer != nil && !isDeveloper(*reviewer) {
			row.Status = "recurred"
			row.Evidence = []improvementRef{taskEvidence(t, "合并后已关联独立验收人员")}
			return
		}
		for _, x := range tasks {
			if !x.CreatedAt.After(d.At) || !linkedAcceptance(t, x) || x.Project != t.Project || x.Cancelled() || x.StartError != "" {
				continue
			}
			if acceptanceOverride(x) {
				return
			}
			for _, a := range x.Agents {
				if a.SessionID == "" || a.MachineID == "" || a.StartError != "" || a.LinkedAt.Before(merged) {
					continue
				}
				if isDeveloper(a) {
					continue
				}
				row.Status = "recurred"
				row.Evidence = []improvementRef{taskEvidence(t, "已合并"), taskEvidence(x, "另派验收")}
				return
			}
			return // linked plan without a confirmed dispatch
		}
		if len(dev) != 1 || !completeDelivery(t) || dev[0].LinkedAt.After(*t.DoneAt) || !s.sameMachine(dev[0].MachineID, next.machine) {
			return
		}
		a := dev[0]
		key := testRunKey{t.ID, a.MachineID, a.SessionID, a.LinkedAt, *t.DoneAt}
		proof, seen := prev.tests[key]
		if scan && !seen {
			// Read only the linked developer's recent turn, once per completed
			// run. A missing transcript stays unknown and may be retried.
			session, ok := s.session(ctx, a.MachineID, a.SessionID)
			if !ok || session.Assistant || session.IsDeleted() || runSpace(session) != "" {
				return
			}
			items, _, ok := s.workerTurnPage(ctx, a.MachineID, a.SessionID, 0)
			if !ok || len(items) == 0 {
				return
			}
			proof = passedTest(items, a.LinkedAt, *t.DoneAt)
		}
		next.tests[key] = proof
		if proof != "" {
			row.Status = "applied"
			ref := taskEvidence(t, "开发者自测通过，已交付")
			ref.Excerpt = proof
			row.Evidence = []improvementRef{ref}
		}
		return
	}
}

// Keep only the test runner name, never arguments, environment or command output.
func passedTest(items []proto.Item, start, end time.Time) string {
	calls := map[string]string{}
	var passed string
	for _, it := range items {
		if it.ToolUseID == "" || it.TS.Before(start) || it.TS.After(end) {
			continue
		}
		if it.Kind == proto.KindToolUse && commandTool(it.ToolName) {
			cmd := bashCommand(it.ToolInput)
			if strings.ContainsAny(cmd, ";&|\n\r\x60<>") {
				continue
			}
			if hit := testCommand.Regexp().FindString(cmd); hit != "" {
				if strings.HasPrefix(hit, "go -C ") {
					hit = "go test"
				}
				calls[it.ToolUseID] = strings.TrimSpace(hit)
			}
		}
		if name := calls[it.ToolUseID]; name != "" && it.Kind == proto.KindToolResult {
			passed = ""
			if !it.IsError && it.Outcome != nil && it.Outcome.Status == proto.OutcomeOK && (it.Outcome.ExitCode == nil || *it.Outcome.ExitCode == 0) {
				passed = name
			}
		}
	}
	return passed
}
