package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/i18n"
)

func (v *Settings) advisorEnabled() bool {
	return v.ClaudeAdvisorEnabled != nil && *v.ClaudeAdvisorEnabled
}

func (v *Settings) advisorModel() string {
	if v.ClaudeAdvisorModel != "" {
		return v.ClaudeAdvisorModel
	}
	return assistantwire.DefaultClaudeAdvisor
}

func putClaudeAdvisor(v Settings, p map[string]any) {
	delete(p, "claude_advisor_model")
	if v.advisorEnabled() {
		p["claude_advisor_model"] = v.advisorModel()
	}
}

func (s *Service) advisorEnabled(ctx context.Context) bool {
	v := s.settings(ctx)
	return v.advisorEnabled()
}

func (s *Service) setAdvisorEnabled(ctx context.Context, raw json.RawMessage) (*ownChange, error) {
	return s.setBoolSetting(ctx, raw, s.advisorEnabled, "assistant.advisor_enabled is unchanged",
		func(_ i18n.Lang, before, after string) string { return "顾问：" + before + " → " + after },
		func(v *Settings) **bool { return &v.ClaudeAdvisorEnabled },
		"assistant.advisor_enabled is %v from the next Claude assistant turn.")
}

func (s *Service) setAdvisorModel(ctx context.Context, raw json.RawMessage) (*ownChange, error) {
	var model string
	if json.Unmarshal(raw, &model) != nil || !s.validAdvisor(ctx, model) {
		return nil, errors.New("unsupported advisor model")
	}
	v := s.settings(ctx)
	before := v.advisorModel()
	if before == model {
		return &ownChange{summary: "assistant.advisor_model is unchanged"}, nil
	}
	if s.store() == nil {
		return nil, errors.New("no database on this hub")
	}
	return &ownChange{cardText: func(_ i18n.Lang) string { return "顾问模型：" + before + " → " + model },
		apply: func(ctx context.Context) (string, error) {
			if _, err := s.updateSettings(ctx, func(v *Settings) error { v.ClaudeAdvisorModel = model; return nil }); err != nil {
				return "", err
			}
			s.settingsChanged(ctx)
			return fmt.Sprintf("assistant.advisor_model is %s now", model), nil
		}}, nil
}
