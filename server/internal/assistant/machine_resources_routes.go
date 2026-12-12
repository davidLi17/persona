package assistant

import (
	"context"
	"net/http"
	"strings"

	"github.com/nwverse/persona/server/internal/apierr"
	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/i18n"
)

const roleScoped = "scoped"

// machineResourcesRoutes serves GET /api/v1/assistant/machine-resources under machines.read.
// It shares the snapshot builder with machines_list while omitting connection errors, session details,
// launcher error text, and (for extension and scoped tokens) every space session from working_agents.
func (s *Service) machineResourcesRoutes() {
	s.handle("GET /api/v1/assistant/machine-resources", func(w http.ResponseWriter, r *http.Request) {
		role := r.Header.Get(RoleHeader)
		excludeSpaces := role == roleExtension || role == roleScoped
		snaps, complete, excluded, err := s.collectMachineSnapshots(r.Context(), excludeSpaces)
		if err != nil {
			apierr.Write(w, http.StatusServiceUnavailable, err)
			return
		}
		machines := make([]assistantwire.MachineResourceSummary, 0, len(snaps))
		for _, snap := range snaps {
			machines = append(machines, snap.summary)
		}
		answer := map[string]any{
			"machines":       machines,
			"complete":       complete,
			"excluded_count": excluded,
		}
		// Admission uses the full fleet's session counts. Never expose those through a restricted view.
		if role == roleFull {
			answer["recommendations"] = s.resourceRecommendations(r.Context(), machines)
		}
		apierr.WriteJSON(w, answer)
	})
}

type resourceRecommendation struct {
	MachineID  string              `json:"machine_id"`
	Name       string              `json:"name"`
	Eligible   bool                `json:"eligible"`
	Rank       int                 `json:"rank,omitempty"`
	Summary    string              `json:"summary"`
	Exclusions []resourceExclusion `json:"exclusions,omitempty"`
}

type resourceExclusion struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
}

// Reuse the dispatcher's read-only ranking and its localized limit checks, without claiming a slot.
func (s *Service) resourceRecommendations(ctx context.Context, machines []assistantwire.MachineResourceSummary) []resourceRecommendation {
	lang := s.lang(ctx)
	trace := &placement{}
	ranked := s.rankedAdmissionMachines(context.WithValue(ctx, placementKey{}, trace), "", nil)
	byID := make(map[string]assistantwire.MachineResourceSummary, len(machines))
	for _, m := range machines {
		byID[string(m.ID)] = m
	}
	out := make([]resourceRecommendation, 0, len(machines))
	now := s.machineNowTime()
	for _, d := range ranked {
		m, ok := byID[d.ID]
		if !ok || !m.Online || m.MemoryAvailableBytes == nil {
			continue
		}
		if verdict, ok := s.currentPlacementMachineVerdict(d.ID, now); ok && verdict.Level == placementMachineVerdictBlocked {
			trace.hit(d.ID, "assistant-tasks.placement_hit_blocked", nil)
			continue
		}
		parts := []string{i18n.T(lang, "assistant-tasks.placement_headroom_memory", i18n.Args{"free": humanBytes(*m.MemoryAvailableBytes)})}
		if m.WorkingAgents != nil {
			parts = append(parts, i18n.T(lang, "assistant-tasks.placement_headroom_active", i18n.Args{"count": *m.WorkingAgents}))
		}
		out = append(out, resourceRecommendation{MachineID: d.ID, Name: m.Name, Eligible: true, Rank: len(out) + 1, Summary: strings.Join(parts, " · ")})
		delete(byID, d.ID)
	}
	for _, m := range machines {
		id := string(m.ID)
		if _, ok := byID[id]; !ok {
			continue
		}
		hits := trace.candidate(id).Hits
		switch m.State {
		case assistantwire.MachineResourceStatePending:
			hits = []placementHit{{Key: "assistant-tasks.placement_hit_pending"}}
		case assistantwire.MachineResourceStateUnresponsive:
			hits = []placementHit{{Key: "assistant-tasks.placement_hit_unresponsive"}}
		case assistantwire.MachineResourceStateOffline:
			hits = []placementHit{{Key: "offline"}}
		}
		if len(hits) == 0 {
			hits = []placementHit{{Key: "no_resources"}}
		}
		rec := resourceRecommendation{MachineID: id, Name: m.Name}
		for _, hit := range hits {
			rec.Exclusions = append(rec.Exclusions, resourceExclusion{Key: hit.Key, Reason: placementHitText(lang, hit)})
		}
		rec.Summary = rec.Exclusions[0].Reason
		out = append(out, rec)
	}
	return out
}
