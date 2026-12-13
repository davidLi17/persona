package extmgr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/buswire"
	"github.com/nwverse/persona/server/internal/i18n"
)

func parseAutoDraft(raw json.RawMessage) (assistantwire.InboxAutoDraft, error) {
	var v assistantwire.InboxAutoDraft
	v.DelaySeconds = 60
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if !json.Valid(raw) || string(raw) == "null" || dec.Decode(&v) != nil || v.DelaySeconds < 1 || v.DelaySeconds > 3600 || len(v.Rules) > 100 {
		return v, errors.New("expected enabled, delay_seconds (1–3600) and up to 100 rules")
	}
	seen := map[[3]string]bool{}
	for i, r := range v.Rules {
		r.Source, r.Value = strings.TrimSpace(r.Source), strings.TrimSpace(r.Value)
		k := [3]string{r.Source, r.Tag, r.Value}
		if r.Source == "" || r.Value == "" || (r.Tag != "sender" && r.Tag != "chat" && r.Tag != "repo") || (r.Mode != "auto" && r.Mode != "manual") || seen[k] {
			return v, errors.New("each rule needs a unique source, tag (sender/chat/repo), value and mode (auto/manual)")
		}
		seen[k] = true
		v.Rules[i] = r
	}
	v.Since = time.Time{}
	return v, nil
}

func (h *Manager) saveAutoDraft(ctx context.Context, v assistantwire.InboxAutoDraft) (inboxTwinSetting, error) {
	if h.store == nil {
		return inboxTwinSetting{}, errInboxTwinReadOnly
	}
	h.inbox.twinMu.Lock()
	defer h.inbox.twinMu.Unlock()
	current, err := h.inboxTwin(ctx)
	if err != nil {
		return inboxTwinSetting{}, err
	}
	// A new opt-in only applies to newly arrived activity, never the existing backlog.
	if v.Enabled {
		v.Since = time.Now().UTC()
	}
	if err = h.store.PutSetting(ctx, autoDraftKey, v); err != nil {
		return inboxTwinSetting{}, err
	}
	current.AutoDraft = v
	notify, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := buswire.Call(notify, assistantCaller(h.callAssistant), assistantwire.InboxTwinChangedMethod, assistantwire.InboxTwinChanged{Enabled: current.Enabled}); err != nil {
		h.kickInbox()
	}
	return current, nil
}

func (h *Manager) autoDraftSetting() selfSetting {
	l := h.userLang()
	title := ss(l, "title_inbox_auto_draft")
	get := func(ctx context.Context) (string, error) {
		s, err := h.inboxTwin(ctx)
		if err != nil {
			return "", err
		}
		s.AutoDraft.Since = time.Time{}
		b, err := json.Marshal(s.AutoDraft)
		return string(b), err
	}
	return selfSetting{key: autoDraftKey, title: title,
		about: "Automatically research and draft replies for complex incoming messages. Never send. Off by default. Only matching auto rules opt in. Sender overrides chat, then repo.",
		value: `Read first, then set the entire object preserving other rules: {"enabled":true,"delay_seconds":60,"rules":[{"source":"mail","tag":"sender","value":"name@example.org","mode":"auto"}]}. Use exact inbox mute options (source and sender/chat/repo tag and value), auto/manual, 1–3600 seconds.`,
		get:   get, set: func(ctx context.Context, raw json.RawMessage) (*selfChange, error) {
			v, err := parseAutoDraft(raw)
			if err != nil {
				return nil, err
			}
			before, err := get(ctx)
			if err != nil {
				return nil, err
			}
			b, _ := json.Marshal(v)
			after := string(b)
			if before == after {
				return &selfChange{summary: ss(l, "no_change", i18n.Args{"title": title})}, nil
			}
			return &selfChange{summary: changeSummary(l, title, before, after), preview: &settingPreview{before: before, after: after},
				proposalDigest: settingProposalDigest(autoDraftKey, "set", before, after),
				apply: func(ctx context.Context, _ map[string]string) (string, error) {
					_, err := h.saveAutoDraft(ctx, v)
					return after, err
				}}, nil
		}}
}
