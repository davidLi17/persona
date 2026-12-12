package assistant

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/nwverse/persona/server/internal/apierr"
	"github.com/nwverse/persona/server/internal/assistant/exttools"
	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/compat"
	"github.com/nwverse/persona/server/internal/i18n"
	"github.com/nwverse/persona/server/internal/proto"
)

// A resident tool invoked through personad tool is a CLI call. Neither the
// marker nor this classification participates in discovery or authorization.
func (s *Service) usageKind(name string, viaCLI bool) assistantwire.CapabilityUsageKind {
	if viaCLI {
		return assistantwire.CapabilityCLITool
	}
	if slices.Contains(cliResidentTools, name) {
		return assistantwire.CapabilityTool
	}
	if offered, ok := s.ext.(exttools.Offered); ok && offered.ExtensionAssistantTool(name) {
		return assistantwire.CapabilityMCPServer
	}
	return ""
}

func (s *Service) capabilityInventory(ctx context.Context) []assistantwire.CapabilityUsageEntry {
	var items []assistantwire.CapabilityUsageEntry
	add := func(kind assistantwire.CapabilityUsageKind, name string) {
		items = append(items, assistantwire.CapabilityUsageEntry{Kind: kind, Name: name})
	}
	cfg := s.settings(ctx)
	machine := cfg.mainRouteMachine()
	var tools []proto.Tool
	if cfg.Main != "" && s.assistantDiscovery(ctx, machine, cfg.Main) {
		tools = s.sessionMCPTools(ctx, machine, cfg.Main, true, false)
	} else {
		tools = s.mcpTools(ctx, true)
	}
	for _, tool := range tools {
		if kind := s.usageKind(tool.Name, false); kind.Valid() {
			add(kind, tool.Name)
		}
		add(assistantwire.CapabilityCLITool, tool.Name)
	}
	if s.ext != nil {
		if config, err := s.ext.AssistantLark(ctx); err == nil {
			for _, server := range config.MCPServers {
				if compat.IsMCPServer(server.ID) {
					continue
				}
				for _, name := range server.Allow {
					if name != "" && name != "*" && !slices.Contains(server.Deny, name) {
						add(assistantwire.CapabilityMCPServer, server.ID+"__"+name)
					}
				}
			}
		}
	}
	params := map[string]any{}
	if err := s.sendModel(ctx, machine, cfg.Main, params, s.lang(ctx)); err == nil {
		if cfg.Main == "" {
			s.withNewConversationProfile(ctx, machine, params)
		}
		if catalog, err := s.skillCatalogFor(ctx, machine, cfg.Main, params); err == nil {
			for _, skill := range catalog.Skills {
				add(assistantwire.CapabilitySkill, skill.Name)
			}
		}
	}
	return items
}

func (s *Service) capabilityUsageRoutes() {
	s.handle("GET "+assistantwire.CapabilityUsageRoute, func(w http.ResponseWriter, r *http.Request) {
		if !fullRole(r) {
			apierr.Write(w, http.StatusForbidden, i18n.Err("assistant-tool_visibility.owner_only"))
			return
		}
		ctx := r.Context()
		report, err := s.fleet.telemetry.WeeklyUsage(ctx, s.capabilityInventory(ctx))
		if err != nil {
			apierr.Call(w, err)
			return
		}
		apierr.WriteJSON(w, report)
	})
}

// The settings tool only needs used entries, so it can skip node inventory.
func (s *Service) weeklyUsageForSettings(ctx context.Context) (string, error) {
	report, err := s.fleet.telemetry.WeeklyUsage(ctx, nil)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(report)
	return string(raw), err
}

func (s *Service) observeSettledToolItems(parent context.Context, machine, session string) {
	if s.devs == nil || !s.fleetOn() || s.followed(machine, session) {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	defer cancel()
	page := SessionItems{SessionID: session}
	if err := s.nodeCall(ctx, machine, DeviceSessionItems, map[string]any{"session_id": session, "turns": 1, "lazy_images": true}, &page); err == nil {
		s.fleet.telemetry.ObserveSessionItems(machine, nil, page)
	}
}
