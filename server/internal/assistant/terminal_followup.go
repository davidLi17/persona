package assistant

import (
	"context"
	"fmt"
	"time"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/proto"
)

const terminalFollowupTool = "terminal_followup"

func (s *Service) runTerminalFollowup(ctx context.Context, t Task, run ScheduleRun, due, now time.Time, manual bool) (proto.Session, error) {
	run.MachineID, run.SessionID, run.Conversation = t.MachineID, t.SessionID, "source"
	run.ID = "run_" + randomHex(12)
	t.promptRunID = run.ID
	text := s.directionTaskPrompt(ctx, t, due, now, s.location(ctx), manual, s.kbReady(ctx))
	id := fmt.Sprintf("terminal-followup:%s:%d", t.ID, due.UnixNano())
	row, known := s.nodeSession(t.MachineID, t.SessionID)
	queued := known && (row.Status == proto.StatusWorking || row.Starting)
	var sendErr error
	if !queued {
		sendErr = s.sendTerminal(ctx, t.MachineID, t.SessionID, t.TerminalInstance, text, id, taskMessageSource(t))
		queued = errCode(sendErr) == "terminal_instance_busy"
	}
	if queued {
		msg := relayMsg{From: t.ID, FromTitle: t.label(), Tool: terminalFollowupTool, Text: text, At: now, OnceID: id, TerminalInstance: t.TerminalInstance, TargetMachine: t.MachineID}
		if s.queueRelay(t.SessionID, msg) == 0 {
			return s.failTaskRun(ctx, t, run, localTerminalRefusal(), false)
		}
		run.Status, run.Phase = runUnknown, assistantwire.ScheduleUnconfirmed // the queued relay has no scheduled turn to watch
		run.ConversationReason = "source_busy_queued"
		s.recordRun(run)
		s.publish(ctx)
		return proto.Session{MachineID: t.MachineID, SessionID: t.SessionID}, nil
	}
	if sendErr != nil {
		return s.failSourceTaskRun(ctx, t, run, sendErr)
	}
	row, _ = s.nodeSession(t.MachineID, t.SessionID)
	run.Execution = &TaskExecution{MachineID: t.MachineID, Launcher: row.Launcher, Model: row.Model, Effort: row.Effort, Agent: row.Agent, Cwd: row.Cwd, PermissionMode: row.PermissionMode}
	machine, _ := s.device(ctx, t.MachineID)
	s.startScheduledRunTracked(run, t, &machine, nil)
	return proto.Session{MachineID: t.MachineID, SessionID: t.SessionID}, nil
}
