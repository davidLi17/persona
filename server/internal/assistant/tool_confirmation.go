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
	enabled := s.hello(ctx).Assistant.ToolConfirmation.FullAccessAutoApprove
	deny := func(reason string) (proto.Resolution, bool) {
		if ix.ToolName == "persona_settings" {
			proof := devicewire.SourcePermissionFrom(ctx)
			s.logf("🚀lhg[full_access][工具确认] session=%s tool=%s enabled=%t approved=false reason=%s proof_class=%s proof_valid=%t", ix.SessionID, ix.ToolName, enabled, reason, proof.Class, proof.Valid())
		}
		return proto.Resolution{}, false
	}
	if ctx.Err() != nil || !enabled ||
		ix.Kind != proto.IxPermission || reservedCard(ix) || secretOrForm(ix) || proto.InternalMaintenanceApproval(ix) ||
		(!ix.ExpiresAt.IsZero() && !time.Now().Before(ix.ExpiresAt)) {
		return deny("configuration_or_card")
	}
	call, ok := ctx.Value(toolConfirmationCallKey{}).(toolConfirmationCall)
	if !ok || call.live == nil || call.session == "" || call.session != ix.SessionID || !s.sameMachine(call.machine, ix.MachineID) {
		return deny("missing_call_proof_or_identity")
	}
	select {
	case <-call.live:
		return deny("call_ended")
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
		return deny("different_tool")
	}
	machine := call.machine
	if caller, ok := ctx.Value(logicalAuthenticatedKey{}).(logicalAuthenticated); ok {
		if !caller.current() || caller.Machine != call.machine || caller.Session != call.session {
			return deny("logical_caller")
		}
		machine = caller.PhysicalMachine
	}
	d, ok := s.device(ctx, machine)
	// Link also carries native local Assistant processes. The call-bound bypass proof above, not the transport
	// kind alone, establishes eligibility; a remote runtime without that proof keeps its permission card.
	if !ok || (d.Kind != "local" && d.Kind != "link") {
		return deny("node_kind")
	}
	main, mainKnown := s.knownMain(ctx)
	isMain := mainKnown && main != "" && main == call.session
	s.origins.mu.Lock()
	known := s.originsLocked(ctx)
	o := s.origins.m[call.session]
	ownerStarted := known && o != nil && o.By == originByStart && o.Origin == OriginUser && o.Ref == "" && o.Ext == "" &&
		s.sameMachine(o.MachineID, call.machine)
	// The current main conversation is positively identified by saved settings,
	// including one whose old origin record was backfilled before this policy existed.
	ownerStarted = ownerStarted || known && isMain && (o == nil || o.Ext == "" && o.Ref == "" && o.Origin == OriginUser)
	s.origins.mu.Unlock()
	if !ownerStarted || s.isBackgroundSession(ctx, call.session) || s.isRoom(call.session) {
		return deny("conversation_origin_or_background")
	}
	if _, guest, err := s.guestOf(ctx, call.machine, call.session); err != nil || guest {
		return deny("guest")
	}
	row, present := s.session(ctx, call.machine, call.session)
	if !present || !row.Assistant || row.PaneID != "" || spaceOf(row) != "" ||
		(row.Manager != "" && row.Manager != s.id) || row.OpenedBy != "" || row.OriginRef != "" ||
		(row.Origin != "" && row.Origin != OriginUser) {
		return deny("session_scope")
	}
	if spaces, err := s.readNotedSpaces(ctx, []string{call.session}); err != nil || spaces[call.session] != "" {
		return deny("noted_space")
	}
	sc, err := s.lockedSchedule(ctx)
	if err != nil {
		return deny("schedule_unavailable")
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
		return deny("scheduled_or_cancelled")
	}
	allow := true
	if ix.ToolName == "persona_settings" {
		s.logf("🚀lhg[full_access][工具确认] session=%s tool=%s enabled=true approved=true main=%t", ix.SessionID, ix.ToolName, isMain)
	}
	return proto.Resolution{Allow: &allow, Remembered: true, SelectedSender: ix.DefaultSender,
		Reason: "manager.json assistant.tool_confirmation.full_access_auto_approve"}, true
}
