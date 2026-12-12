package assistantwire

import "time"

const CapabilityUsageRoute = "/api/v1/assistant/capabilities/usage"

func init() { Routes = append(Routes, "GET "+CapabilityUsageRoute) }

type CapabilityUsageKind string

const (
	CapabilityTool      CapabilityUsageKind = "tool"
	CapabilityCLITool   CapabilityUsageKind = "cli_tool"
	CapabilityMCPServer CapabilityUsageKind = "mcp_server"
	CapabilitySkill     CapabilityUsageKind = "skill"
)

func (k CapabilityUsageKind) Valid() bool {
	switch k {
	case CapabilityTool, CapabilityCLITool, CapabilityMCPServer, CapabilitySkill:
		return true
	}
	return false
}

type CapabilityUsageEntry struct {
	Kind          CapabilityUsageKind `json:"kind"`
	Name          string              `json:"name"`
	CallsTotal    int64               `json:"calls_total"`
	CallsError    int64               `json:"calls_error"`
	AvgDurationMS float64             `json:"avg_duration_ms"`
	LastUsedAt    time.Time           `json:"last_used_at,omitzero"`
}

type CapabilityUsage struct {
	Window string                 `json:"window"`
	Items  []CapabilityUsageEntry `json:"items"`
}
