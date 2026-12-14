package assistant

import (
	"net/http"
	"slices"

	"github.com/nwverse/persona/server/internal/apierr"
	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/i18n"
)

func (s *Service) moduleSwitchRoutes() {
	s.handle(assistantwire.RouteGetModules, s.getModulesHTTP)
	s.handle(assistantwire.RoutePutModules, s.putModuleHTTP)
}

func (s *Service) getModulesHTTP(w http.ResponseWriter, r *http.Request) {
	if !fullRole(r) {
		apierr.Write(w, http.StatusForbidden, i18n.Err("assistant-profile.module_switch_owner"))
		return
	}
	if !s.settingsTarget(w, r, false) {
		return
	}
	s.moduleWrites.Lock()
	defer s.moduleWrites.Unlock()
	sw, err := s.storedModuleSwitch(r.Context())
	if err != nil {
		apierr.Write(w, http.StatusInternalServerError, err)
		return
	}
	s.writeModuleSwitchView(w, r, sw, s.optInModules())
}

func (s *Service) putModuleHTTP(w http.ResponseWriter, r *http.Request) {
	if !fullRole(r) {
		apierr.Write(w, http.StatusForbidden, i18n.Err("assistant-profile.module_switch_owner"))
		return
	}
	if !s.explicitSettingsTarget(w, r) {
		return
	}
	var in assistantwire.ModuleSwitchUpdate
	if !apierr.ReadAdminJSON(w, r, &in) {
		return
	}
	if in.Module == "" || !in.State.Valid() {
		apierr.Write(w, http.StatusBadRequest, i18n.Err("assistant-profile.module_switch_request"))
		return
	}
	optIn := s.optInModules()
	if err := s.validateSwitchModule(in.Module, optIn); err != nil {
		apierr.Write(w, http.StatusBadRequest, i18n.Err("assistant-profile.module_switch_unknown", i18n.Args{"id": in.Module}))
		return
	}
	st, ok := s.store().(moduleUpdater)
	if !ok {
		apierr.Write(w, http.StatusServiceUnavailable, i18n.Err("assistant-profile.module_switch_unavailable"))
		return
	}
	s.moduleWrites.Lock()
	defer s.moduleWrites.Unlock()
	sw, err := s.updateModuleSwitchLocked(r.Context(), st, func(sw ModuleSwitch) (ModuleSwitch, error) {
		matches := func(id string) bool { return id == in.Module }
		sw.Enabled = slices.DeleteFunc(sw.Enabled, matches)
		sw.Disabled = slices.DeleteFunc(sw.Disabled, matches)
		switch in.State {
		case assistantwire.ModuleSwitchStateDisabled:
			sw.Disabled = append(sw.Disabled, in.Module)
		case assistantwire.ModuleSwitchStateEnabled:
			if slices.Contains(optIn, in.Module) {
				sw.Enabled = append(sw.Enabled, in.Module)
			}
		}
		return sw, nil
	})
	if err != nil {
		apierr.Write(w, http.StatusInternalServerError, err)
		return
	}
	s.writeModuleSwitchView(w, r, sw, optIn)
}

func (s *Service) writeModuleSwitchView(w http.ResponseWriter, r *http.Request, sw ModuleSwitch, optIn []string) {
	off, err := effectiveModuleOff(r.Context(), s.store(), sw, optIn)
	if err != nil {
		apierr.Write(w, http.StatusInternalServerError, err)
		return
	}
	k, draining := s.moduleView()
	var hot, finishing []string
	if s.briefSwitch.offView != nil {
		hot = []string{briefingID}
	}
	loaded := []string{}
	if draining {
		finishing = []string{briefingID}
		loaded = append(loaded, briefingID)
	}
	for _, mod := range k.Modules() {
		loaded = append(loaded, mod.ID)
	}
	slices.Sort(loaded)
	next := []string{}
	for _, mod := range s.modules.Manifests() {
		if !slices.Contains(off, mod.ID) {
			next = append(next, mod.ID)
		}
	}
	slices.Sort(next)
	apierr.WriteJSON(w, assistantwire.ModuleSwitchView{
		Enabled: append([]string{}, sw.Enabled...), Disabled: sw.Disabled, OptIn: optIn, Loaded: loaded,
		HotReload: hot, Draining: finishing,
		RestartRequired: !k.MatchesSwitch(off), EnabledAfterRestart: next,
	})
}
