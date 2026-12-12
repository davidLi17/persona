package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/nwverse/persona/server/internal/apierr"
	"github.com/nwverse/persona/server/internal/assistant/custody"
	"github.com/nwverse/persona/server/internal/devices"
	"github.com/nwverse/persona/server/internal/devicewire"
	"github.com/nwverse/persona/server/internal/i18n"
	"github.com/nwverse/persona/server/internal/proto"
)

type sessionContentSearcher interface {
	SearchSessionContent(context.Context, devicewire.SessionsSearchParams) devices.ContentSearchReply
}

// Register at the manager so the browser and assistant share deletion and visibility checks.
func (s *Service) registerContentSearch(mux *http.ServeMux) {
	if s.contentSearch == nil {
		return
	}
	search := devices.ContentSearchHandler(s.searchAgentHistory)
	mux.HandleFunc(devicewire.ContentSearchRoute, func(w http.ResponseWriter, r *http.Request) {
		if !fullRole(r) {
			apierr.Write(w, http.StatusForbidden, i18n.Err("assistant-search.forbidden"))
			return
		}
		search(w, r)
	})
}

func (s *Service) searchSession(mid, sid, cwd string) proto.Session {
	if sess, ok := s.nodeSession(mid, sid); ok {
		return sess
	}
	// Older sessions need not be in the node's current list.
	return proto.Session{MachineID: mid, SessionID: sid, Cwd: cwd}
}

func (s *Service) searchAgentHistory(ctx context.Context, params devicewire.SessionsSearchParams) devices.ContentSearchReply {
	reply := s.contentSearch.SearchSessionContent(ctx, params)
	visible := reply.Results[:0]
	for _, row := range reply.Results {
		mid, sid := row.MachineID, string(row.SessionID)
		_, deleted, err := s.deletedConversation(ctx, mid, sid)
		if err != nil {
			reply.Partial = true
			continue
		}
		if deleted {
			continue
		}
		sess := s.searchSession(mid, sid, row.Cwd)
		fm, known := s.fleetMachine(mid)
		if sess.IsDeleted() || sess.HiddenByDirectory() || s.hiddenByDirectory(mid, sess) || assistantRow(sess, fm, known) {
			continue
		}
		visible = append(visible, row)
	}
	reply.Results = visible
	return reply
}

func (s *Service) toolAgentSearch(ctx context.Context, machine, self string, args json.RawMessage) (string, error) {
	if !(ownerWordsHost{s}).OwnersOwn(ctx) {
		return "", errors.New("agent_search is only available in the owner's assistant conversations")
	}
	if s.contentSearch == nil {
		return "", errors.New("session search unavailable")
	}
	var params devicewire.SessionsSearchParams
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}
	params.Query = strings.TrimSpace(params.Query)
	if params.Query == "" || len([]rune(params.Query)) > 200 {
		return "", errors.New("query must be 1 to 200 characters")
	}
	reply := s.searchAgentHistory(ctx, params)
	callerSpace := s.agentCallerSpace(ctx, machine, self)
	web := s.webBase(ctx)
	visible := reply.Results[:0]
	for _, row := range reply.Results {
		mid, sid := row.MachineID, string(row.SessionID)
		sess := s.searchSession(mid, sid, row.Cwd)
		space := runSpace(sess)
		if space != callerSpace && ((space != "" && s.trackPolicy(ctx, space).DenyMainRead) ||
			!s.custodyAuthorize(ctx, machine, self, mid, sid, space, custody.ActionRead()).Allows()) {
			continue
		}
		link := sessionLink(web, mid, sid, false)
		if link == "" {
			link = sessionPath(mid, sid, false)
		}
		for _, hit := range row.Hits {
			target := link
			if hit.ItemID != "" {
				target = itemLink(link, string(hit.ItemID))
			}
			row.Links = append(row.Links, target)
		}
		visible = append(visible, row)
	}
	reply.Results = visible
	b, err := json.Marshal(reply)
	return string(b), err
}
