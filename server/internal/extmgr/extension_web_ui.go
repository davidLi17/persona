package extmgr

// Local opt-ins for the web extension UI. These settings never grant a module,
// process, filesystem path or additional API permission to an extension.

import (
	"context"
	"errors"
	"net/http"

	"github.com/nwverse/persona/server/internal/extension"
)

type extensionWebUI struct {
	SidePanel   bool `json:"side_panel"`
	FilePicker  bool `json:"file_picker"`
	ChunkUpload bool `json:"chunk_upload"`
}

func (s extensionWebUI) takesFiles() bool { return s.FilePicker && s.ChunkUpload }

func (h *Manager) extensionWebUI(ctx context.Context, id string) extensionWebUI {
	var s extensionWebUI
	if h.store == nil || h.extensions == nil {
		return s
	}
	p := h.extensions.reg.Snapshot(id)
	if p == nil {
		return s
	}
	if _, err := h.store.Setting(ctx, extensionWebUIKey(p), &s); err != nil {
		return extensionWebUI{}
	}
	return s
}

func (h *Manager) extensionWebUIRoutes(api *http.ServeMux) {
	api.HandleFunc("PUT /api/v1/extensions/{id}/-/local-web-ui", func(w http.ResponseWriter, r *http.Request) {
		if who := principalOf(r.Context()); who.Role != roleFull || who.Extension != "" {
			writeErr(w, http.StatusForbidden, errors.New("this device can only read and answer"))
			return
		}
		p := h.extensions.reg.Snapshot(r.PathValue("id"))
		if p == nil {
			writeErrCode(w, http.StatusNotFound, "not_found", errNoExtension)
			return
		}
		if p.ReadOnly() || p.Record.Source == extension.SourceDev {
			writeErrCode(w, http.StatusConflict, "read_only", errors.New("extension settings are read-only"))
			return
		}
		var in extensionWebUI
		if !readExtensionJSON(w, r, &in) {
			return
		}
		if h.store == nil {
			writeErr(w, http.StatusServiceUnavailable, errors.New("extension settings unavailable"))
			return
		}
		if err := h.store.PutSetting(r.Context(), extensionWebUIKey(p), in); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		h.broadcast(map[string]any{"type": "extension_ui", "extension": p.Record.ID, "invalidate": true, "places_changed": true})
		writeExtensionJSON(w, r, detailOut(r, h.extensions.detail(r.Context(), p)))
	})
}

// A fresh installation starts closed even when it reuses a former extension ID.
func extensionWebUIKey(p *extension.Extension) string {
	return "local.extension-web-ui." + p.Record.ID + "." + p.Record.InstalledAt.UTC().Format("2006-01-02T15:04:05.999999999Z07:00")
}
