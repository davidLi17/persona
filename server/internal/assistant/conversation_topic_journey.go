package assistant

import (
	"context"
	"slices"
	"time"

	"github.com/nwverse/persona/server/internal/assistant/todo/journey"
	todoruntime "github.com/nwverse/persona/server/internal/assistant/todo/runtime"
	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/db"
)

// topicJourneyInput gathers current observations without loading the whole task graph.
func (s *Service) topicJourneyInput(ctx context.Context, todo Todo) (journey.Input, error) {
	in, err := journey.DecodeInput(todo)
	if err != nil {
		return journey.Input{}, err
	}
	in.Todo.ID, in.Todo.Title = assistantwire.TodoJourneyID(todo.ID), todo.Title
	for _, plan := range s.queueCandidatePlans(ctx) {
		if plan == nil {
			continue
		}
		for i, task := range plan.Tasks {
			if task.TodoID != todo.ID || task.Queue == nil {
				continue
			}
			in.Queue = append(in.Queue, journey.QueueItem{PlanID: assistantwire.TodoJourneyID(plan.ID), PlanUpdatedAt: plan.UpdatedAt, TaskIndex: i, TodoID: assistantwire.TodoJourneyID(task.TodoID),
				Queue: &journey.Queue{Key: task.Queue.Key, Reason: task.Queue.Reason, QueuedAt: task.Queue.QueuedAt, Blockers: slices.Clone(task.Queue.Blockers)}})
		}
	}
	if st := s.todoBlockerDB(); st != nil {
		if rows, readErr := st.ListTodoBlockersByTodo(ctx, todo.ID); readErr == nil {
			for _, row := range rows {
				in.Blockers = append(in.Blockers, journey.Blocker{ID: assistantwire.TodoJourneyID(row.ID), Kind: assistantwire.TodoJourneyBlockerKind(row.Kind), TargetRef: row.TargetRef, State: assistantwire.TodoJourneyBlockerState(row.State),
					Attempts: row.Attempts, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt, ResolvedAt: timeOrZero(row.ResolvedAt)})
			}
		}
	}
	if st, ok := s.store().(interface {
		GetTodoRecoveryState(context.Context, string) (db.TodoRecoveryState, bool, error)
	}); ok {
		if row, found, readErr := st.GetTodoRecoveryState(ctx, todo.ID); readErr == nil && found {
			in.Recovery = &journey.Recovery{MachineID: assistantwire.TodoJourneyID(row.MachineID), SessionID: assistantwire.TodoJourneyID(row.SessionID), LastActiveBootEpoch: row.LastActiveBootEpoch,
				RecoveryAttempts: row.RecoveryAttempts, LastRecoveredAt: timeOrZero(row.LastRecoveredAt), UpdatedAt: row.UpdatedAt}
		}
	}
	if st, ok := s.store().(todoDecisionLister); ok && st != nil {
		if rows, readErr := st.ListTodoDecisions(ctx, todo.ID, true); readErr == nil {
			for _, row := range rows {
				in.Decisions = append(in.Decisions, journey.Decision{ID: assistantwire.TodoJourneyID(row.ID), Question: row.Question, Choice: row.Choice, Source: row.Source, CreatedAt: row.CreatedAt})
			}
		}
	}
	todoruntime.ObserveJourneyRuns(ctx, &in, s.todoRunSessions)
	if ask, ok := s.askCopy(todo.ID); ok && (decisionOpen(&ask, todo) || s.outsideBackingPending(todo.ID)) {
		in.AskWaiting, in.AskAskedAt = true, ask.AskedAt
	} else if a, ok := s.askTodoOf(ctx, todo.ID); ok && todo.DoneAt == nil && !a.ByDefault && a.AnsweredAt.IsZero() && a.DroppedAt.IsZero() && !a.held(time.Now()) {
		in.AskWaiting, in.AskAskedAt = true, a.AskedAt
	}
	return in, nil
}

func timeOrZero(value *time.Time) time.Time {
	if value == nil {
		return time.Time{}
	}
	return value.UTC()
}
