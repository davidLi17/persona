package assistant

import (
	"context"
	"errors"
)

// A side's recorded source limits the tools it can use. Calls, permission proofs,
// approval cards and task supervision always keep the side's own identity.

// asideParent is the conversation side chat id was opened from (its origin_ref), when id is one.
func (s *Service) asideParent(ctx context.Context, machine, id string) (parent string, aside, known bool) {
	if id == "" {
		return "", false, true
	}
	b := &s.origins
	b.mu.Lock()
	defer b.mu.Unlock()
	if !s.originsLocked(ctx) {
		return "", false, false
	}
	o := b.m[id]
	if o == nil || o.Origin != OriginAside {
		return "", false, true
	}
	if machine != "" && o.MachineID != "" && !s.sameMachine(machine, o.MachineID) {
		return "", false, false
	}
	return o.Ref, true, true
}

// isAside: conversation id is a side chat as far as the book tells (false while it cannot be read; the tool policy
// above treats that case on its own).
func (s *Service) isAside(ctx context.Context, id string) bool {
	_, aside, _ := s.asideParent(ctx, "", id)
	return aside
}

// asideAuthority uses only the manager's recorded source, never a parent supplied by the model. Unregistered sides
// and unreadable origins wait for recovery instead of acting as independent assistants.
func (s *Service) asideAuthority(ctx context.Context, machine, session, originHint string) (string, bool, error) {
	parent, aside, known := s.asideParent(ctx, machine, session)
	if !known || !aside && (originHint == OriginAside || toolSetOf(ctx) == "aside") {
		return "", false, errors.New("the side chat's source could not be verified")
	}
	if !aside {
		return session, false, nil
	}
	if parent == "" || parent == session {
		return "", false, errors.New("the side chat has no valid source conversation")
	}
	if _, nested, readable := s.asideParent(ctx, machine, parent); !readable || nested {
		return "", false, errors.New("the side chat's source is unavailable")
	}
	if err := s.conversationAvailable(ctx, machine, parent); err != nil {
		return "", false, err
	}
	// A recorded relationship is not a substitute for a live assistant identity.
	side, ok := s.callerSpaceSession(ctx, machine, session)
	source, found := s.session(ctx, machine, parent)
	if !ok || !found || !side.Assistant || !source.Assistant || side.PaneID != "" || source.PaneID != "" ||
		side.IsDeleted() || side.Archived || source.IsDeleted() || runSpace(side) != runSpace(source) {
		return "", false, errors.New("the side chat and its source could not be verified in the same space")
	}
	return parent, true, nil
}
