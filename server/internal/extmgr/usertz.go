package extmgr

import (
	"strings"
	"time"
)

// userLocation is the user's time zone, else this machine's.
func (h *Manager) userLocation() *time.Location {
	if tz := h.userWireTZName(); tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	return time.Local
}

// userTZName is the user's zone by name, "" when not known.
func (h *Manager) userTZName() string {
	if h != nil && h.opts.Timezone != nil {
		return h.opts.Timezone()
	}
	return ""
}

// userWireTZName is the validated IANA time zone published to extensions and node programs.
// Empty, invalid and Local names do not identify the user's time zone on another machine.
func (h *Manager) userWireTZName() string {
	tz := strings.TrimSpace(h.userTZName())
	if tz == "" || strings.EqualFold(tz, "local") {
		return ""
	}
	loc, err := time.LoadLocation(tz)
	if err != nil || loc == time.Local {
		return ""
	}
	return tz
}
