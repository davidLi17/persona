package inboxautoagent

import (
	"sync"
	"time"
)

// ChatDebounceDeadline computes the UTC deadline for an inbound chat message given a debounce duration.
// Returns zero time when duration <= 0 or the window already elapsed.
func ChatDebounceDeadline(itemUpdatedAt, itemArrivedAt, now time.Time, d time.Duration) time.Time {
	if d <= 0 {
		return time.Time{}
	}
	nowUTC := now.UTC()
	ref := itemUpdatedAt.UTC()
	if arr := itemArrivedAt.UTC(); !arr.IsZero() && (ref.IsZero() || arr.After(ref)) {
		ref = arr
	}
	if ref.IsZero() || ref.After(nowUTC) {
		ref = nowUTC
	}
	deadline := ref.Add(d)
	if !deadline.After(nowUTC) {
		return time.Time{}
	}
	return deadline
}

// WakeAlarm maintains a single coalesced timer that fires onFire at the earliest scheduled deadline.
// All fields are unexported to satisfy library domain rules.
type WakeAlarm struct {
	mu     sync.Mutex
	timer  *time.Timer
	wakeAt time.Time
}

// Sync aligns the single timer to fire at earliest (relative to now), stopping any stale timer when earliest is zero.
func (a *WakeAlarm) Sync(earliest, now time.Time, onFire func()) {
	if a == nil || onFire == nil {
		return
	}
	if earliest.IsZero() {
		a.Stop()
		return
	}
	earliest = earliest.UTC()
	wait := earliest.Sub(now.UTC())
	if wait <= 0 {
		a.Stop()
		go onFire()
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.timer != nil && a.wakeAt.Equal(earliest) {
		return
	}
	if a.timer != nil {
		a.timer.Stop()
	}
	a.wakeAt = earliest
	target := earliest
	a.timer = time.AfterFunc(wait, func() {
		a.mu.Lock()
		if a.wakeAt.Equal(target) {
			a.wakeAt = time.Time{}
			a.timer = nil
		}
		a.mu.Unlock()
		onFire()
	})
}

// Stop cancels any armed timer.
func (a *WakeAlarm) Stop() {
	if a == nil {
		return
	}
	a.mu.Lock()
	if a.timer != nil {
		a.timer.Stop()
		a.timer = nil
	}
	a.wakeAt = time.Time{}
	a.mu.Unlock()
}
