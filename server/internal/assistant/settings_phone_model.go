package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/nwverse/persona/server/internal/i18n"
)

const phoneModelPurpose = "extension.persona-phone"

// The settings tool writes the same revisioned record as the purpose editor.
func (s *Service) setPhoneModel(ctx context.Context, v json.RawMessage) (*ownChange, error) {
	var in struct{ Provider, Model, Effort, Speed json.RawMessage }
	if err := strictModelParams(v, &in); err != nil || (in.Provider == nil && in.Model == nil && in.Effort == nil && in.Speed == nil) {
		return nil, errors.New("expected phone model fields: provider, model, effort, speed")
	}
	providers := s.modelProviders(ctx)
	p, err := s.modelPurpose(ctx, phoneModelPurpose, providers)
	if err != nil {
		return nil, err
	}
	b, err := patchModel(p.Override, modelPatch{Provider: in.Provider, Model: in.Model, Effort: in.Effort, Speed: in.Speed})
	if err != nil {
		return nil, err
	}
	base, _, err := s.modelBaseline(ctx, p)
	if err != nil {
		return nil, err
	}
	next := effectiveModel(p, base, b)
	if err = s.validateModel(ctx, p, next, providers); err != nil {
		return nil, err
	}
	summary := fmt.Sprintf("手机操控使用 %s，速度 %s，关闭候选列表", modelGroupCardBinding(s.lang(ctx), next), orNone(next.Speed))
	return &ownChange{revision: &p.Revision, applyChecksProposal: true,
		cardText: func(i18n.Lang) string { return summary },
		apply: func(ctx context.Context) (string, error) {
			s.models.mu.Lock()
			defer s.models.mu.Unlock()
			if err := s.writeModelRecord(ctx, p.ID, p.Revision, b, &candidateSetting{Mode: candidatesOff}, true); err != nil {
				return "", err
			}
			return summary, nil
		},
	}, nil
}
