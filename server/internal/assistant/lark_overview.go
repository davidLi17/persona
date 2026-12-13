package assistant

import (
	"context"
	"github.com/nwverse/persona/server/internal/assistant/overviewdigest"
	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/wireids"
	"slices"
	"strings"
)

// OverviewDigestInput implements overviewdigest.Source over the same hydrated read as GET /api/v1/todos.
func (s *Service) OverviewDigestInput(ctx context.Context) (assistantwire.OverviewDigestInput, error) {
	snap, err := s.readTodoList(ctx, false)
	if err != nil {
		return assistantwire.OverviewDigestInput{}, err
	}
	rows := snap.rows
	s.decorateTodoCategories(ctx, rows)
	categoryNames := map[string]string{}
	if cats, err := s.readTodoCategorySettings(ctx); err == nil {
		for _, c := range cats.Categories {
			categoryNames[string(c.ID)] = c.Name
		}
	}
	in := assistantwire.OverviewDigestInput{
		Now:            s.todoViewNow().UTC(),
		CategoryNames:  categoryNames,
		DirectionNames: s.todoDirectionLabels(ctx, snap.settings),
		Items:          make([]assistantwire.OverviewDigestItem, 0, len(rows)),
	}
	for i := range rows {
		t := &rows[i]
		section, _ := classifyBoardSection(*t)
		item := assistantwire.OverviewDigestItem{
			ID:             assistantwire.OverviewDigestID(t.ID),
			Kind:           overviewdigest.KindForID(t.ID, t.Ask != nil),
			Title:          t.Title,
			Open:           t.DoneAt == nil,
			BoardBucket:    string(section),
			CategoryID:     t.TodoCategoryAssignment.CategoryID,
			DirectionID:    wireids.ConversationID(t.EffectiveDirectionID),
			Project:        strings.TrimSpace(t.Project),
			CreatedAt:      t.CreatedAt,
			Priority:       t.Priority,
			DueAt:          overviewdigest.TimeValue(t.DueAt),
			RemindAt:       overviewdigest.TimeValue(t.RemindAt),
			PartOf:         strings.TrimSpace(t.PartOf),
			After:          slices.Clone(t.After),
			ConversationID: wireids.ConversationID(t.ConversationID),
			Origin:         t.Origin,
		}
		if t.Ask != nil {
			if !t.Ask.AskedAt.IsZero() {
				item.WaitingSince = t.Ask.AskedAt
			}
			item.AskWaiting = true
			if why := strings.TrimSpace(t.Ask.WhyOwner); why != "" {
				item.PushLevel = overviewdigest.PushLevelForWhyOwner(why)
				item.Irreversible, item.Outward = overviewdigest.HintsFromWhyOwner(why)
			}
		} else if strings.HasPrefix(t.ID, "todo_od_") && s.outsideBackingPending(t.ID) {
			// An outside decision's backing to-do may not carry the hydrated ask in this read; the accept book
			// is the durable pending truth.
			item.AskWaiting = true
			item.Kind = assistantwire.OverviewDigestKindDecision
		}
		in.Items = append(in.Items, item)
	}
	for _, task := range s.tasksView(ctx, nil) {
		in.Tasks = append(in.Tasks, assistantwire.OverviewDigestTask{
			ID:                  assistantwire.OverviewDigestID(task.ID),
			Title:               task.Title,
			Enabled:             task.Enabled,
			DeterministicFails:  task.DeterministicFails,
			FailureBackoffUntil: task.FailureBackoffUntil,
			NextRun:             task.NextRun,
		})
	}
	return in, nil
}
