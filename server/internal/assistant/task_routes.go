package assistant

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	approvalops "github.com/nwverse/persona/server/internal/approval"
	"github.com/nwverse/persona/server/internal/i18n"
	"github.com/nwverse/persona/server/internal/proto"
)

const taskRoutesKey = "assistant.task_routes"

// WorkRole selects launch defaults only. Role still controls who may supervise.
type TaskRoute struct {
	Project   string `json:"project,omitempty"`
	Direction string `json:"direction,omitempty"`
	WorkRole  string `json:"work_role,omitempty"`
	Machine   string `json:"machine,omitempty"`
	Pool      string `json:"pool,omitempty"`
	Tier      string `json:"tier,omitempty"`
	Launcher  string `json:"launcher,omitempty"`
	Model     string `json:"model,omitempty"`
	Effort    string `json:"effort,omitempty"`
	Speed     string `json:"speed,omitempty"`
}

func validWorkRole(role string) bool {
	switch role {
	case "", "research", "code", "review":
		return true
	}
	return false
}

func validateTaskRoutes(routes []TaskRoute) error {
	seen := map[[3]string]bool{}
	for i := range routes {
		r := &routes[i]
		for _, v := range []*string{&r.Project, &r.Direction, &r.WorkRole, &r.Machine, &r.Pool, &r.Tier, &r.Launcher, &r.Model, &r.Effort, &r.Speed} {
			*v = strings.TrimSpace(*v)
			if strings.ContainsAny(*v, "\r\n\x00") {
				return fmt.Errorf("task_routes[%d]: invalid value", i)
			}
		}
		key := [3]string{r.Project, r.Direction, r.WorkRole}
		if seen[key] {
			return fmt.Errorf("task_routes[%d]: duplicate project, direction and work_role", i)
		}
		seen[key] = true
		if !validWorkRole(r.WorkRole) || !proto.ValidSpeed(r.Speed) || r.Effort != "" && !slices.Contains(proto.CodexEffortLevels, r.Effort) || r.Model != "" && !proto.ValidModelID(r.Model) {
			return fmt.Errorf("task_routes[%d]: invalid work_role, effort, speed or model", i)
		}
		if cmp.Or(r.Machine, r.Pool, r.Tier, r.Launcher, r.Model, r.Effort, r.Speed) == "" {
			return fmt.Errorf("task_routes[%d]: missing defaults", i)
		}
	}
	return nil
}

// Prefer more selectors, then project over direction over role. Each field
// inherits separately. A named tier owns its launch parameters unless overridden
// on that same rule or by the caller.
func (s *Service) routeTask(ctx context.Context, t *PlanTask, origin string) error {
	t.WorkRole = strings.TrimSpace(t.WorkRole)
	if !validWorkRole(t.WorkRole) {
		return fmt.Errorf("unknown work_role %q", t.WorkRole)
	}
	rules := s.settings(ctx).TaskRoutes
	if len(rules) == 0 {
		return nil
	}
	facts := *t
	facts.Supervisor = cmp.Or(t.Supervisor, origin)
	direction, project := s.taskDirectionAndProject(ctx, &facts)
	bySelector := make(map[[3]string]*TaskRoute, len(rules))
	for i := range rules {
		r := &rules[i]
		bySelector[[3]string{r.Project, r.Direction, r.WorkRole}] = r
	}
	if strings.TrimSpace(t.Pool) != "" {
		return nil
	}
	// The order is independent of the order of rows on the settings page.
	role := t.WorkRole
	selectors := [][3]string{
		{project, direction, role}, {project, direction, ""}, {project, "", role}, {"", direction, role},
		{project, "", ""}, {"", direction, ""}, {"", "", role}, {},
	}
	for _, key := range selectors {
		r := bySelector[key]
		if r == nil {
			continue
		}
		if t.PlacementConstraints == nil && t.Machine == "" && t.Pool == "" {
			t.Machine, t.Pool = r.Machine, r.Pool
		}
		if t.Tier != "" {
			continue
		}
		if t.Launcher == "" && t.Model == "" {
			t.Tier = r.Tier
			t.Launcher = r.Launcher
		}
		t.Model = cmp.Or(t.Model, r.Model)
		t.Effort = cmp.Or(t.Effort, r.Effort)
		t.Speed = cmp.Or(t.Speed, r.Speed)
	}
	return nil
}

// handoffDefaults previews the same placement and model choices as task_plan.
// New Agent remains responsible for the owner's final choice and permission mode.
func (s *Service) handoffDefaults(ctx context.Context, todo Todo, fallback string) (*TaskRoute, error) {
	if len(s.settings(ctx).TaskRoutes) == 0 {
		return nil, nil
	}
	t := PlanTask{TodoID: todo.ID, Parent: todo.PartOf, Project: todo.Project, DirectionID: todo.DirectionID}
	if todo.PlanID != "" {
		if plan, err := s.loadPlan(ctx, todo.PlanID); err == nil {
			for _, task := range plan.Tasks {
				if task.TodoID == todo.ID {
					t.WorkRole = task.WorkRole
					break
				}
			}
		}
	}
	if err := s.routeTask(ctx, &t, todo.Origin); err != nil {
		return nil, err
	}
	if cmp.Or(t.Machine, t.Pool, t.Tier, t.Launcher, t.Model, t.Effort, t.Speed) == "" {
		return nil, nil
	}
	if err := s.applyTaskPool(ctx, &t); err != nil {
		return nil, err
	}
	if t.Machine == "" || t.Machine == "auto" {
		t.Machine = fallback
	}
	if !s.placeTask(ctx, &t) {
		return nil, i18n.Err("assistant-execution.err_start_destination")
	}
	if err := s.applyTaskTier(ctx, &t); err != nil {
		return nil, err
	}
	if t.Launcher == "" && cmp.Or(t.Model, t.Effort, t.Speed) != "" {
		t.Launcher = s.startLauncher(ctx, "")
	}
	return &TaskRoute{Machine: t.Machine, Tier: t.Tier, Launcher: t.Launcher, Model: t.Model, Effort: t.Effort, Speed: t.Speed}, nil
}

func taskRoutesJSON(routes []TaskRoute) string {
	if len(routes) == 0 {
		return "[]"
	}
	data, _ := json.Marshal(routes)
	return string(data)
}

func (s *Service) getTaskRoutes(ctx context.Context) (string, error) {
	return taskRoutesJSON(s.settings(ctx).TaskRoutes), nil
}

func (s *Service) setTaskRoutes(ctx context.Context, raw json.RawMessage) (*ownChange, error) {
	var routes []TaskRoute
	if err := strictJSON(raw, &routes); err != nil {
		return nil, err
	}
	if routes == nil {
		return nil, errors.New("task_routes must be an array")
	}
	if err := validateTaskRoutes(routes); err != nil {
		return nil, err
	}
	before := s.settings(ctx).TaskRoutes
	old, next := taskRoutesJSON(before), taskRoutesJSON(routes)
	if slices.Equal(before, routes) {
		return &ownChange{summary: "派活默认值没有变化"}, nil
	}
	return &ownChange{
		preview:        &settingChangePreview{before: old, after: next},
		proposalDigest: settingProposalDigest(taskRoutesKey, "set", old, next),
		cardText:       func(i18n.Lang) string { return "更新派活默认值\n" + next },
		apply: func(ctx context.Context) (string, error) {
			_, err := s.updateSettingsChecked(ctx, func(v *Settings) error { v.TaskRoutes = routes; return nil }, func(v Settings) error {
				if !slices.Equal(before, v.TaskRoutes) {
					return approvalops.ErrStale
				}
				return nil
			})
			if err != nil {
				return "", err
			}
			return next, nil
		},
	}, nil
}

// Use the current supervisor for transferred tasks, never a title or path guess.
func (s *Service) taskDirectionAndProject(ctx context.Context, t *PlanTask) (direction, project string) {
	project = strings.TrimSpace(t.Project)
	supervised := false
	for _, id := range []string{t.TodoID, t.ReuseTodo, t.Parent, t.Continues} {
		if id == "" {
			continue
		}
		todo, ok := s.todoNow(id)
		if !ok {
			continue
		}
		project = cmp.Or(project, todo.Project)
		if direction != "" {
			continue
		}
		if todo.Supervision != nil && todo.Supervision.Supervisor != "" {
			supervised = true
			if current, _, found := s.directionForTodo(ctx, todo); found {
				direction = current
			} else if !s.agentSupervised(todo) && s.isLeader(ctx, todo.Supervision.Supervisor) && s.directionOf(todo.Supervision.Supervisor) == nil {
				direction = todo.Supervision.Supervisor
			}
		} else if todo.DirectionID != "" {
			direction = todo.DirectionID
		}
	}
	if direction == "" && !supervised {
		direction = strings.TrimSpace(t.DirectionID)
		if direction == "" {
			direction = s.taskDirectionOf(ctx, t)
		}
	}
	if direction != "" {
		if d := s.directionOf(direction); d != nil {
			if d.EndedAt != nil {
				return "", project
			}
			project = cmp.Or(project, d.Project)
		} else if !s.isLeader(ctx, direction) && direction != t.DirectionID {
			direction = ""
		}
	}
	return direction, project
}

func (s *Service) placementRecommendation(machine string) string {
	note := "推荐 " + machine
	if facts, managed, why := s.machineFacts(machine); managed && why == nil {
		note += "，可用内存 " + humanBytes(facts.available)
		if facts.diskFree != nil {
			note += "，系统盘剩余 " + humanBytes(*facts.diskFree)
		}
	}
	return note
}

func dispatchModelNote(machine string, session proto.Session, model, effort string) string {
	label := "派发模型"
	if session.Model != "" {
		label = "会话模型"
		model = session.Model
	} else if model == "" {
		model = "执行器默认"
	}
	return strings.TrimSpace(machine + " · " + label + " " + model + " " + cmp.Or(session.Effort, effort))
}

// Only replace a signed-out default with an available launcher of its kind
// on the same computer. A named launcher, pool or tier stays pinned.
func (s *Service) signedInAlternative(ctx context.Context, machine, name string) string {
	h, ok := s.launcherHealth(ctx, machine, name)
	if !ok || h.State != healthNotLoggedIn {
		return ""
	}
	list, known := s.launchersHere(ctx, machine)
	if !known {
		return ""
	}
	kind := replacementAgentKind(name, h.Agent)
	if kind == "" {
		return ""
	}
	for _, l := range s.launchersWithinScope(ctx, machine, list) {
		if l.Name == name || !startableLauncher(l) || replacementAgentKind(l.Name, l.Agent) != kind || s.desktopAppProvider(ctx, launcherProvider(l.Name)) {
			continue
		}
		if status, ok := s.launcherHealth(ctx, machine, l.Name); ok && status.unusableForDispatch() {
			continue
		}
		return l.Name
	}
	return ""
}
