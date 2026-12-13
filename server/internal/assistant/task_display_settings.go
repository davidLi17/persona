package assistant

import (
	"context"
	"encoding/json"
	"strconv"

	"github.com/nwverse/persona/server/internal/i18n"
)

func (s *Service) taskDisplaySettings(actions []string) []ownSetting {
	var settings []ownSetting
	for _, opt := range []struct {
		key, title, about string
		field             func(*Settings) **bool
	}{
		{"verify_drawer", "To verify drawer", "Show the result and deliverables first in the main chat's To verify drawer.", func(v *Settings) **bool { return &v.VerifyDrawer }},
		{"review_report", "Task review summaries", "Show review reasons and fold the latest task report.", func(v *Settings) **bool { return &v.ReviewReport }},
		{"todo_detail_layout", "To-do detail layout", "Show instructions, scheduling controls and linked Agents first.", func(v *Settings) **bool { return &v.TodoDetailLayout }},
	} {
		enabled := func(ctx context.Context) bool { v := s.settings(ctx); return quietOn(*opt.field(&v)) }
		title := func(l i18n.Lang) string { return i18n.T(l, "assistant-settings_tool.title_"+opt.key) }
		settings = append(settings, ownSetting{
			Setting:   Setting{Key: "assistant." + opt.key, Title: opt.title, About: opt.about, Actions: actions, Value: "true or false (default true)"},
			get:       func(ctx context.Context) (string, error) { return strconv.FormatBool(enabled(ctx)), nil },
			cardTitle: title,
			set: func(ctx context.Context, raw json.RawMessage) (*ownChange, error) {
				var value *bool
				if err := json.Unmarshal(raw, &value); err != nil || value == nil {
					return nil, i18n.Err("assistant-settings_tool.bad_idle_auto_rotate")
				}
				l := s.lang(ctx)
				return s.setBoolSetting(ctx, raw, enabled, i18n.T(l, "assistant-settings_tool.task_display_unchanged"),
					func(l i18n.Lang, before, after string) string { return title(l) + " · " + before + " → " + after },
					opt.field, i18n.T(l, "assistant-settings_tool.task_display_saved"))
			},
		})
	}
	return settings
}
