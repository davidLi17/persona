package overviewdigest

import (
	"context"
	"strings"
	"time"

	"github.com/nwverse/persona/server/internal/assistantwire"
)

type Source interface {
	OverviewDigestInput(ctx context.Context) (assistantwire.OverviewDigestInput, error)
}

// TimeValue dereferences a persisted optional clock into a value-time DTO field (zero when unset).
func TimeValue(p *time.Time) time.Time {
	if p == nil {
		return time.Time{}
	}
	return *p
}

// KindForID derives the coarse PriorityItem.Kind from the persisted id convention and whether the row carries a
// hydrated ask card. The todo_ask_ prefix is owned by the lifecycle package's same convention; the subpackage
// keeps the mapping so the root wiring stays a thin field copy.
func KindForID(id string, hasAsk bool) assistantwire.OverviewDigestKind {
	switch {
	case strings.HasPrefix(id, "todo_ask_"):
		return assistantwire.OverviewDigestKindAsk
	case strings.HasPrefix(id, "todo_od_"):
		return assistantwire.OverviewDigestKindDecision
	case hasAsk:
		return assistantwire.OverviewDigestKindAsk
	default:
		return assistantwire.OverviewDigestKindTodo
	}
}

// PushLevelForWhyOwner maps a decision's why_owner class to the deterministic push level the root escalation rule
// assigns (the low-distraction P0 set: irreversible, outward, only-owner-knows; any other non-empty why is P1;
// empty stays no level). Returned lowercase to match the digest PushLevel contract.
func PushLevelForWhyOwner(why string) string {
	switch strings.TrimSpace(why) {
	case "irreversible", "visible_to_others", "only_owner_knows":
		return "p0"
	case "":
		return ""
	default:
		return "p1"
	}
}

// HintsFromWhyOwner derives the persisted irreversible/outward hard hints from the why_owner class.
func HintsFromWhyOwner(why string) (irreversible, outward bool) {
	why = strings.TrimSpace(why)
	return why == "irreversible", why == "visible_to_others"
}
