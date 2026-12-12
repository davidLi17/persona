//go:build !assistant_shard || assistant_conversation

package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/nwverse/persona/server/internal/proto"
)

// A node that can hold a native launcher call in flight. No process is run.
type deferredOwnerNode struct {
	viaDevs
	asked chan proto.ModelRunParams
	reply chan string
}

func (n *deferredOwnerNode) CallNode(ctx context.Context, id, method string, raw json.RawMessage) (json.RawMessage, error) {
	var p proto.ModelRunParams
	if id != "server" || method != proto.MethodModelRun || json.Unmarshal(raw, &p) != nil {
		return nil, errors.New("unexpected call")
	}
	n.asked <- p
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case answer := <-n.reply:
		if answer == "" {
			return nil, errors.New("temporary model failure")
		}
		return json.Marshal(proto.ModelRunAnswer{Text: answer})
	}
}

func TestOwnerSemanticDeferredRecovery(t *testing.T) {
	ctx := t.Context()
	s, f := asideService(t)
	f.devices = []Device{{ID: "server", Online: true}}
	n := &deferredOwnerNode{asked: make(chan proto.ModelRunParams, 4), reply: make(chan string, 4)}
	s.devs = n
	if err := s.store().PutSetting(ctx, launchersZshrcKey, map[string][]proto.Launcher{"server": {{Name: "codex", Agent: "codex", Source: "zshrc"}}}); err != nil {
		t.Fatal(err)
	}
	setModel(t, s, "kb", ModelBinding{Provider: "launcher.codex"})
	previousCatalog, previousSync := ownerWikiCatalog, syncOwnerWiki
	ownerWikiCatalog = func(string) string {
		return `[{"anchor":"memory.preference.language","revision":"full-d2cbaabe459810ff","scope":"personal","title":"回复语言","body":"答复用中文，技术术语保留英文。"}]`
	}
	published := make(chan OwnerDecision, 4)
	syncOwnerWiki = func(_ context.Context, _ *Service, d OwnerDecision) { published <- d }
	defer func() {
		close(n.reply)
		s.tasks.outcomeRuns.Wait()
		ownerWikiCatalog, syncOwnerWiki = previousCatalog, previousSync
	}()
	old := OwnerDecision{Topic: "reply_language", Conversation: "main1", MessageID: "old", At: time.Now().Add(-time.Hour).UTC(), Kind: "decision", Scope: "personal", Quote: "答复用中文，技术术语保留英文。", Choice: "答复用中文", Condition: "技术术语保留英文"}
	rows, err := s.saveOwnerChanges(ctx, []OwnerDecision{old})
	if err != nil || len(rows) != 1 {
		t.Fatal(err)
	}
	old = rows[0]
	key := purposeHealthKey{Purpose: "kb", Provider: "launcher.codex"}
	now := time.Now()
	s.purposeHealth.now = func() time.Time { return now }
	for range 9 {
		s.purposeHealth.record(key, errors.New("temporary failure"), false, 0, false, nil)
	}
	const words = "再调整一下，平常答复我请用日语。"
	send := func() {
		if err := s.recordOwnerDecision(ctx, "server", "side1", "edit", words, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	request := func() proto.ModelRunParams {
		select {
		case req := <-n.asked:
			if req.Launcher != "codex" || req.Model != "" || !strings.Contains(req.Prompt, old.ID) || !strings.Contains(req.Prompt, words) || !strings.Contains(req.Prompt, "full-d2cbaabe459810ff") {
				t.Fatalf("unexpected model input %+v", req)
			}
			return req
		case <-time.After(5 * time.Second):
			t.Fatal("missing model.run")
		}
		return proto.ModelRunParams{}
	}
	send()
	request()
	// Keep model.run unanswered until BOTH readers return.
	started := time.Now()
	main := s.ownerDecisionTurn(ctx, ContextParams{MachineID: "server", SessionID: "main1"})
	handoff := s.ownerDecisionHandoff(ctx, "server", &PlanTask{Project: "alpha"}, StartFacts{})
	if time.Since(started) > 2*time.Second || !strings.Contains(main, old.Choice) || !strings.Contains(handoff, old.Choice) || strings.Contains(handoff, "日语") {
		t.Fatal("a live reader waited for or exposed an unjudged message")
	}
	t.Logf("context + handoff while model.run blocked: %v", time.Since(started))
	n.reply <- ""
	s.tasks.outcomeRuns.Wait()
	if !s.purposeHealth.isTripped(key) {
		t.Fatal("owner memory did not share the kb circuit")
	}
	var sealed string
	if _, err := s.store().Setting(ctx, ownerDeferredKey, &sealed); err != nil || sealed == "" || strings.Contains(sealed, words) {
		t.Fatal("missing or plaintext pending input")
	}
	send()
	s.retryOwnerInputs(ctx)
	s.tasks.outcomeRuns.Wait()
	if len(n.asked) != 0 || len(published) != 0 || onlyOwnerDecision(t, s) != old {
		t.Fatal("open circuit leaked a call or changed a decision")
	}
	t.Log("10/10 circuit open: no additional model calls or publication")
	now = now.Add(purposeCircuitCooldown + time.Second)
	s.retryOwnerInputs(ctx)
	req := request()
	var in ownerSemanticInput
	if err := json.Unmarshal([]byte(req.Prompt), &in); err != nil || len(in.Current) != 1 {
		t.Fatal("invalid recovery input")
	}
	answer := ownerFixtureAnswer(in)
	var result struct {
		Changes []ownerChange `json:"changes"`
	}
	if err := json.Unmarshal([]byte(answer), &result); err != nil || len(result.Changes) != 1 {
		t.Fatal("missing fixture")
	}
	result.Changes[0].Condition = old.Condition
	result.Changes[0].WikiAnchor = "memory.preference.language"
	result.Changes[0].WikiRevision = "full-d2cbaabe459810ff"
	data, _ := json.Marshal(result)
	n.reply <- string(data)
	s.tasks.outcomeRuns.Wait()
	got := onlyOwnerDecision(t, s)
	if s.purposeHealth.isTripped(key) || got.ReplacesID != old.ID || got.Quote != words || !strings.Contains(got.Choice, "日语") || got.Condition != old.Condition || got.WikiRevision != "full-d2cbaabe459810ff" || len(published) != 1 || <-published != got {
		t.Fatalf("failed recovery %+v", got)
	}
	if _, err := s.store().Setting(ctx, ownerDeferredKey, &sealed); err != nil || sealed != "" {
		t.Fatal("pending input not cleared")
	}
	s.retryOwnerInputs(ctx)
	s.tasks.outcomeRuns.Wait()
	if len(n.asked) != 0 || len(published) != 0 {
		t.Fatal("repeated recovery")
	}
	t.Logf("half-open kb/launcher.codex, native default: %s -> %s / %s / %s", old.ID, got.ID, got.Choice, got.Condition)
}
