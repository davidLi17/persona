package extmgr

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
)

func TestExtensionRecoveryCoalescesDuplicateEvents(t *testing.T) {
	h := newTestManager(t)
	h.extensions = newExtensionsWith(h.cfg.dir, nil, h.logf, h.modules())
	var calls atomic.Int32
	release := make(chan struct{})
	entered := make(chan struct{}, 20)
	m := &Machine{cfg: MachineConfig{ID: "node"}, online: true}
	m.peer = packageCaller{call: func(_ context.Context, method string, _, _ any) error {
		if method == "plugin.node.sync" {
			calls.Add(1)
			entered <- struct{}{}
			<-release
		}
		return nil
	}}
	var started, done sync.WaitGroup
	started.Add(20)
	done.Add(20)
	for range 20 {
		go func() { defer done.Done(); started.Done(); _ = h.resyncExtensionNodes(t.Context(), m) }()
	}
	started.Wait()
	<-entered
	time.Sleep(50 * time.Millisecond)
	close(release)
	done.Wait()
	if got := calls.Load(); got != 1 {
		t.Fatalf("duplicate recovery events made %d sync calls, want 1", got)
	}
	// A later disconnect must be able to recover again.
	if err := h.resyncExtensionNodes(t.Context(), m); err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("later recovery made %d total sync calls, want 2", got)
	}
}

func TestExtensionLeaseExpiredResyncWithoutPackageRetry(t *testing.T) {
	for _, tc := range []struct {
		name           string
		state          string
		known, unknown []string
		retry          bool
		want           bool
	}{
		{"expired eligible", "lease_expired", []string{"helper"}, nil, false, true},
		{"running eligible", "running", []string{"helper"}, nil, false, false},
		{"expired unknown readiness", "lease_expired", nil, []string{"helper"}, false, false},
		{"expired unselected", "lease_expired", []string{"other"}, nil, false, false},
		{"package retry due", "running", []string{"helper"}, nil, true, true},
		{"expired and retry due", "lease_expired", []string{"helper"}, nil, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newTestManager(t)
			h.extensions = newExtensionsWith(h.cfg.dir, nil, h.logf, h.modules())
			h.extensions.nodes.set("helper", "node", proto.PluginNodeState{State: tc.state})
			var syncs atomic.Int32
			m := &Machine{cfg: MachineConfig{ID: "node"}, online: true}
			if tc.retry {
				m.nodePackageFailures = map[proto.PluginNodeProgram]nodePackageFailure{{ID: "helper"}: {retryAt: time.Now().Add(-time.Minute)}}
			}
			m.peer = packageCaller{call: func(_ context.Context, method string, _, _ any) error {
				if method == "plugin.node.sync" {
					syncs.Add(1)
				}
				return nil
			}}
			h.renewMachineLeases(t.Context(), m, tc.known, tc.unknown, time.Minute, time.Now())
			if tc.want {
				deadline := time.Now().Add(time.Second)
				for syncs.Load() == 0 && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
				}
			} else {
				time.Sleep(25 * time.Millisecond)
			}
			want := int32(0)
			if tc.want {
				want = 1
			}
			if got := syncs.Load(); got != want {
				t.Fatalf("sync calls = %d, want %d", got, want)
			}
		})
	}
}

func TestExtensionRecoveryKeepsConfigurationSync(t *testing.T) {
	h := newTestManager(t)
	h.extensions = newExtensionsWith(h.cfg.dir, nil, h.logf, h.modules())
	var calls atomic.Int32
	entered, release := make(chan struct{}), make(chan struct{})
	m := &Machine{cfg: MachineConfig{ID: "node"}, online: true}
	m.peer = packageCaller{call: func(_ context.Context, method string, _, _ any) error {
		if method == "plugin.node.sync" && calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return nil
	}}
	var done sync.WaitGroup
	done.Add(2)
	go func() { defer done.Done(); _ = h.resyncExtensionNodes(t.Context(), m) }()
	<-entered
	go func() { defer done.Done(); _ = h.syncExtensionNodes(t.Context(), m) }()
	close(release)
	done.Wait()
	if got := calls.Load(); got != 2 {
		t.Fatalf("recovery and a configuration change made %d sync calls, want 2", got)
	}
}
