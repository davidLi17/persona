// Package periodic runs optional background checks on a single owner goroutine.
package periodic

import (
	"context"
	"time"
)

// Signal coalesces updates. The loop always reads the current setting.
type Signal chan struct{}

func (s Signal) Notify() {
	select {
	case s <- struct{}{}:
	default:
	}
}

// Run checks immediately on enable. While disabled only a configuration
// change or shutdown can wake it. Work already started owns its cleanup.
// A separate kick requests another pass even if already enabled.
func Run(ctx context.Context, interval time.Duration, changed, kick <-chan struct{}, enabled func() bool, check func(time.Time)) {
	var timer *time.Timer
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	var tick <-chan time.Time
	due := true
	for ctx.Err() == nil {
		if !enabled() {
			if timer != nil {
				timer.Stop()
			}
			tick = nil
		} else if tick == nil || due {
			check(time.Now())
			if timer == nil {
				timer = time.NewTimer(interval)
			} else {
				timer.Reset(interval)
			}
			tick = timer.C
		}
		select {
		case <-ctx.Done():
			return
		case <-changed:
			due = false
		case <-kick:
			due = true
		case <-tick:
			due = true
		}
	}
}
