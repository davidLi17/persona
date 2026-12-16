package extmgr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/connector"
)

type snapshotProbe struct {
	id    string
	state connector.Status
	calls atomic.Int32
	delay time.Duration
	data  connector.SnapshotData
	err   error
}

func (p *snapshotProbe) ID() string   { return p.id }
func (p *snapshotProbe) Name() string { return p.id }
func (p *snapshotProbe) ExtensionIdentity() (connector.ExtensionIdentity, bool) {
	return connector.ExtensionIdentity{Extension: "example-" + p.id}, true
}
func (p *snapshotProbe) Manifest() connector.Manifest {
	return connector.Manifest{Capabilities: []connector.Capability{connector.CapStatus, connector.CapSnapshot}}
}
func (p *snapshotProbe) Status(context.Context) connector.Status { return p.state }
func (p *snapshotProbe) Snapshot(ctx context.Context, zone string) (connector.SnapshotData, error) {
	p.calls.Add(1)
	d, err := p.data, p.err
	// Deliberately ignore cancellation to exercise a late reply.
	time.Sleep(p.delay)
	return d, err
}

func newSnapshotManager(t *testing.T, probes ...*snapshotProbe) *Manager {
	h := &Manager{ctx: t.Context(), connectors: connector.NewRegistry(nil)}
	for _, p := range probes {
		p.state = connector.Status{State: connector.StateOK, Account: "private-account"}
		if err := h.connectors.Add(p); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

func probeChat(name string) connector.SnapshotData {
	return connector.SnapshotData{Chats: &connector.SnapshotChats{AtMe: []connector.SnapshotChat{{Name: name, Unread: 1}}}}
}

func TestSplitSnapshotIndependentRefresh(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		fast := &snapshotProbe{id: "chat", delay: 20 * time.Millisecond, data: probeChat("private-first")}
		slow := &snapshotProbe{id: "cal", delay: 3 * time.Second, data: connector.SnapshotData{Meetings: []connector.SnapshotMeeting{{Title: "private-meeting"}}}}
		h := newSnapshotManager(t, slow, fast)
		var logs strings.Builder
		var mu sync.Mutex
		h.opts.Logf = func(f string, a ...any) {
			mu.Lock()
			defer mu.Unlock()
			fmt.Fprintf(&logs, f+"\n", a...)
		}
		read := func() string {
			out, err := h.assistantAppCall(t.Context(), assistantwire.AppCall{AppID: assistantwire.AppConnectors, Method: assistantwire.ConnectorsSnapshots, Params: json.RawMessage(`{"tz":"UTC","cached":true}`)})
			if err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(out)
			if err != nil {
				t.Fatal(err)
			}
			return string(b)
		}
		start := time.Now()
		if got := read(); !strings.Contains(got, "private-first") || !strings.Contains(got, `"pending":true`) || time.Since(start) != connectorFirstWait {
			t.Fatal(got, time.Since(start))
		}
		start = time.Now()
		if got := read(); !strings.Contains(got, "private-first") || time.Since(start) != 0 {
			t.Fatal(got, time.Since(start))
		}
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if fast.calls.Load() != 1 || slow.calls.Load() != 1 || !strings.Contains(logs.String(), "timeout=true") || strings.Contains(logs.String(), "private-") {
			t.Fatalf("calls: %d %d, logs %s", fast.calls.Load(), slow.calls.Load(), logs.String())
		}
		t.Log(logs.String())
		fast.data = probeChat("private-new")
		time.Sleep(connectorFresh)
		start = time.Now()
		if got := read(); !strings.Contains(got, "chats_as_of") || time.Since(start) != 0 {
			t.Fatal(got)
		}
		time.Sleep(21 * time.Millisecond)
		synctest.Wait()
		if got := read(); !strings.Contains(got, "private-new") || strings.Contains(got, "private-first") || fast.calls.Load() != 2 || slow.calls.Load() != 2 {
			t.Fatal(got)
		}
		time.Sleep(3 * time.Second)
	})
}

func TestSplitSnapshotFailureExpiryEmptyAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &snapshotProbe{id: "both", data: probeChat("previous")}
		p.data.Meetings = []connector.SnapshotMeeting{{Title: "previous"}}
		h := newSnapshotManager(t, p)
		read := func() map[string]any { return h.cachedConnectorSnapshots(t.Context(), "UTC") }
		count := func(v map[string]any) int { return len(v["snapshots"].([]connector.SnapshotData)) }
		at := time.Now()
		if count(read()) != 1 {
			t.Fatal("missing cold result")
		}
		p.err = errors.New("offline")
		time.Sleep(connectorFresh)
		v := read()
		synctest.Wait()
		if count(v) != 1 || v["chats_as_of"] != at || v["calendar_as_of"] != at {
			t.Fatal(v)
		}
		if count(read()) != 1 || p.calls.Load() != 2 {
			t.Fatal("lost stale cache or retried immediately")
		}
		time.Sleep(connectorExpiry - connectorFresh)
		if v = read(); count(v) != 0 || v["pending"] != true {
			t.Fatal(v)
		}
		synctest.Wait()
		p.data, p.err = probeChat("back"), nil
		time.Sleep(connectorRetry)
		read()
		synctest.Wait()
		if d := read()["snapshots"].([]connector.SnapshotData); len(d) != 1 || d[0].Chats.AtMe[0].Name != "back" {
			t.Fatal(d)
		}
		p.data = connector.SnapshotData{}
		time.Sleep(connectorFresh)
		read()
		synctest.Wait()
		if d := read()["snapshots"].([]connector.SnapshotData); len(d) != 1 || d[0].Chats != nil || d[0].Meetings != nil {
			t.Fatal(d)
		}
	})
}

func TestSplitSnapshotInvalidationAndLateRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := &snapshotProbe{id: "chat", data: probeChat("old")}
		h := newSnapshotManager(t, p)
		read := func(zone string) string {
			v := h.cachedConnectorSnapshots(t.Context(), zone)
			b, _ := json.Marshal(v)
			return string(b)
		}
		if !strings.Contains(read("UTC"), "old") {
			t.Fatal("cold")
		}
		p.state.State = connector.StateNotSignedIn
		if strings.Contains(read("UTC"), "old") || len(h.snapshots.entries) != 0 {
			t.Fatal("signed out")
		}
		p.state.State = connector.StateOK
		p.delay = 2 * time.Second
		read("UTC")
		synctest.Wait()
		p.state.Account = "new-account"
		p.data, p.delay = probeChat("new"), time.Millisecond
		if strings.Contains(read("UTC"), "old") {
			t.Fatal("switched")
		}
		time.Sleep(3 * time.Second)
		synctest.Wait()
		if got := read("UTC"); !strings.Contains(got, "new") || strings.Contains(got, "old") {
			t.Fatal(got)
		}
		p.data = probeChat("zone")
		if strings.Contains(read("Asia/Shanghai"), "new") {
			t.Fatal("zone")
		}
		time.Sleep(time.Second)
		if !strings.Contains(read("Asia/Shanghai"), "zone") {
			t.Fatal("no new zone result")
		}
		if err := h.connectors.SetEnabled(p.id, false); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(read("Asia/Shanghai"), "zone") || len(h.snapshots.entries) != 0 {
			t.Fatal("disabled")
		}
		if err := h.connectors.SetEnabled(p.id, true); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSplitSnapshotBindingChanges(t *testing.T) {
	h, _ := newConnectorChannels(t, "example")
	p := &snapshotProbe{id: "example", state: connector.Status{State: connector.StateOK}, data: probeChat("previous")}
	if err := h.connectors.Add(p); err != nil {
		t.Fatal(err)
	}
	h.cachedConnectorSnapshots(t.Context(), "UTC")
	if len(h.snapshots.entries) != 1 {
		t.Fatal("cold")
	}
	h.snapshots.forgetExtension("example-other")
	if len(h.snapshots.entries) != 1 {
		t.Fatal("unrelated extension cleared the cache")
	}
	h.snapshots.forgetExtension("example-example")
	if len(h.snapshots.entries) != 0 {
		t.Fatal("extension credentials changed")
	}
	h.cachedConnectorSnapshots(t.Context(), "UTC")
	if err := h.connectorLogout(t.Context(), p.id, &signInConnector{secrets: h.secretsFor(p.id)}); err != nil {
		t.Fatal(err)
	}
	h.snapshots.mu.Lock()
	left := len(h.snapshots.entries)
	h.snapshots.mu.Unlock()
	if left != 0 {
		t.Fatal("logout did not immediately clear the cache")
	}
	h.cachedConnectorSnapshots(t.Context(), "UTC")
	if err := h.setConnectorEnabled(t.Context(), p.id, false); err != nil {
		t.Fatal(err)
	}
	h.snapshots.mu.Lock()
	left = len(h.snapshots.entries)
	h.snapshots.mu.Unlock()
	if left != 0 {
		t.Fatal("disabling did not immediately clear the cache")
	}
	if err := h.setConnectorEnabled(t.Context(), p.id, true); err != nil {
		t.Fatal(err)
	}
}
