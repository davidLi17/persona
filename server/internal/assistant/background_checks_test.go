package assistant

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nwverse/persona/server/internal/assistant/segmentrotate"
	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/db"
	"github.com/nwverse/persona/server/internal/larkhost"
	"github.com/nwverse/persona/server/internal/taskworkspace"
)

type deliveryProbe struct {
	Store
	a2aStore
	externalInboxStore
	claims, sweeps int
}

func (p *deliveryProbe) A2AClaim(context.Context, int) ([]db.A2ARow, error) {
	p.claims++
	return nil, nil
}
func (p *deliveryProbe) ReadyExternalInboxEvents(context.Context, time.Time, int) ([]assistantwire.ExternalInboxWork, error) {
	p.sweeps++
	return nil, nil
}

func TestIdleDeliveryWake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		p := &deliveryProbe{}
		s := &Service{hub: newFakeHub(), a2aWake: make(chan struct{}, 1)}
		s.setStore(func() Store { return p })
		go s.a2aLoop(ctx)
		go s.externalInboxLoop(ctx)
		synctest.Wait()
		check := func(n int) {
			t.Helper()
			synctest.Wait()
			if p.claims != n || p.sweeps != n+1 {
				t.Fatalf("claims=%d sweeps=%d want %d/%d", p.claims, p.sweeps, n, n+1)
			}
		}
		check(0)
		for i, d := range []time.Duration{1, 2, 4, 8, 15, 15} {
			time.Sleep(d*time.Second - time.Millisecond)
			check(i)
			time.Sleep(time.Millisecond)
			check(i + 1)
		}
		s.a2aSignal()
		s.wakeExternalInbox()
		check(7)
		time.Sleep(time.Second)
		check(8)
	})
}

func TestClosedWorkspaceRetry(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		reason       string
		first, limit time.Duration
	}{
		{"worktree_in_use", time.Minute, 15 * time.Minute},
		{"workspace_drift", time.Minute, time.Hour},
		{"identity_mismatch", time.Hour, 6 * time.Hour},
	} {
		var retry workspaceRetry
		if !retry.failed(now, tc.reason) || retry.next.Sub(now) != tc.first {
			t.Fatal(retry)
		}
		for i := 0; i < 10; i++ {
			if retry.failed(retry.next, tc.reason) {
				t.Fatal("repeated first log")
			}
		}
		if retry.delay != tc.limit || retry.repeats != 10 {
			t.Fatal(retry)
		}
		if !retry.failed(now, "other") || retry.delay != time.Minute || retry.repeats != 0 {
			t.Fatal(retry)
		}
	}
}

func TestOrdinaryMainMessageWithTasksOff(t *testing.T) {
	f := newFakeHub().withMachine()
	s := newTestService(t, f)
	res, _ := permissionSettingsRequest(t, s, "PUT", "/api/v1/assistant", s.managerIdentity(), "full", `{"tasks_kernel":false}`)
	if res.Code != 200 || s.settings(t.Context()).tasksKernelOn() {
		t.Fatal(res.Code, res.Body)
	}
	main, err := s.start(t.Context(), StartParams{Main: true, Text: "Hello, how are you?"})
	if err != nil || main.SessionID == "" {
		t.Fatal(main, err)
	}
	if err := s.ensureTodosLoaded(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.todos.mu.RLock()
	defer s.todos.mu.RUnlock()
	if len(s.todos.todos) != 0 {
		t.Fatalf("ordinary message created %d tasks", len(s.todos.todos))
	}
}

type checkStore struct {
	*memStore
	settings, segments int
}

func (p *checkStore) Setting(ctx context.Context, key string, out any) (bool, error) {
	switch key {
	case settingsKey:
		p.settings++
	case conversationSegmentsKey:
		p.segments++
	}
	return p.memStore.Setting(ctx, key, out)
}

type checkLark struct {
	larkhost.None
	on                                        bool
	status, nudges, pending, handoffs, guests int
}

func (p *checkLark) Status(context.Context) (assistantwire.FeishuStatus, error) {
	p.status++
	return assistantwire.FeishuStatus{Enabled: p.on, Ready: p.on, Owner: "owner"}, nil
}
func (p *checkLark) PendingTransfers(context.Context) bool { p.pending++; return p.on }
func (p *checkLark) NudgeTick(context.Context)             { p.nudges++ }
func (p *checkLark) HandoffTick(context.Context)           { p.handoffs++ }
func (p *checkLark) GuestTick(context.Context)             { p.guests++ }

func TestBackgroundTenToggles(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		f := newFakeHub()
		// Skip the model calls while still exercising the model switch and timer.
		f.hello.Assistant.Standby = true
		s := &Service{hub: f, checks: newBackgroundChecks()}
		st := &checkStore{memStore: &memStore{}}
		s.setStore(func() Store { return st })
		l := &checkLark{}
		s.lark.once.Do(func() { s.lark.layer = l })
		go s.mainAutoRotateLoop(ctx)
		go s.memoryDreamLoop(ctx)
		go s.autoFreshSegmentLoop(ctx)
		go s.nudgeLoop(ctx)
		go s.larkTransferLoop(ctx)
		synctest.Wait()
		toggle := func(on bool) {
			_, err := s.updateSettings(ctx, func(v *Settings) error { v.IdleAutoRotate = &on; v.MemoryDreaming = &on; return nil })
			if err != nil {
				t.Fatal(err)
			}
			p := segmentrotate.NewPolicy(on, 1, 1, 10, 1, 1, true, false)
			s.conversationSwitches.autoFresh.SetOverridePolicy(&p)
			s.checks.fresh.Notify()
			l.on = on
			s.checks.nudge.Notify()
			s.checks.handoff.Notify()
			synctest.Wait()
		}
		for i := 1; i <= 10; i++ {
			prior := st.segments
			toggle(true)
			if l.nudges != 2*i-1 || l.handoffs != 2*i-1 || l.guests != 2*i-1 || st.segments != prior+1 {
				t.Fatal(i, l, st.segments)
			}
			time.Sleep(nudgeEvery)
			synctest.Wait()
			if l.nudges != 2*i || l.handoffs != 2*i || l.guests != 2*i {
				t.Fatal(i, l)
			}
			toggle(false)
			before, reads, segments := *l, st.settings, st.segments
			time.Sleep(12 * time.Minute)
			synctest.Wait()
			if before != *l || st.settings != reads || st.segments != segments {
				t.Fatal("disabled checks woke", i, l, st.settings, st.segments)
			}

		}
	})
}

type retainedWorkspaceStore struct {
	Store
	taskWorkspaceStore
	attempts int
}

func (p *retainedWorkspaceStore) ExpiredWorkspaceHeads(context.Context, string, time.Time) (map[string]string, error) {
	return map[string]string{"closed": "op"}, nil
}
func (p *retainedWorkspaceStore) TaskWorkspace(context.Context, string, string) (*taskworkspace.Record, error) {
	p.attempts++
	return nil, taskworkspace.FailureReason("workspace_drift", "inspect", "op", "", "", fmt.Errorf("checkout moved"))
}
func TestClosedWorkspaceRetryLogs(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var logs []string
		p := &retainedWorkspaceStore{}
		s := &Service{logf: func(format string, a ...any) { logs = append(logs, fmt.Sprintf(format, a...)) }}
		s.setStore(func() Store { return p })
		pass := func() { s.cleanupClosedTaskWorkspaces(t.Context(), time.Now()) }
		for i := 0; i <= 60; i++ {
			pass()
			time.Sleep(time.Minute)
		}
		if p.attempts != 6 || len(logs) != 2 || !strings.Contains(logs[0], "checkout moved") || !strings.Contains(logs[1], "5 repeats") {
			t.Fatal(p.attempts, logs)
		}
		s.workspaceCleanup.wake = make(chan struct{}, 1)
		s.workspaceCleanup.signal("closed")
		pass()
		if p.attempts != 7 {
			t.Fatal("new close did not bypass backoff")
		}
		_, _ = s.CleanupBackendWorkspace(t.Context(), "closed", "op", false, false)
		if p.attempts != 8 {
			t.Fatal("manual cleanup did not bypass backoff")
		}
	})
}

func TestBackgroundConfigFileChange(t *testing.T) {
	file := filepath.Join(t.TempDir(), "manager.json")
	if err := os.WriteFile(file, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	b := &BusHub{hello: Hello{KB: &assistantwire.KBSettings{}}}
	s := &Service{hub: b, repositoryConfig: file, checks: newBackgroundChecks(), logf: t.Logf}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.watchBackgroundConfig(ctx) }()
	defer func() { cancel(); <-done }()
	select {
	case <-s.checks.fresh:
	case <-time.After(5 * time.Second):
		t.Fatal("watcher did not start")
	}
	for _, on := range []bool{true, false} {
		next := fmt.Sprintf(`{"assistant":{"memory_dreaming":%t,"auto_fresh_segment":{"enabled":%t}},"kb":{"history":{"enabled":%t}}}`, on, on, on)
		if err := os.WriteFile(file+".next", []byte(next), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(file+".next", file); err != nil {
			t.Fatal(err)
		}
		select {
		case <-s.checks.dream:
		case <-time.After(5 * time.Second):
			t.Fatal("config notification missing", on)
		}
		h := b.helloNow()
		if h.Assistant.MemoryDreaming != on || h.KB.History.On() != on || s.autoFreshSegmentPolicy().Enabled() != on {
			t.Fatal("stale switches", on, h.KB.History)
		}
	}
}
