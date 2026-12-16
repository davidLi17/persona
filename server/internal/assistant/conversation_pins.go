package assistant

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/nwverse/persona/server/internal/apierr"
	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/i18n"
)

const conversationPinLimit = 50

type conversationPin struct {
	ConversationID string `json:"conversation_id"`
	MachineID      string `json:"machine_id"`
}

func (v Settings) hasConversationPin(id string) bool {
	return slices.ContainsFunc(v.PinnedConversations, func(p conversationPin) bool { return p.ConversationID == id })
}

func (v *Settings) removeConversationPin(id string) bool {
	if !v.hasConversationPin(id) {
		return false
	}
	v.PinnedConversations = slices.DeleteFunc(slices.Clone(v.PinnedConversations), func(p conversationPin) bool { return p.ConversationID == id })
	return true
}

func (v *Settings) pinNewLeader(id, machine string) bool {
	if v.ConversationPinsMigrated && len(v.PinnedConversations) < conversationPinLimit && !v.hasConversationPin(id) {
		v.PinnedConversations = append([]conversationPin{{id, machine}}, v.PinnedConversations...)
		return true
	}
	return false
}

// Called under prefs.change. Save the marker even for an empty list: an explicit
// unpin, including the last one, must survive subsequent profile reads and writes.
func (s *Service) initializeConversationPins(ctx context.Context, v *Settings) error {
	if v.ConversationPinsMigrated {
		return nil
	}
	inactive, err := s.inactiveDirectionLeaders(ctx, v.Leaders)
	if err != nil {
		return err
	}
	cfg := s.effective(ctx, *v)
	v.PinnedConversations = slices.Clone(v.PinnedConversations)
	for _, id := range v.Leaders {
		if id == "" || id == v.Main || id == v.BackgroundSupervisor || slices.Contains(inactive, id) || v.hasConversationPin(id) {
			continue
		}
		d, _, loaded := s.directionSnapshot(ctx, id)
		if !loaded {
			return errDirectionUnavailable
		}
		if d.Outside != nil {
			continue
		}
		machine := s.directionMachine(ctx, cfg, id)
		if machine == "" {
			return errDirectionUnavailable
		}
		v.PinnedConversations = append(v.PinnedConversations, conversationPin{id, machine})
	}
	v.ConversationPinsMigrated = true
	return nil
}

func (s *Service) supportsConversationPins(r *http.Request) bool {
	return s.store() != nil && fullRole(r) && r.Header.Get(assistantwire.ExtensionHeader) == "" &&
		r.Header.Get(assistantwire.ConversationPinsHeader) == "1" && r.URL.Query().Get("space") == ""
}

func (s *Service) projectConversationPins(r *http.Request, out *assistantView, cfg Settings) {
	if !s.supportsConversationPins(r) || !cfg.ConversationPinsMigrated {
		return
	}
	out.ConversationPinsSupported, out.ConversationPinsOrthogonal = true, true
	for _, pin := range cfg.PinnedConversations {
		if pin.ConversationID != cfg.Main && pin.ConversationID != cfg.BackgroundSupervisor {
			out.PinnedConversations = append(out.PinnedConversations, pin)
		}
	}
}

var (
	errPinRole     = i18n.Err("assistant-conversations.pin_role")
	errPinFull     = i18n.Err("assistant-conversations.pin_limit")
	errPinMissing  = errors.New("conversation not found")
	errPinArchived = errors.New("conversation archived")
	errPinDeleted  = errors.New("conversation deleted")
)

// session goes through fleetSessionRow, which supplies the manager's Assistant
// classification even if the raw device inventory omitted that bit (#31874).
func (s *Service) pinMachine(ctx context.Context, cfg Settings, id string) (string, error) {
	rows, err := s.archiveSnapshot(ctx)
	if err != nil {
		return "", err
	}
	if rows[id] != nil {
		return "", errPinArchived
	}
	for _, machine := range s.conversationLookupMachines(ctx, cfg, id) {
		if machine == "" {
			continue
		}
		if _, deleted, err := s.deletedConversation(ctx, machine, id); err != nil {
			return "", err
		} else if deleted {
			return "", errPinDeleted
		}
		c, ok := s.session(ctx, machine, id)
		if !ok || c.SessionID != id {
			continue
		}
		if !c.Assistant || c.Origin == OriginMeeting || isMeetingRoomCwd(c.Cwd) || s.isGuest(ctx, machine, id) {
			continue
		}
		if space, known := s.conversationRowSpace(ctx, c); !known || space != "" {
			continue
		}
		if c.IsDeleted() {
			return "", errPinDeleted
		}
		if c.Archived {
			return "", errPinArchived
		}
		return machine, nil
	}
	return "", errPinMissing
}

func (s *Service) conversationPinsChanged(ctx context.Context) {
	s.broadcastEvent(context.WithoutCancel(ctx), assistantwire.SettingsChangedEvent{
		Type: assistantwire.SettingsChangedEventType, Manager: assistantwire.ManagerID(s.managerIdentity()),
	})
}

func (s *Service) conversationPinRoutes() {
	for method, on := range map[string]bool{"POST": true, "DELETE": false} {
		s.handle(method+" /api/v1/assistant/conversations/{id}/pin", func(w http.ResponseWriter, r *http.Request) {
			if !fullRole(r) || r.Header.Get(assistantwire.ExtensionHeader) != "" {
				apierr.Write(w, http.StatusForbidden, i18n.Err("assistant-model_pick.err_role"))
				return
			}
			id, ctx := r.PathValue("id"), r.Context()
			if !validSessionID(id) {
				apierr.Write(w, http.StatusBadRequest, i18n.Err("assistant-conversation_delete.invalid"))
				return
			}
			if target := assistantwire.NamedManager(r); target != "" && target != s.managerIdentity() || r.URL.Query().Get("space") != "" {
				apierr.Write(w, http.StatusNotFound, errPinMissing)
				return
			}
			if s.store() == nil {
				apierr.Write(w, http.StatusServiceUnavailable, i18n.Err("http-status.unavailable"))
				return
			}
			changed := false
			_, err := s.updateSettings(ctx, func(v *Settings) error {
				if id == v.Main || id == v.BackgroundSupervisor {
					return errPinRole
				}
				if err := s.initializeConversationPins(ctx, v); err != nil {
					return err
				}
				if !on && v.removeConversationPin(id) {
					changed = true
					return nil
				}
				machine, err := s.pinMachine(ctx, s.effective(ctx, *v), id)
				if err != nil {
					return err
				}
				if !on || v.hasConversationPin(id) {
					return nil
				}
				if len(v.PinnedConversations) >= conversationPinLimit {
					return errPinFull
				}
				v.PinnedConversations = append([]conversationPin{{id, machine}}, v.PinnedConversations...)
				changed = true
				return nil
			})
			switch {
			case err == nil:
				if changed {
					s.conversationPinsChanged(ctx)
					s.publish(context.WithoutCancel(ctx))
				}
				apierr.WriteJSON(w, map[string]any{"conversation_id": id, "pinned": on, "changed": changed})
			case errors.Is(err, errPinFull):
				apierr.WriteCode(w, http.StatusConflict, "conversation_pin_limit", err)
			case errors.Is(err, errPinRole):
				apierr.WriteCode(w, http.StatusConflict, "conversation_role_conflict", err)
			case errors.Is(err, errPinArchived):
				apierr.WriteCode(w, http.StatusConflict, "conversation_archived", err)
			case errors.Is(err, errPinDeleted):
				apierr.WriteCode(w, http.StatusGone, "conversation_deleted", err)
			case errors.Is(err, errPinMissing):
				apierr.Write(w, http.StatusNotFound, err)
			default:
				apierr.Write(w, http.StatusServiceUnavailable, i18n.Err("http-status.unavailable"))
			}
		})
	}
}
