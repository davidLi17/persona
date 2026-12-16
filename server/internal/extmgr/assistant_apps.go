package extmgr

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/connector"
)

// What the assistant asks of the connectors and the extensions for its directory (app.call connectors.*,
// plugins.*), answered here in its process; the hub answered it before (its assistant_apps.go).

func (h *Manager) assistantAppCall(ctx context.Context, p assistantwire.AppCall) (any, error) {
	var a struct {
		Cached    bool     `json:"cached"`
		MachineID string   `json:"machine_id"`
		Names     []string `json:"names"`
		TZ        string   `json:"tz"`
		// BaseDigest: the digest of the hub's own part of the CLAUDE.md the instructions go with (plugins.assistant for
		// the assistant's own space; extension_assistant_data.go).
		BaseDigest string `json:"base_digest"`
		// Projects: plugins.project_context's project slugs.
		Projects []string `json:"projects"`
	}
	if len(p.Params) > 0 {
		if err := json.Unmarshal(p.Params, &a); err != nil {
			return nil, err
		}
	}
	switch p.AppID + " " + p.Method {
	case assistantwire.AppConnectors + " " + assistantwire.ConnectorsSignedIn:
		signedIn := h.signedInConnectors(ctx)
		clis := map[string]string{}
		for _, id := range signedIn {
			if c := h.connectors.Get(id); c != nil && c.Manifest().CLI != "" {
				clis[c.Manifest().CLI] = id
			}
		}
		return map[string]any{"connectors": signedIn, "clis": clis, "lark_cli": h.cfg != nil && h.cfg.Lark.CLI != nil}, nil
	case assistantwire.AppConnectors + " " + assistantwire.ConnectorsSnapshots:
		if a.Cached {
			return h.cachedConnectorSnapshots(ctx, a.TZ), nil
		}
		return map[string]any{"snapshots": h.connectorSnapshots(ctx, a.TZ)}, nil
	case assistantwire.AppConnectors + " " + assistantwire.ConnectorsLarkReply:
		return h.observeLarkReply(ctx, p.Params)
	case assistantwire.AppConnectors + " " + assistantwire.ConnectorsLarkTopic:
		return h.observeLarkTopic(ctx, p.Params)
	case assistantwire.AppPlugins + " " + assistantwire.PluginsAssistant:
		return map[string]any{"instructions": h.extensions.extensionInstructions(ctx, a.BaseDigest), "skills": h.extensions.extensionSkillsFor(a.MachineID, h.skillPlatform(a.MachineID))}, nil
	case assistantwire.AppPlugins + " " + assistantwire.PluginsProjectContext: // extension_prompt_context.go
		return assistantwire.ExtensionContextResult{Blocks: h.extensions.projectContext(a.Projects)}, nil
	case assistantwire.AppPlugins + " " + assistantwire.PluginsInboxContext:
		return h.extensions.inboxContext(), nil
	case assistantwire.AppPlugins + " " + assistantwire.PluginsSkillsNeed:
		// Marked rather than forgotten: a skill with programs sends its files only when marked (extensionSkillsFor),
		// every other one whenever the digest kept is not its own.
		v, _ := h.extensions.skillsSent.LoadOrStore(a.MachineID, &sync.Map{})
		for _, n := range a.Names {
			v.(*sync.Map).Store(n, skillNeeded{})
		}
		return map[string]any{}, nil
	}
	return nil, errNoAppMethod
}

// signedInConnectors are the connectors that are ok or rate limited (switched on and signed in).
func (h *Manager) signedInConnectors(ctx context.Context) []string {
	out := []string{}
	if h.connectors == nil {
		return out
	}
	for _, c := range h.connectors.All() {
		if st := connector.StatusOf(ctx, c).State; st == connector.StateOK || st == connector.StateRateLimited {
			out = append(out, c.ID())
		}
	}
	return out
}

// connectorSnapshots are the live states of the signed-in connectors that keep one (connector.Snapshot: a chat service
// through a plugin), asked at once and waited for 3 seconds; those that do not answer in time are left out
// (connectors.snapshots; tz is the user's zone, "" this machine's guess).
func (h *Manager) connectorSnapshots(ctx context.Context, tz string) []connector.SnapshotData {
	out := []connector.SnapshotData{}
	if h.connectors == nil {
		return out
	}
	if tz == "" {
		tz = h.userLocation().String()
	}
	ctx, cancel := context.WithTimeout(ctx, connectorTimeout)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	for slot, c := range h.connectors.All() {
		sn, ok := connector.As[connector.Snapshot](c)
		if !ok || connector.StatusOf(ctx, c).State != connector.StateOK {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, err := h.readConnectorSnapshot(ctx, sn, tz, slot)
			if err != nil {
				return
			}
			mu.Lock()
			out = append(out, d)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

const (
	connectorFresh     = 45 * time.Second
	connectorExpiry    = 5 * time.Minute
	connectorRetry     = 5 * time.Second
	connectorFirstWait = 100 * time.Millisecond
	connectorTimeout   = 3 * time.Second
)

// The manager owns the only copy across turns. Refreshes are demand driven,
// independent of both the caller's lifetime and other connectors' deadlines.
type snapshotCache struct {
	mu      sync.Mutex
	seq     uint64
	entries map[string]*snapshotEntry
}

type snapshotEntry struct {
	source             connector.Connector
	account, via, zone string
	seq                uint64
	done               chan struct{}
	cancel             context.CancelFunc
	data               connector.SnapshotData
	at, retry          time.Time
}

func (c *snapshotCache) dropLocked(id string) {
	if e := c.entries[id]; e != nil && e.cancel != nil {
		e.cancel()
	}
	delete(c.entries, id)
}

func (c *snapshotCache) forget(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.dropLocked(id)
}

func (c *snapshotCache) forgetExtension(extension string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, e := range c.entries {
		src, ok := e.source.(connector.IdentifiedConnector)
		if !ok {
			continue
		}
		if identity, ok := src.ExtensionIdentity(); ok && identity.Extension == extension {
			c.dropLocked(id)
		}
	}
}

func (e *snapshotEntry) matches(src connector.Connector, st connector.Status, zone string) bool {
	return e != nil && reflect.ValueOf(e.source) == reflect.ValueOf(src) &&
		e.account == st.Account && e.via == st.Via && e.zone == zone && !st.LoginRefused &&
		(st.State == connector.StateOK || st.State == connector.StateRateLimited || st.State == connector.StateError)
}

func (h *Manager) cachedConnectorSnapshots(ctx context.Context, zone string) map[string]any {
	if zone == "" {
		zone = h.userLocation().String()
	}
	cache := &h.snapshots
	cache.mu.Lock()
	cold := cache.entries == nil
	if cold {
		cache.entries = make(map[string]*snapshotEntry)
	}
	var first []<-chan struct{}
	var order []string
	seen := make(map[string]bool)
	// The registry and program status are in memory. Only Snapshot calls
	// cross into connector programs and those always run outside the lock.
	for slot, src := range h.connectors.All() {
		sn, ok := connector.As[connector.Snapshot](src)
		if !ok {
			continue
		}
		id, st := src.ID(), connector.StatusOf(ctx, src)
		e := cache.entries[id]
		if !e.matches(src, st, zone) {
			cache.dropLocked(id)
			if st.State != connector.StateOK || st.LoginRefused {
				continue
			}
			e = &snapshotEntry{source: src, account: st.Account, via: st.Via, zone: zone}
			cache.entries[id] = e
		}
		order = append(order, id)
		seen[id] = true
		if st.State != connector.StateOK || e.done != nil || time.Since(e.at) < connectorFresh || time.Now().Before(e.retry) {
			continue
		}
		parent := h.ctx
		if parent == nil {
			parent = context.Background()
		}
		read, cancel := context.WithTimeout(parent, connectorTimeout)
		cache.seq++
		e.seq, e.done, e.cancel = cache.seq, make(chan struct{}), cancel
		if cold {
			first = append(first, e.done)
		}
		go h.refreshSnapshot(read, cancel, id, sn, zone, slot, e.seq, e.done)
	}
	for id := range cache.entries {
		if !seen[id] {
			cache.dropLocked(id)
		}
	}
	if len(first) != 0 {
		cache.mu.Unlock()
		wait, cancel := context.WithTimeout(ctx, connectorFirstWait)
	waitFirst:
		for _, done := range first {
			select {
			case <-done:
			case <-wait.Done():
				break waitFirst
			}
		}
		cancel()
		cache.mu.Lock()
	}
	defer cache.mu.Unlock()

	out := []connector.SnapshotData{}
	result := map[string]any{}
	now := time.Now()
	for _, id := range order {
		e := cache.entries[id]
		if e == nil || e.zone != zone {
			continue
		}
		if cold {
			// Account or switch may have changed during the first wait.
			src := h.connectors.Get(id)
			if src == nil || !e.matches(src, connector.StatusOf(ctx, src), zone) {
				cache.dropLocked(id)
				continue
			}
		}
		age := now.Sub(e.at)
		if age >= connectorExpiry {
			e.data = connector.SnapshotData{}
			result["pending"] = true
			continue
		}
		out = append(out, e.data)
		if age >= connectorFresh {
			// Merged sections carry the oldest contributing update.
			for key, used := range map[string]bool{"chats_as_of": e.data.Chats != nil, "calendar_as_of": e.data.Meetings != nil} {
				if old, ok := result[key].(time.Time); used && (!ok || e.at.Before(old)) {
					result[key] = e.at
				}
			}
		}
	}
	result["snapshots"] = out
	return result
}

func (h *Manager) refreshSnapshot(ctx context.Context, cancel context.CancelFunc, id string, sn connector.Snapshot, zone string, slot int, seq uint64, done chan struct{}) {
	defer close(done)
	defer cancel()
	data, err := h.readConnectorSnapshot(ctx, sn, zone, slot)
	cache := &h.snapshots
	cache.mu.Lock()
	defer cache.mu.Unlock()
	e := cache.entries[id]
	if e == nil || e.seq != seq {
		return
	}
	e.done, e.cancel = nil, nil
	src := h.connectors.Get(id)
	if src == nil || !e.matches(src, connector.StatusOf(ctx, src), zone) {
		cache.dropLocked(id)
		return
	}
	if err != nil {
		e.retry = time.Now().Add(connectorRetry)
		return
	}
	// Empty is authoritative too. Never merge an earlier successful list.
	e.data, e.at, e.retry = data, time.Now(), time.Time{}
}

// Never log connector payloads, identities or error text here.
func (h *Manager) readConnectorSnapshot(ctx context.Context, sn connector.Snapshot, tz string, slot int) (connector.SnapshotData, error) {
	start := time.Now()
	type reply struct {
		data connector.SnapshotData
		err  error
	}
	result := make(chan reply, 1)
	go func() {
		data, err := sn.Snapshot(ctx, tz)
		result <- reply{data, err}
	}()
	var r reply
	select {
	case r = <-result:
	case <-ctx.Done():
	}
	// A reply and its deadline may become ready at the same instant.
	if deadline, ok := ctx.Deadline(); ok && !time.Now().Before(deadline) {
		r.err = context.DeadlineExceeded
	} else if ctx.Err() != nil {
		r.err = ctx.Err()
	}
	if h.opts.Logf != nil {
		h.logf("assistant: live snapshot source=connector[%d] elapsed=%s ok=%t timeout=%t", slot, time.Since(start).Round(time.Millisecond), r.err == nil, errors.Is(r.err, context.DeadlineExceeded))
	}
	return r.data, r.err
}

// githubLogin is the GitHub connector's account (the persona tiers' level); known false while it has not said yet. It
// is whichever connector holds the id, the hub's own or an extension's that took it over, read through its status
// (docs/extensions/extensions.md "GitHub: from hub to extension"): only the hub's type used to count, so with the
// extension's the tiers fell to the lowest.
func (h *Manager) githubLogin(ctx context.Context) (login string, known bool) {
	acc, ok := connector.As[connector.Accounts](h.connectors.Get("github"))
	if !ok {
		return "", true
	}
	st := acc.Status(ctx)
	if st.Account != "" {
		return strings.TrimSpace(st.Account), true
	}
	return "", st.State != ""
}
