package assistant

import (
	"context"
	"errors"
	"strings"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/db"
	"github.com/nwverse/persona/server/internal/i18n"
	"github.com/nwverse/persona/server/internal/proto"
	"github.com/nwverse/persona/server/internal/rpc"
)

type localTerminalKey struct{}
type localTerminalIdentity struct{ machine, session, instance string }

func withLocalTerminal(ctx context.Context, machine, session, instance string) context.Context {
	return context.WithValue(ctx, localTerminalKey{}, localTerminalIdentity{machine, session, instance})
}

func terminalIdentity(ctx context.Context, machine, session string) string {
	p, _ := ctx.Value(localTerminalKey{}).(localTerminalIdentity)
	if p.machine == machine && p.session == session {
		return p.instance
	}
	return ""
}

// localTerminalAllowed grants tools by policy to an authenticated node's verified live terminal,
// provided the complete task ledger contains no formal dispatch, including released historical links.
func (s *Service) localTerminalAllowed(ctx context.Context, machine, session string) bool {
	if len(terminalIdentity(ctx, machine, session)) != 64 || machine == "" || session == "" || s.taskStarting.Load() != 0 {
		return false
	}
	d, ok := s.device(ctx, machine)
	if !ok || (d.Kind != "local" && d.Kind != "link") {
		return false
	}
	row, known := s.nodeSession(machine, session)
	if !known || row.PaneID == "" || row.Assistant || row.IsSubagent || row.Starting || row.Status == proto.StatusOffline || row.Status == proto.StatusInterrupted || spaceOf(row) != "" || (row.Origin != "" && row.Origin != OriginUser) {
		return false
	}
	if _, guest, err := s.guestOf(ctx, machine, session); err != nil || guest {
		return false
	}
	if s.ensureTodosLoaded(ctx) != nil {
		return false
	}
	st := s.todoDB()
	if st == nil {
		return false
	}
	history, ok := s.store().(interface {
		NodeSessions(context.Context, string) (map[string]db.NodeSession, error)
	})
	if !ok {
		return false
	}
	states, err := history.NodeSessions(ctx, machine)
	if err != nil || states[session].SupervisedTask {
		return false
	}
	for _, state := range states {
		if state.SupervisedPending {
			return false
		}
	}
	links, err := st.ListAllTodoAgents(ctx)
	if err != nil {
		return false
	}
	s.todos.mu.RLock()
	defer s.todos.mu.RUnlock()
	for _, a := range links {
		if s.canonical(a.MachineID) != s.canonical(machine) || a.SessionID != session {
			continue
		}
		t := s.todos.todos[a.TodoID]
		if a.Source == sourceWorker || a.Source == sourceLeader || a.Via != "" || t == nil || t.Origin != "" || t.Supervision != nil {
			return false
		}
	}
	return true
}

func localTerminalRefusal() error {
	return errors.New("the local terminal identity or complete task history could not be verified")
}

// sendTerminal sends only to the original live instance. The node validates the instance again before delivery.
func (s *Service) sendTerminal(ctx context.Context, machine, session, instance, text, id string, source *proto.MessageSource) error {
	if machine == "" || session == "" || len(instance) != 64 {
		return localTerminalRefusal()
	}
	var live struct {
		Instance string `json:"instance"`
		Busy     bool   `json:"busy"`
	}
	if err := s.nodeCall(ctx, machine, assistantwire.DeviceTerminalInstance, map[string]any{"session_id": session}, &live); err != nil {
		return err
	}
	if live.Instance != instance {
		return &rpc.Error{Code: "terminal_instance_unavailable", Message: i18n.T(s.lang(ctx), "assistant-terminal.unavailable"), Data: []byte(`{"delivered":"none"}`)}
	}
	if live.Busy {
		return &rpc.Error{Code: "terminal_instance_busy", Message: i18n.T(s.lang(ctx), "assistant-terminal.busy"), Data: []byte(`{"delivered":"none"}`)}
	}
	if strings.TrimSpace(text) == "" {
		return nil
	}
	return s.nodeCall(ctx, machine, DeviceSessionSend, map[string]any{"session_id": session, "text": text, "client_msg_id": id, "terminal_instance": instance, "message_source": source}, nil)
}
