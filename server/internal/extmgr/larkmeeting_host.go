package extmgr

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/nwverse/persona/server/internal/botport"
	"github.com/nwverse/persona/server/internal/i18n"
	"github.com/nwverse/persona/server/internal/recordingwire"
)

// The extension manager's side of the Lark meeting service (internal/modules/lark/meetingbot):
// a thin Host adapter and lazy lookup behind botport. When the lark module is absent or switched off,
// larkMeeting returns botport.NopMeetingService().

var _ botport.MeetingHost = (*larkMeetingHost)(nil)

type larkMeetingHost struct{ h *Manager }

func (a larkMeetingHost) BotClient() (botport.MeetingClient, string, string, string, bool) {
	b := &a.h.bots
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.loaded {
		_ = a.h.loadBotsLocked(context.Background())
	}
	if b.api == nil || !b.set.Enabled || b.set.Owner == nil {
		return nil, "", "", "", false
	}
	return b.api, b.set.Owner.OpenID, b.set.Owner.ChatID, b.info.OpenID, true
}

func (a larkMeetingHost) MeetingsEnabled() bool {
	b := &a.h.bots
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.loaded {
		_ = a.h.loadBotsLocked(context.Background())
	}
	return b.set.Enabled && b.set.Owner != nil && b.set.Features.Meetings
}

func (a larkMeetingHost) Capture() recordingwire.Capture {
	return a.h.RecordingCapture()
}

func (a larkMeetingHost) MeetingPreferences(ctx context.Context) (transcription, attendance string) {
	if a.h == nil || a.h.store == nil {
		return "", ""
	}
	if ctx == nil {
		ctx = context.Background()
	}
	readCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		readCtx, cancel = context.WithTimeout(ctx, botSettingsReadTimeout)
		defer cancel()
	}
	var stored struct {
		MeetingTranscriptionDefault *string `json:"meeting_transcription_default,omitempty"`
		MeetingAttendanceDefault    *string `json:"meeting_attendance_default,omitempty"`
	}
	if ok, err := a.h.store.Setting(readCtx, "assistant", &stored); err != nil || !ok {
		return "", ""
	}
	if stored.MeetingTranscriptionDefault != nil {
		transcription = strings.TrimSpace(*stored.MeetingTranscriptionDefault)
	}
	if stored.MeetingAttendanceDefault != nil {
		attendance = strings.TrimSpace(*stored.MeetingAttendanceDefault)
	}
	return transcription, attendance
}

func (a larkMeetingHost) RunContext() context.Context {
	b := &a.h.bots
	b.mu.Lock()
	defer b.mu.Unlock()
	return a.h.meetingRunContextLocked()
}

func (a larkMeetingHost) Logf(format string, args ...any) { a.h.logf(format, args...) }

func (a larkMeetingHost) UserLang() i18n.Lang { return a.h.userLang() }

func (a larkMeetingHost) UserLocation() *time.Location { return a.h.userLocation() }

func (a larkMeetingHost) WebBase() string {
	if a.h == nil || a.h.cfg == nil {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(a.h.cfg.PublicURL), "/")
}

func (a larkMeetingHost) DecorateOwnerCard(ctx context.Context, cardJSON string) string {
	if a.h == nil || cardJSON == "" {
		return cardJSON
	}
	b := &a.h.bots
	b.mu.Lock()
	set := b.set.copy()
	b.mu.Unlock()
	if set.Owner == nil || set.Owner.ChatID == "" {
		return cardJSON
	}
	return a.h.decorateFeishuDMCard(ctx, set, set.Owner.ChatID, cardJSON)
}

func (a larkMeetingHost) Audit(ctx context.Context, action string, detail map[string]any) {
	a.h.auditBot(ctx, botRecord{action: action, detail: detail})
}

func (a larkMeetingHost) IsMember() bool { return a.h.isMember() }

func (h *Manager) meetingRunContextLocked() context.Context {
	if h.bots.base != nil {
		return h.bots.base
	}
	if h.ctx != nil {
		return h.ctx
	}
	return context.Background()
}

// larkMeeting returns this manager's Lark meeting service, falling back to botport.NopMeetingService()
// when the lark module is absent, switched off, or has no meeting implementation wired.
func (h *Manager) larkMeeting() botport.MeetingService {
	if !botport.Available(h.modules()) {
		return botport.NopMeetingService()
	}
	h.bots.meetingMu.Lock()
	defer h.bots.meetingMu.Unlock()
	if h.bots.meeting == nil {
		h.bots.meeting = botport.NewMeetingService(&larkMeetingHost{h})
	}
	return h.bots.meeting
}

func (h *Manager) larkMeetingStart(ctx context.Context) {
	h.larkMeeting().Start(ctx)
}

// meetingBotSetting shares the paired bot's feature flag with the settings page.
func (h *Manager) meetingBotSetting() selfSetting {
	const key = "bots.feishu.features.meetings"
	l := h.userLang()
	title := i18n.T(l, "hub-channels.feature_meetings")
	get := func(ctx context.Context) (string, error) {
		if err := h.loadBotSettings(ctx); err != nil {
			return "", err
		}
		return strconv.FormatBool(h.botFeatures().Meetings), nil
	}
	return selfSetting{
		key: key, title: title,
		about: "Allow the paired Feishu bot to join meetings invited by the owner, save captions and shared materials, and prepare minutes. Off by default. No speaking.",
		value: "boolean",
		get:   get,
		set: func(ctx context.Context, raw json.RawMessage) (*selfChange, error) {
			var enabled *bool
			if err := json.Unmarshal(raw, &enabled); err != nil || enabled == nil {
				return nil, errors.New("meetings requires a boolean")
			}
			before, err := get(ctx)
			if err != nil {
				return nil, err
			}
			after := strconv.FormatBool(*enabled)
			if before == after {
				return &selfChange{summary: ss(l, "no_change", i18n.Args{"title": title})}, nil
			}
			return &selfChange{
				summary:        changeSummary(l, title, before, after),
				preview:        &settingPreview{before: before, after: after},
				proposalDigest: settingProposalDigest(key, "set", before, after),
				apply: func(ctx context.Context, _ map[string]string) (string, error) {
					if err := h.configureFeishu(ctx, nil, map[string]bool{"meetings": *enabled}); err != nil {
						return "", err
					}
					return get(ctx)
				},
			}, nil
		},
	}
}
