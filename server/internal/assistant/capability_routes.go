package assistant

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/nwverse/persona/server/internal/apierr"
	"github.com/nwverse/persona/server/internal/assistant/integrationcatalog"
	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/i18n"
)

func (s *Service) capabilityCatalogRoutes() {
	s.handle(assistantwire.CapabilitiesCatalogRoute, s.readCapabilities)
	s.handle(assistantwire.CapabilitiesDetailRoute, s.readCapabilities)
}

func (s *Service) readCapabilities(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	kind := assistantwire.CapabilityKind(r.PathValue("kind"))
	if kind == "" && legacyGuestCapabilities(r) {
		if s.settingsTarget(w, r, false) {
			apierr.WriteJSON(w, map[string]bool{"guest_conversations": true})
		}
		return
	}
	if !fullRole(r) {
		apierr.Write(w, http.StatusForbidden, errors.New(http.StatusText(http.StatusForbidden)))
		return
	}
	if !s.settingsTarget(w, r, false) {
		return
	}
	detail := kind != ""
	if detail && !kind.Valid() {
		apierr.Write(w, http.StatusNotFound, errors.New(http.StatusText(http.StatusNotFound)))
		return
	}
	lang := i18n.FromRequest(r)
	if query := strings.TrimSpace(r.URL.Query().Get("lang")); query != "" {
		lang = i18n.Resolve(query)
	} else if lang == "" && s.hub != nil {
		lang = s.botLang(r.Context())
	}
	lang = lang.Or(i18n.Default)
	ctx, cancel := context.WithTimeout(i18n.With(r.Context(), lang), integrationReadTimeout)
	defer cancel()
	sw, err := s.storedModuleSwitch(ctx)
	if err != nil {
		writeCapabilityUnavailable(w)
		return
	}
	optIn := s.optInModules()
	off, err := effectiveModuleOff(ctx, s.store(), sw, optIn)
	if err != nil {
		writeCapabilityUnavailable(w)
		return
	}
	reads := s.integrationReader(true)
	reads.load(ctx, integrationcatalog.CollectionReads|integrationcatalog.ReadServiceStatus)
	catalog := integrationcatalog.NewCapabilities(reads.manager, reads.input.snapshot(), s.capabilityModules(sw.off(optIn), off), off, lang)
	if !detail {
		if catalog.Incomplete() {
			writeCapabilityUnavailable(w)
			return
		}
		apierr.WriteJSON(w, catalog.Catalog())
		return
	}
	key := integrationcatalog.Resource(assistantwire.IntegrationKind(kind), assistantwire.IntegrationResourceID(r.PathValue("id")))
	if root, ok := catalog.Root(key); ok {
		var groups []string
		var configErr error
		if catalog.ConfigurationAvailable(root) {
			groups, configErr = reads.configuration(ctx, root)
		}
		apierr.WriteJSON(w, catalog.Detail(root, groups, configErr))
		return
	}
	if catalog.MissingSourceFailed(key) {
		writeCapabilityUnavailable(w)
		return
	}
	apierr.Write(w, http.StatusNotFound, errors.New(http.StatusText(http.StatusNotFound)))
}

func writeCapabilityUnavailable(w http.ResponseWriter) {
	apierr.WriteCode(w, http.StatusServiceUnavailable, "unavailable", errors.New(http.StatusText(http.StatusServiceUnavailable)))
}

func (s *Service) capabilityModules(savedOff, off []string) []integrationcatalog.ModuleState {
	modules, draining := s.moduleView()
	manifests := modules.Manifests()
	out := make([]integrationcatalog.ModuleState, 0, len(manifests))
	for _, manifest := range manifests {
		id := manifest.ID
		loaded, appliedOff := modules.Loaded(id), slices.Contains(s.modulesOff, id)
		manifest.HotReload = id == briefingID && s.briefSwitch.offView != nil
		if manifest.HotReload {
			loaded = loaded || draining
			appliedOff = !loaded
		}
		state := integrationcatalog.NewModuleState(manifest, !slices.Contains(savedOff, id), loaded,
			appliedOff, modules.Skipped(id) != "" && modules.Skipped(id) != "switched off")
		state.NeedsTasksKernel = !slices.Contains(savedOff, id) && slices.Contains(off, id)
		out = append(out, state)
	}
	return out
}

// legacyGuestCapabilities confines the pre-catalog probe to the scoped roles it was published for.
func legacyGuestCapabilities(r *http.Request) bool {
	role := r.Header.Get(RoleHeader)
	return role == roleExtension || role == "readonly"
}
