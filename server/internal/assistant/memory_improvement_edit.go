package assistant

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/nwverse/persona/server/internal/apierr"
	"github.com/nwverse/persona/server/internal/i18n"
)

func (s *Service) patchMemoryImprovement(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get(RoleHeader) != roleFull || r.URL.Query().Has("space") {
		apierr.Write(w, http.StatusForbidden, i18n.Err("http-status.forbidden"))
		return
	}
	if !s.explicitSettingsTarget(w, r) {
		return
	}
	// The path names the revision the owner opened. Neither attribution nor
	// the original transcript can be supplied by the editor.
	var patch OwnerDecisionPatch
	in := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	in.DisallowUnknownFields()
	if in.Decode(&patch) != nil || in.Decode(new(any)) != io.EOF {
		apierr.Write(w, http.StatusBadRequest, i18n.Err("http-status.bad_request"))
		return
	}
	view, err := s.EditOwnerDecision(r.Context(), r.PathValue("id"), patch, OwnerDecisionEditSource{Panel: true})
	switch {
	case err == nil:
		apierr.WriteJSON(w, map[string]string{"id": view.ID})
	case errors.Is(err, ErrOwnerDecisionInvalid):
		apierr.Write(w, http.StatusBadRequest, i18n.Err("http-status.bad_request"))
	case errors.Is(err, ErrOwnerDecisionForbidden):
		apierr.Write(w, http.StatusForbidden, i18n.Err("http-status.forbidden"))
	case errors.Is(err, ErrOwnerDecisionNotFound):
		apierr.Write(w, http.StatusNotFound, i18n.Err("http-status.not_found"))
	case errors.Is(err, ErrOwnerDecisionConflict):
		apierr.Write(w, http.StatusConflict, i18n.Err("assistant-memory.changed"))
	default:
		apierr.Write(w, http.StatusServiceUnavailable, i18n.Err("http-status.unavailable"))
	}
}
