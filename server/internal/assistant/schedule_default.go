package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/nwverse/persona/server/internal/i18n"
)

const scheduleDefaultKey = "assistant.schedule_default_model"

type scheduleModel struct {
	InheritMain bool   `json:"inherit_main,omitempty"`
	Launcher    string `json:"launcher"`
	Model       string `json:"model"`
	Effort      string `json:"effort"`
	Speed       string `json:"speed"`
}

func (m scheduleModel) String() string {
	raw, _ := json.Marshal(m)
	return string(raw)
}

func (m scheduleModel) binding() ModelBinding {
	// Scheduled speed is a start parameter, not the phone-control ModelBinding.Speed.
	return ModelBinding{Provider: launcherProvider(m.Launcher), Model: m.Model, Effort: m.Effort}
}

func (s *Service) scheduleDefault(ctx context.Context) scheduleModel {
	if m := s.settings(ctx).ScheduleDefaultModel; m != nil {
		return *m
	}
	return scheduleModel{Launcher: "codex", Model: "gpt-6.3-astra", Effort: "medium", Speed: "standard"}
}

// Only an unconfigured task uses the whole default. Never merge its model or speed
// into an explicit choice, or persist it as a task override.
func (t Task) usesScheduleDefault(override ModelBinding) bool {
	return !t.continuesSource() && t.TerminalInstance == "" && t.Tier == "" && override == (ModelBinding{})
}

func (s *Service) scheduleModelFor(ctx context.Context, t Task, override ModelBinding) (scheduleModel, bool) {
	if !t.usesScheduleDefault(override) {
		return scheduleModel{}, false
	}
	m := s.scheduleDefault(ctx)
	return m, !m.InheritMain
}

func (s *Service) setScheduleDefault(ctx context.Context, raw json.RawMessage) (*ownChange, error) {
	var next scheduleModel
	if err := strictJSON(raw, &next); err != nil {
		return nil, err
	}
	if err := s.validateScheduleDefault(ctx, next); err != nil {
		return nil, err
	}
	before := s.scheduleDefault(ctx)
	if before == next {
		return &ownChange{summary: scheduleDefaultKey + " is unchanged"}, nil
	}
	if s.store() == nil {
		return nil, errors.New("no database on this manager")
	}
	return &ownChange{
		cardText: func(l i18n.Lang) string {
			return i18n.T(l, "assistant-settings_tool.change_schedule_default_model", i18n.Args{"before": before.String(), "after": next.String()})
		},
		apply: func(ctx context.Context) (string, error) {
			if _, err := s.updateSettings(ctx, func(v *Settings) error { v.ScheduleDefaultModel = &next; return nil }); err != nil {
				return "", err
			}
			s.settingsChanged(ctx)
			return fmt.Sprintf("%s is %s", scheduleDefaultKey, next), nil
		},
	}, nil
}

func (s *Service) validateScheduleDefault(ctx context.Context, next scheduleModel) error {
	if next.InheritMain {
		if next != (scheduleModel{InheritMain: true}) {
			return errors.New("inherit_main cannot be combined with a launcher, model, effort or speed")
		}
		return nil
	}
	if !launcherName.MatchString(next.Launcher) {
		return errors.New("a valid launcher is required")
	}
	if err := checkModelID(next.Model); err != nil {
		return err
	}
	if err := checkTaskSpeed(Task{Speed: next.Speed}); err != nil {
		return err
	}
	// Validate on the default computer now. Each run still checks its own target.
	machine := s.settings(ctx).MachineID
	known, err := s.checkTaskLauncher(ctx, machine, next.Launcher)
	if err != nil {
		return err
	}
	p := ModelPurpose{ID: "task.default", Kind: "launcher", CategoryID: "assistant", Parent: "assistant", MachineID: machine}
	if err := s.validateTaskExecutionModel(ctx, p, next.binding(), known); err != nil {
		return err
	}
	return s.checkTaskModelCapabilities(ctx, machine, next.binding())
}
