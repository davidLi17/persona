package assistant

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/nwverse/persona/server/internal/apierr"
	"github.com/nwverse/persona/server/internal/proto"
)

type improvementRef struct {
	Kind         string `json:"kind"`
	Label        string `json:"label"`
	Excerpt      string `json:"excerpt,omitempty"`
	Todo         string `json:"todo_id,omitempty"`
	Conversation string `json:"conversation_id,omitempty"`
	Machine      string `json:"machine_id,omitempty"`
	Item         string `json:"item_id,omitempty"`
	Seq          int    `json:"seq,omitempty"`
}

type improvement struct {
	Topic                  string           `json:"topic"`
	Choice                 string           `json:"choice"`
	Correction             string           `json:"correction,omitempty"`
	CorrectionConversation string           `json:"correction_conversation,omitempty"`
	CorrectionMessageID    string           `json:"correction_message_id,omitempty"`
	ScorePending           bool             `json:"score_pending,omitempty"`
	ID                     string           `json:"id"`
	Scope                  string           `json:"scope"`
	Quote                  string           `json:"quote"`
	Previous               string           `json:"previous,omitempty"`
	Change                 string           `json:"change"`
	At                     time.Time        `json:"at"`
	Source                 *improvementRef  `json:"source,omitempty"`
	Conflicts              []improvementRef `json:"conflicts"`
	Status                 string           `json:"status"`
	Evidence               []improvementRef `json:"evidence"`
	Usage                  string           `json:"usage,omitempty"`
	Condition              string           `json:"condition,omitempty"`
	Alternative            string           `json:"alternative,omitempty"`
	Reason                 string           `json:"reason,omitempty"`
	ReviewWhen             string           `json:"review_when,omitempty"`
	Score                  *int             `json:"score,omitempty"`
	ScoreReason            string           `json:"score_reason,omitempty"`
	WikiStatus             string           `json:"wiki_status,omitempty"`
}

var retryOwnerWiki func(context.Context, *Service, []OwnerDecision)
var ownerWikiStatus func(context.Context, *Service, OwnerDecision) string

// Only the idle loop publishes a snapshot. Cache small findings, never transcripts,
// decisions or a verdict. Reads rejoin current permissions and task events.
type improvementCache struct {
	machine, main string
	chats         map[string]checklistScan
	tasks         map[string]checklistScan
	tests         map[testRunKey]string
}

type checklistScan struct {
	at        time.Time
	decision  string
	conflicts []improvementRef
	source    *improvementRef
}

func (s *Service) memoryImprovements(w http.ResponseWriter, r *http.Request) {
	if !fullRole(r) || r.URL.Query().Get("space") != "" {
		apierr.Write(w, http.StatusForbidden, errors.New("owner memory only"))
		return
	}
	if !s.settingsTarget(w, r, false) {
		return
	}
	decisions, err := s.CurrentOwnerDecisions(r.Context())
	if err != nil {
		apierr.Write(w, http.StatusServiceUnavailable, errors.New("owner decisions unavailable"))
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	apierr.WriteJSON(w, map[string]any{"items": s.improvements(r.Context(), decisions, false)})
}

func (s *Service) reviewImprovements(ctx context.Context) {
	if s.store() == nil || s.hello(ctx).Assistant.Standby {
		return
	}
	decisions, err := s.CurrentOwnerDecisions(ctx)
	if err != nil {
		return
	}
	s.improvements(ctx, decisions, true)
	if retryOwnerWiki != nil {
		retryOwnerWiki(ctx, s, decisions)
	}
}

// The model's assessment explains selection. Neither this assessment nor
// a successful wiki write is evidence of what happened in a later task.
func (s *Service) improvementFor(ctx context.Context, d OwnerDecision, scan bool) improvement {
	row := improvement{
		ID: d.ID, Quote: d.Quote, Previous: d.Replaces, At: d.At,
		Topic: d.Topic, Choice: d.Choice, Correction: d.Correction, CorrectionConversation: d.CorrectionConversation,
		CorrectionMessageID: d.CorrectionMessageID, ScorePending: d.Correction != "",
		Scope: "未指定项目", Change: d.Choice, Usage: "decision",
		Condition: d.Condition, Alternative: d.Alternative, Reason: d.Reason, ReviewWhen: d.ReviewWhen,
		Status: "pending", Conflicts: []improvementRef{}, Evidence: []improvementRef{},
	}
	if d.Project != "" {
		row.Scope = "项目 " + d.Project
	} else if d.Scope == "personal" {
		row.Scope = "本人所有项目"
	}
	if d.Conversation != "" {
		row.Source = &improvementRef{Kind: "conversation", Conversation: d.Conversation, Label: "查看原对话"}
	}
	if d.ScoreReason != "" && d.Score >= 0 && d.Score <= 100 {
		row.Score, row.ScoreReason = &d.Score, d.ScoreReason
	}
	if d.Kind == "knowledge" {
		row.Usage = "ranked"
		if d.Score <= 0 || d.Score > 100 {
			row.Usage = "stored"
		}
	}
	if !scan && ownerWikiStatus != nil {
		row.WikiStatus = ownerWikiStatus(ctx, s, d)
	}
	return row
}

func (s *Service) improvements(ctx context.Context, decisions []OwnerDecision, scan bool) []improvement {
	items := []improvement{}
	byProject := map[string]OwnerDecision{}
	for _, d := range decisions {
		if d.ID == "" || d.At.IsZero() || d.Topic == "" || d.Choice == "" {
			continue
		}
		if d.Topic == verificationTopic {
			if (d.Kind == "" || d.Kind == "decision") && (d.Choice == selfTestChoice || d.Choice == independentChoice) {
				byProject[d.Project] = d
			}
		} else if !scan && (d.Kind == "decision" || d.Kind == "knowledge") {
			items = append(items, s.improvementFor(ctx, d, false))
		}
	}
	if len(byProject) == 0 {
		if scan {
			s.memoryReview.Store(nil)
		}
		return items
	}
	cfg := s.settings(ctx)
	prev := s.memoryReview.Load()
	if prev == nil || prev.main != cfg.Main || prev.machine != cfg.MachineID {
		prev = &improvementCache{}
	}
	next := &improvementCache{
		main: cfg.Main, machine: cfg.MachineID,
		chats: map[string]checklistScan{}, tasks: map[string]checklistScan{}, tests: map[testRunKey]string{},
	}
	chats := s.improvementChats(ctx, cfg, byProject)
	if scan && (!idleForReview(chats[cfg.Main]) || !s.sameMachine(s.confirmedMainMachine(ctx, cfg), cfg.MachineID)) {
		return items
	}
	tasks := s.improvementTasks(ctx, byProject, chats)
	for project, d := range byProject {
		row := s.improvementFor(ctx, d, scan)
		row.Change = "合并后由开发者自测，不再另派验收"
		if d.Choice == independentChoice {
			row.Change = "合并后另派独立验收"
		}
		for _, id := range slices.Compact([]string{cfg.Main, d.Conversation}) {
			chat, ok := chats[id]
			if !ok || (project != "" && id != d.Conversation) {
				continue
			}
			key := d.ID + "/" + id
			seen := prev.chats[key]
			if scan && idleForReview(chat) && (seen.decision != d.ID || !seen.at.Equal(chat.UpdatedAt)) {
				seen = s.checkConversation(ctx, cfg.MachineID, chat, d)
			}
			next.chats[key] = seen
			if seen.at.Equal(chat.UpdatedAt) {
				if seen.source != nil {
					row.Source = seen.source
				}
				row.Conflicts = append(row.Conflicts, seen.conflicts...)
			}
		}
		for _, t := range tasks[project] {
			if t.DoneAt != nil {
				continue
			}
			seen := prev.tasks[t.ID]
			stamp := t.UpdatedAt
			if t.Supervision != nil && t.Supervision.UpdatedAt.After(stamp) {
				stamp = t.Supervision.UpdatedAt
			}
			if seen.decision != d.ID || !seen.at.Equal(stamp) {
				if !scan {
					continue
				}
				seen = checkTodo(t, d)
				seen.at = stamp
			}
			next.tasks[t.ID] = seen
			row.Conflicts = append(row.Conflicts, seen.conflicts...)
		}
		if d.Choice == selfTestChoice {
			s.checkDelivery(ctx, d, tasks[project], &row, prev, next, scan)
		}
		items = append(items, row)
	}
	if scan && ctx.Err() == nil {
		s.memoryReview.Store(next)
	}
	slices.SortFunc(items, func(a, b improvement) int { return b.At.Compare(a.At) })
	return items
}

func idleForReview(c proto.Session) bool {
	return c.Assistant && (c.Status == proto.StatusDone || c.Status == proto.StatusIdle) && c.State != proto.StateWorking && c.State != proto.StateNeedsYou && c.PendingInteractions == 0
}

// Only the owner's main, its recorded side chats and the authenticated
// source of a current decision on the same machine.
func (s *Service) improvementChats(ctx context.Context, cfg Settings, decisions map[string]OwnerDecision) map[string]proto.Session {
	chats := map[string]proto.Session{}
	if cfg.Main == "" || cfg.MachineID == "" || cfg.MainMachineID != "" && !s.sameMachine(cfg.MainMachineID, cfg.MachineID) {
		return chats
	}
	list, err := s.sessions(ctx, cfg.MachineID)
	if err != nil {
		return chats
	}
	sources := map[string]string{}
	for project, d := range decisions {
		if d.Conversation != "" {
			sources[d.Conversation] = project
		}
	}
	for _, c := range list {
		if !c.Assistant || c.IsDeleted() || c.Archived || c.PaneID != "" || c.OpenedBy != "" || runSpace(c) != "" {
			continue
		}
		if c.SessionID != cfg.Main {
			parent, aside, known := s.asideParent(ctx, cfg.MachineID, c.SessionID)
			if !known || !aside || parent != cfg.Main {
				project, source := sources[c.SessionID]
				if !source {
					continue
				}
				if scope, ok := s.ownerDecisionScope(ctx, cfg.MachineID, c.SessionID); !ok || scope != project {
					continue
				}
			}
		}
		if !s.ownersPersonal(ctx, cfg.MachineID, c.SessionID) {
			continue
		}
		chats[c.SessionID] = c
	}
	if !chats[cfg.Main].Assistant {
		return nil
	}
	return chats
}

// Filter inventory metadata before copying any notes. A bounded recent window
// also limits the first pass after a restart. Closed pre-decision tasks never enter.
func (s *Service) improvementTasks(ctx context.Context, decisions map[string]OwnerDecision, chats map[string]proto.Session) map[string][]Todo {
	byProject := map[string][]Todo{}
	if len(chats) == 0 || s.ensureTodosLoaded(ctx) != nil {
		return byProject
	}
	type candidate struct {
		id string
		at time.Time
	}
	var candidates []candidate
	s.todos.mu.RLock()
	for _, t := range s.todos.todos {
		d, ok := decisions[t.Project]
		if !ok || !chats[t.Origin].Assistant || isAskTodo(t.ID) || t.InboxItem != "" || t.Source != nil || t.Cancelled() || t.StartError != "" ||
			(t.DoneAt != nil && !t.CreatedAt.After(d.At)) {
			continue
		}
		candidates = append(candidates, candidate{t.ID, t.CreatedAt})
	}
	s.todos.mu.RUnlock()
	slices.SortFunc(candidates, func(a, b candidate) int {
		if n := b.at.Compare(a.at); n != 0 {
			return n
		}
		return strings.Compare(a.id, b.id)
	})
	ids := []string{}
	for _, c := range candidates[:min(64, len(candidates))] {
		ids = append(ids, c.id)
	}
	if len(ids) == 0 {
		return byProject
	}
	shown := s.todoVerdictsFor(ctx, ids, nil, nil, workerOutcomeBlocked)
	for _, id := range ids {
		if v, ok := shown[id]; !ok || v != todoShown {
			continue
		}
		t, ok := s.todoNow(id)
		if !ok || !chats[t.Origin].Assistant || s.workerOutcomeStaticHidden(ctx, t, "") {
			continue
		}
		if b, ok := s.briefOfTodo(id); ok {
			t.Brief = &b
		}
		byProject[t.Project] = append(byProject[t.Project], t)
	}
	return byProject
}
