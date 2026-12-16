package periodic

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

func TestOptionalLoopTenToggles(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		changed := make(Signal, 1)
		var on bool
		var reads, runs int
		go Run(ctx, time.Minute, changed, nil, func() bool { reads++; return on }, func(time.Time) { runs++ })
		synctest.Wait()
		for i := 1; i <= 10; i++ {
			on = true
			changed.Notify()
			changed.Notify()
			synctest.Wait()
			if runs != 2*i-1 {
				t.Fatal("enable", i, runs)
			}
			time.Sleep(time.Minute)
			synctest.Wait()
			if runs != 2*i {
				t.Fatal("duplicate or lost timer", i, runs)
			}
			on = false
			changed.Notify()
			synctest.Wait()
			n := reads
			time.Sleep(3 * time.Minute)
			synctest.Wait()
			if reads != n || runs != 2*i {
				t.Fatal("disabled loop woke", i, reads, n, runs)
			}
		}
	})
}
func TestOptionalLoopFinishesInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		changed := make(Signal, 1)
		release := make(chan struct{})
		on, finished := true, 0
		go Run(ctx, time.Second, changed, nil, func() bool { return on }, func(time.Time) { <-release; finished++ })
		synctest.Wait()
		on = false
		changed.Notify()
		close(release)
		synctest.Wait()
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if finished != 1 {
			t.Fatal(finished)
		}
	})
}
