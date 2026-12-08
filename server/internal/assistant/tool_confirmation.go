package assistant

import (
	"context"
	"encoding/json"
	"time"

	"github.com/nwverse/persona/server/internal/devicewire"
	"github.com/nwverse/persona/server/internal/proto"
)

type toolConfirmationCallKey struct{}

// toolConfirmationCall exists only during one attested MCP call. It is never read from tool arguments or restored
// for a retained operation. Cards may render different input from the original call (settings and schedules do).
type toolConfirmationCall struct {
	machine, session, tool string
	live                   <-chan struct{}
}

func withToolConfirmationCall(ctx context.Context, machine, session, tool string, args json.RawMessage, assistant bool, origin string) (context.Context, func()) {
	call := toolConfirmationCall{}
	live := make(chan struct{})
	proof := devicewire.SourcePermissionFrom(ctx)
	if assistant && (origin == "" || origin == OriginUser) && proof.Class == "bypass" && proof.Matches(session, tool, args) {
		call = toolConfirmationCall{machine: machine, session: session, tool: tool, live: live}
	}
	return context.WithValue(ctx, toolConfirmationCallKey{}, call), func() { close(live) }
}

// fullAccessToolConfirmation skips only Persona's permission cards for a proven local, owner-started Assistant
// conversation. Every missing fact keeps the existing card flow, including inferred/backfilled origins.
func (s *Service) fullAccessToolConfirmation(ctx context.Context, ix proto.Interaction) (proto.Resolution, bool) {
	if ctx.Err() != nil || !s.hello(ctx).Assistant.ToolConfirmation.FullAccessAutoApprove ||
		ix.Kind != proto.IxPermission || reservedCard(ix) || secretOrForm(ix) || proto.InternalMaintenanceApproval(ix) ||
		(!ix.ExpiresAt.IsZero() && !time.Now().Before(ix.ExpiresAt)) {
		return proto.Resolution{}, false
	}
	call, ok := ctx.Value(toolConfirmationCallKey{}).(toolConfirmationCall)
	if !ok || call.live == nil || call.session == "" || call.session != ix.SessionID || !s.sameMachine(call.machine, ix.MachineID) {
		return proto.Resolution{}, false
	}
	select {
	case <-call.live:
		return proto.Resolution{}, false
	default:
	}
	tool := call.tool
	switch tool {
	case "task_complete":
		tool = "todo_complete"
	case "task_reopen":
		tool = "todo_reopen"
	}
	if tool != ix.ToolName {
		return proto.Resolution{}, false
	}
	machine := call.machine
	if caller, ok := ctx.Value(logicalAuthenticatedKey{}).(logicalAuthenticated); ok {
		if !caller.current() || caller.Machine != call.machine || caller.Session != call.session {
			return proto.Resolution{}, false
		}
		machine = caller.PhysicalMachine
	}
	d, ok := s.device(ctx, machine)
	// Link also carries native local Assistant processes. The call-bound bypass proof above, not the transport
	// kind alone, establishes eligibility; a remote runtime without that proof keeps its permission card.
	if !ok || (d.Kind != "local" && d.Kind != "link") {
		return proto.Resolution{}, false
	}
	s.origins.mu.Lock()
	known := s.originsLocked(ctx)
	o := s.origins.m[call.session]
	ownerStarted := known && o != nil && o.By == originByStart && o.Origin == OriginUser && o.Ref == "" && o.Ext == "" &&
		s.sameMachine(o.MachineID, call.machine)
	s.origins.mu.Unlock()
	if !ownerStarted || s.isBackgroundSession(ctx, call.session) || s.isRoom(call.session) {
		return proto.Resolution{}, false
	}
	if _, guest, err := s.guestOf(ctx, call.machine, call.session); err != nil || guest {
		return proto.Resolution{}, false
	}
	row, present := s.session(ctx, call.machine, call.session)
	if !present || !row.Assistant || row.PaneID != "" || spaceOf(row) != "" ||
		(row.Manager != "" && row.Manager != s.id) || row.OpenedBy != "" || row.OriginRef != "" ||
		(row.Origin != "" && row.Origin != OriginUser) {
		return proto.Resolution{}, false
	}
	if spaces, err := s.readNotedSpaces(ctx, []string{call.session}); err != nil || spaces[call.session] != "" {
		return proto.Resolution{}, false
	}
	sc, err := s.lockedSchedule(ctx)
	if err != nil {
		return proto.Resolution{}, false
	}
	scheduled := false
	for _, task := range sc.tasks {
		if task.RunSessionID == call.session {
			scheduled = true
			break
		}
	}
	sc.mu.Unlock()
	if scheduled || ctx.Err() != nil {
		return proto.Resolution{}, false
	}
	allow := true
	return proto.Resolution{Allow: &allow, Remembered: true, SelectedSender: ix.DefaultSender,
		Reason: "manager.json assistant.tool_confirmation.full_access_auto_approve"}, true
}
