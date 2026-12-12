package assistant

import (
	"context"
	"fmt"
)

// This section is outside the cached snapshot. The node compares the whole
// section on every send, including sends to an already running conversation.
func (s *Service) ownerDecisionTurn(ctx context.Context, p ContextParams) string {
	if !s.ownersPersonal(ctx, p.MachineID, p.SessionID) {
		return ""
	}
	project, ok := s.ownerDecisionScope(ctx, p.MachineID, p.SessionID)
	if !ok {
		// The first turn can request its main-space context while Start is
		// still waiting for the node to return the new conversation ID.
		if _, known := s.managerOriginDecision(ctx, p.MachineID, p.SessionID, "", false); known {
			return ""
		}
		if space, starting, _ := s.startingSpace(p.MachineID, p.SessionID); !starting || space != "" {
			return ""
		}
	}
	return s.ownerDecisionSection(ctx, project)
}

func (s *Service) ownerDecisionHandoff(ctx context.Context, machine string, t *PlanTask, facts StartFacts) string {
	if facts.Guest || facts.Origin == OriginInbox || t.SkipProjectMemory || t.InboxItem != "" || machine == "" || machine != s.settings(ctx).MachineID {
		return ""
	}
	todo := s.todoForPlanContext(t)
	if todo.Origin != "" {
		if _, ok := s.ownerDecisionScope(ctx, machine, todo.Origin); !ok {
			return ""
		}
	}
	project := todo.Project
	if project == "" {
		if _, d, ok := s.directionForTodo(ctx, todo); ok {
			project = d.Project
		}
	}
	return s.ownerDecisionSection(ctx, project)
}

func (s *Service) ownerDecisionSection(ctx context.Context, project string) string {
	current, err := s.CurrentOwnerDecisions(ctx)
	if err != nil {
		s.logf("read owner decisions: %v", err)
		return ""
	}
	for _, d := range current {
		if d.Topic != verificationTopic || d.Project != project {
			continue
		}
		scope := "未指定项目的任务"
		if project != "" {
			scope = "项目 " + contextText(project)
		}
		var action string
		switch d.Choice {
		case selfTestChoice:
			action = "开发者自测通过即可，不再另派验收"
		case independentChoice:
			action = "另派独立验收"
		default:
			continue
		}
		return fmt.Sprintf("- 本人现行决定：仅限%s的合并后验收。派工和执行按此决定，%s。已取代旧个人偏好「%s」。旧清单和历史记忆中的同范围偏好失效。保留项目硬性要求、安全要求和本人本次明确例外。", scope, action, contextText(d.Replaces))
	}
	return ""
}
