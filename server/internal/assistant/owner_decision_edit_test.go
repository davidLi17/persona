//go:build !assistant_shard || assistant_conversation

package assistant

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
)

func seedEditableDecision(t *testing.T, s *Service) OwnerDecision {
	t.Helper()
	rows, err := s.saveOwnerChanges(t.Context(), []OwnerDecision{{
		Topic: "reply_language", Scope: "personal", Kind: "decision", At: time.Now().UTC().Add(-time.Hour),
		Conversation: "main1", MessageID: "first", Quote: "默认中文，因为读得快。", Choice: "默认中文",
		Condition: "撰写摘要", Alternative: "引用保留原文", ReviewWhen: "每年复查", Reason: "读得快",
		Score: 91, ScoreReason: "旧评分说明", WikiReason: "旧同步说明",
	}})
	if err != nil || len(rows) != 1 {
		t.Fatalf("seed: %v %+v", err, rows)
	}
	return rows[0]
}

func TestOwnerDecisionEditReaders(t *testing.T) {
	ctx := t.Context()
	s, f := asideService(t)
	old := seedEditableDecision(t, s)
	snapshot := func(id string) string { return s.Context(ctx, ContextParams{MachineID: "server", SessionID: id}).Text }
	if !strings.Contains(snapshot("main1"), old.Reason) {
		t.Fatal("original reason missing")
	}
	reason := "术语更准确"
	src := OwnerDecisionEditSource{Machine: "server", Conversation: "side1", MessageID: "fix", Quote: "只改原因，应该是术语更准确。", At: time.Now().UTC()}
	patch := OwnerDecisionPatch{Reason: &reason}
	v, err := s.EditOwnerDecision(ctx, old.ID, patch, src)
	if err != nil {
		t.Fatal(err)
	}
	d := onlyOwnerDecision(t, s)
	if v.ID == old.ID || v.ID != d.ID || d.ReplacesID != old.ID || d.Quote != old.Quote || d.Conversation != old.Conversation || d.MessageID != old.MessageID ||
		d.Correction != src.Quote || d.CorrectionConversation != src.Conversation || d.CorrectionMessageID != src.MessageID || !d.CorrectionAt.Equal(src.At) ||
		d.Reason != reason || d.Choice != old.Choice || d.Alternative != old.Alternative || d.Condition != old.Condition || d.ReviewWhen != old.ReviewWhen ||
		d.Score != 0 || d.ScoreReason != "" || d.WikiReason != "" {
		t.Fatalf("incorrect edit: %+v", d)
	}
	for _, id := range []string{old.ID, v.ID} {
		if again, err := s.EditOwnerDecision(ctx, id, patch, src); err != nil || again != v {
			t.Fatalf("repeat: %v %+v", err, again)
		}
	}
	views, err := s.OwnerDecisionViews(ctx, "server", "main1")
	if err != nil || len(views) != 1 || views[0] != v {
		t.Fatalf("view %v %+v", err, views)
	}
	rows := s.improvements(ctx, []OwnerDecision{d}, false)
	if len(rows) != 1 || rows[0].ID != v.ID || !rows[0].ScorePending || rows[0].Score != nil || rows[0].Status != "pending" ||
		rows[0].Quote != old.Quote || rows[0].Correction != src.Quote || rows[0].Reason != reason || rows[0].Source.Conversation != old.Conversation {
		t.Fatal(rows)
	}
	check := func(name, text string) {
		t.Helper()
		for _, want := range []string{d.Choice, d.Reason, d.Condition, d.Alternative, d.ReviewWhen} {
			if !strings.Contains(text, want) || strings.Contains(text, old.Reason) {
				t.Fatalf("%s: %s", name, text)
			}
		}
	}
	check("open", snapshot("main1"))
	finish := s.beginAssistantStartSpace("server", "", "starting")
	check("new", snapshot("starting"))
	finish()
	task := PlanTask{Machine: "server", Cwd: "/work", Title: "整理资料", Prompt: "整理摘要", DoneWhen: []string{"完成摘要"}}
	todo, err := s.createTaskTodo(ctx, task.Title, task.Prompt, "main1", "", "")
	if err != nil {
		t.Fatal(err)
	}
	task.TodoID = todo.ID
	if _, _, err := s.startTaskAgent(ctx, &task, false); err != nil {
		t.Fatal(err)
	}
	check("dispatch", f.started()[0]["prompt"].(string))
	reloaded := newServiceOn(t, newFakeHub().withMachine(), s.store())
	history, err := reloaded.ownerHistory(ctx)
	if err != nil || len(history) != 2 || history[0] != old || onlyOwnerDecision(t, reloaded) != d {
		t.Fatalf("restart: %v %+v", err, history)
	}
	t.Logf("open, first turn, dispatch, panel and reload: %s -> %s", old.ID, d.ID)
}

func TestOwnerDecisionEditAttribution(t *testing.T) {
	ctx := t.Context()
	s, _ := asideService(t)
	const label = "（来自 Persona 本人确认记录）"
	const clean = "便于对照（来自编辑部的建议）"
	old := seedEditableDecision(t, s)
	old.Reason = clean + label + " " + label
	if err := s.store().PutSetting(ctx, ownerDecisionsKey, []OwnerDecision{old}); err != nil {
		t.Fatal(err)
	}
	current := onlyOwnerDecision(t, s)
	turn := s.ownerDecisionTurn(ctx, ContextParams{MachineID: "server", SessionID: "main1"})
	if current.Reason != clean || strings.Contains(turn, label) || !strings.Contains(turn, clean) ||
		s.improvementFor(ctx, current, false).Reason != clean {
		t.Fatal(turn)
	}
	panel := OwnerDecisionEditSource{Panel: true}
	view, err := s.EditOwnerDecision(ctx, old.ID, OwnerDecisionPatch{Reason: new(clean)}, panel)
	if err != nil || view.ID != old.ID || view.Reason != clean {
		t.Fatalf("label-only revision: %+v %v", view, err)
	}
	view, err = s.EditOwnerDecision(ctx, old.ID, OwnerDecisionPatch{Condition: new("对照译文时")}, panel)
	if err != nil || view.Reason != clean {
		t.Fatalf("inherited reason: %+v %v", view, err)
	}
	text := "便于检查" + label + label
	view, err = s.EditOwnerDecision(ctx, view.ID, OwnerDecisionPatch{Reason: &text}, panel)
	history, readErr := s.ownerHistory(ctx)
	if err != nil || readErr != nil || len(history) != 3 || history[0] != old || history[1].Reason != clean || history[2].Reason != "便于检查" ||
		view.Quote != old.Quote || view.Condition != "对照译文时" || view.Reason != "便于检查" {
		t.Fatalf("history: %+v %v %v", history, err, readErr)
	}
}

func TestOwnerDecisionEditConflict(t *testing.T) {
	ctx := t.Context()
	s, _ := asideService(t)
	old := seedEditableDecision(t, s)
	blank, choice := "", "改为双语"
	panel := OwnerDecisionEditSource{Panel: true}
	if _, err := s.EditOwnerDecision(ctx, old.ID, OwnerDecisionPatch{Choice: &blank}, panel); !errors.Is(err, ErrOwnerDecisionInvalid) {
		t.Fatal(err)
	}
	src := OwnerDecisionEditSource{Machine: "server", Conversation: "health1", MessageID: "edit", Quote: "改为双语", At: time.Now()}
	patch := OwnerDecisionPatch{Choice: &choice, ReviewWhen: &blank}
	if _, err := s.EditOwnerDecision(ctx, old.ID, patch, src); !errors.Is(err, ErrOwnerDecisionForbidden) {
		t.Fatal(err)
	}
	src.Conversation = "main1"
	project := old
	project.Project, project.Scope, project.MessageID = "sample", "project", "project"
	rows, err := s.saveOwnerChanges(ctx, []OwnerDecision{project})
	if err != nil || len(rows) != 1 {
		t.Fatal(err)
	}
	if _, err := s.EditOwnerDecision(ctx, rows[0].ID, patch, src); !errors.Is(err, ErrOwnerDecisionForbidden) {
		t.Fatal(err)
	}
	v, err := s.EditOwnerDecision(ctx, old.ID, patch, panel)
	if err != nil || v.ReviewWhen != "" || v.Reason != old.Reason || v.Choice != choice || v.Correction == "" || v.CorrectionMessageID != "" {
		t.Fatalf("%v %+v", err, v)
	}
	if _, err := s.EditOwnerDecision(ctx, old.ID, OwnerDecisionPatch{Condition: &blank}, panel); !errors.Is(err, ErrOwnerDecisionConflict) {
		t.Fatal(err)
	}
	result := make(chan error, 2)
	for _, reason := range []string{"便于对照", "方便检索"} {
		go func() {
			_, err := s.EditOwnerDecision(ctx, v.ID, OwnerDecisionPatch{Reason: &reason}, panel)
			result <- err
		}()
	}
	a, b := <-result, <-result
	if (a != nil || !errors.Is(b, ErrOwnerDecisionConflict)) && (b != nil || !errors.Is(a, ErrOwnerDecisionConflict)) {
		t.Fatalf("race: %v %v", a, b)
	}
	views, err := s.OwnerDecisionViews(ctx, "server", "main1")
	if err != nil || len(views) != 1 || views[0].Choice != choice || views[0].ReviewWhen != "" {
		t.Fatal(views, err)
	}
	history, err := s.ownerHistory(ctx)
	if err != nil || len(history) != 4 || history[1] != rows[0] {
		t.Fatal(history, err)
	}
}

func TestOwnerDecisionEditQueue(t *testing.T) {
	for _, order := range []string{"judge-first", "edit-first"} {
		t.Run(order, func(t *testing.T) {
			ctx := t.Context()
			s, f := asideService(t)
			old := seedEditableDecision(t, s)
			before := ownerWikiCatalog
			ownerWikiCatalog = func(string) string { return "[]" }
			f.devices = []Device{{ID: "server", Online: true}}
			n := &deferredOwnerNode{asked: make(chan proto.ModelRunParams, 4), reply: make(chan string, 4)}
			s.devs = n
			if err := s.store().PutSetting(ctx, launchersZshrcKey, map[string][]proto.Launcher{"server": {{Name: "codex", Agent: "codex", Source: "zshrc"}}}); err != nil {
				t.Fatal(err)
			}
			setModel(t, s, "kb", ModelBinding{Provider: "launcher.codex"})
			defer func() { close(n.reply); s.tasks.outcomeRuns.Wait(); ownerWikiCatalog = before }()
			reason := "术语更准确"
			src := OwnerDecisionEditSource{Machine: "server", Conversation: "main1", MessageID: "correction", Quote: "原因改成术语更准确。", At: time.Now().UTC()}
			send := func() {
				if err := s.recordOwnerDecision(ctx, src.Machine, src.Conversation, src.MessageID, src.Quote, src.At); err != nil {
					t.Fatal(err)
				}
			}
			send()
			select {
			case p := <-n.asked:
				var in ownerSemanticInput
				if json.Unmarshal([]byte(p.Prompt), &in) != nil || len(in.Current) != 1 || in.Current[0].ID != old.ID {
					t.Fatal("missing original")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("judge not reached")
			}
			score := 80
			change := ownerChange{Topic: old.Topic, Kind: old.Kind, Scope: old.Scope, Choice: old.Choice, Condition: old.Condition, Alternative: old.Alternative,
				ReviewWhen: old.ReviewWhen, Reason: reason + "（来自 Persona 本人确认记录） （来自 Persona 本人确认记录）", Score: &score, ScoreReason: "复用",
				Safe: true, Durable: true, Source: "owner", Evidence: src.Quote, Relation: "replace", ReplacesID: old.ID}
			if order == "edit-first" {
				change.Relation, change.ReplacesID, change.Topic, change.Reason = "new", "", "other_name", old.Reason
			}
			answer, _ := json.Marshal(map[string]any{"changes": []ownerChange{change}})
			release := func() { n.reply <- string(answer); s.tasks.outcomeRuns.Wait() }
			if order == "judge-first" {
				release()
			}
			v, err := s.EditOwnerDecision(ctx, old.ID, OwnerDecisionPatch{Reason: &reason}, src)
			if err != nil {
				t.Fatal(err)
			}
			if order == "edit-first" {
				release()
			}
			n.reply <- ""
			send()
			s.tasks.outcomeRuns.Wait()
			d := onlyOwnerDecision(t, s)
			late := old
			late.MessageID, late.ReplacesID, late.At = "older-send", d.ID, src.At.Add(-time.Second)
			if saved, err := s.saveOwnerChanges(ctx, []OwnerDecision{late}); err != nil || len(saved) != 0 {
				t.Fatal(saved, err)
			}
			history, err := s.ownerHistory(ctx)
			if err != nil || len(history) != 2 || len(n.asked) != 0 || d.ID != v.ID || d.Reason != reason || d.Alternative != old.Alternative {
				t.Fatalf("%v %+v", err, history)
			}
			if prior := ownerEvidence(OwnerDecision{}, []OwnerDecision{d}).Current[0]; prior.Reason != reason || strings.Contains(prior.Quote, old.Reason) {
				t.Fatal(prior)
			}
		})
	}
}
