package journey

import (
	"cmp"
	"strings"
	"time"

	"github.com/nwverse/persona/server/internal/assistantwire"
)

// Build projects only the events and action used by a linked topic.
func Build(in Input) assistantwire.TodoJourney {
	events := appendRuns(legacyEvents(in), in.Todo.Agents)
	sortEvents(events)
	out := assistantwire.TodoJourney{NextAction: nextAction(in, runCounts(in.Todo.Agents))}
	for _, e := range events {
		out.Events = append(out.Events, assistantwire.TodoJourneyEvent{At: e.legacy.At, Code: assistantwire.TodoJourneyEventCode(e.legacy.Kind), Ref: e.legacy.Ref})
	}
	return out
}

func appendRuns(events []synthesized, agents []Agent) []synthesized {
	for _, agent := range agents {
		params := assistantwire.TodoJourneyEventParams{MachineID: agent.MachineID, SessionID: agent.SessionID, Error: assistantwire.TodoJourneyError(strings.TrimSpace(string(agent.StartError)))}
		key := string(agent.MachineID) + "/" + string(agent.SessionID)

		if !agent.LinkedAt.IsZero() {
			code, summary := assistantwire.TodoJourneyEventRunStarted, ""
			if strings.TrimSpace(string(agent.StartError)) != "" {
				code = assistantwire.TodoJourneyEventRunFailed
			}
			e := event("run:"+key+":started", agent.LinkedAt, assistantwire.TodoJourneyCategoryRun, code, summary, params)
			e.legacy.Ref = agentRef(string(agent.MachineID), string(agent.SessionID))
			events = append(events, e)
		}
		if !agent.ReleasedAt.IsZero() {
			e := event("run:"+key+":finished", agent.ReleasedAt, assistantwire.TodoJourneyCategoryRun, assistantwire.TodoJourneyEventRunFinished, "", params)
			e.legacy.Ref = agentRef(string(agent.MachineID), string(agent.SessionID))
			events = append(events, e)
		}
	}
	return events
}

func runCounts(agents []Agent) assistantwire.TodoJourneyRunCounts {
	out := assistantwire.TodoJourneyRunCounts{Total: len(agents)}
	for _, agent := range agents {
		switch {
		case strings.TrimSpace(string(agent.StartError)) != "":
			out.Failed++
		case !agent.DismissedAt.IsZero():
			// A dismissed link is retained history, neither an active run nor evidence of success.
		case !agent.ReleasedAt.IsZero():
			out.Succeeded++ // Released without a start error is a cleanly completed run link, not a task-level acceptance claim.
		default:
			out.Unreleased++
			if agent.ObservedActive {
				out.Active++
			}
		}
	}
	return out
}

func latestReview(sv *Supervision) *Review {
	if sv == nil || len(sv.Reviews) == 0 {
		return nil
	}
	return &sv.Reviews[len(sv.Reviews)-1]
}

func firstTime(values ...time.Time) time.Time {
	for _, value := range values {
		if !value.IsZero() {
			return value
		}
	}
	return time.Time{}
}

func actionAge(now, since time.Time) int64 {
	if now.IsZero() || since.IsZero() || now.Before(since) {
		return 0
	}
	return int64(now.Sub(since) / time.Second)
}

func action(action assistantwire.TodoJourneyAction, reason assistantwire.TodoJourneyReason, target assistantwire.TodoJourneyTarget, since time.Time, now time.Time, ref string) assistantwire.TodoJourneyNextAction {
	return assistantwire.TodoJourneyNextAction{Action: action, Reason: reason, Target: target, Since: since, AgeSeconds: actionAge(now, since), Ref: ref}
}

func earliestActiveBlocker(rows []Blocker) (Blocker, bool) {
	var found Blocker
	ok := false
	for _, row := range rows {
		if row.State != "active" {
			continue
		}
		if !ok || cmp.Or(firstTime(row.CreatedAt, row.UpdatedAt).Compare(firstTime(found.CreatedAt, found.UpdatedAt)), strings.Compare(string(row.ID), string(found.ID))) < 0 {
			found, ok = row, true
		}
	}
	return found, ok
}
