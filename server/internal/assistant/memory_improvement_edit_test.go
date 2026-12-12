package assistant

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

func TestMemoryImprovementEdit(t *testing.T) {
	s, _, _, _ := improvementExample(t)
	d := OwnerDecision{Kind: "decision", Scope: "personal", Topic: "reports", Choice: "Show a summary",
		Condition: "Weekly reports", Alternative: "Keep details on request", Reason: "Old reason", ReviewWhen: "Next month",
		Conversation: "aside", MessageID: "send", Quote: "Summarize the weekly report", At: time.Now().Add(-time.Hour),
		Score: 88, ScoreReason: "Old assessment"}
	other := d
	other.Project, other.Scope, other.Choice = "example", "project", "Show details"
	saved, err := s.saveOwnerChanges(t.Context(), []OwnerDecision{d, other})
	if err != nil || len(saved) != 2 {
		t.Fatalf("seed: %v %v", saved, err)
	}
	const body = `{"reason":"Quick reading"}`
	path := panelPath + "/" + saved[0].ID
	for _, tc := range []struct {
		role, query, patch string
		want               int
	}{
		{"readonly", "?manager=assistant", body, 403},
		{roleAnswer, "?manager=assistant", body, 403},
		{roleExtension, "?manager=assistant", body, 403},
		{"", "?manager=assistant", body, 403},
		{roleFull, "?manager=assistant&space=health", body, 403},
		{roleFull, "?manager=other", body, 403},
		{roleFull, "", body, 400},
		{roleFull, "?manager=assistant", `{"reason":"test","quote":"fake"}`, 400},
		{roleFull, "?manager=assistant", `{"reason":"test","project":"example"}`, 400},
		{roleFull, "?manager=assistant", `{"choice":""}`, 400},
	} {
		w := serveAs(s, tc.role, http.MethodPatch, path+tc.query, tc.patch)
		if w.Code != tc.want {
			t.Fatalf("%+v: %d %s", tc, w.Code, w.Body.String())
		}
	}
	patch := func(target, value string, want int) string {
		t.Helper()
		w := serveAs(s, roleFull, http.MethodPatch, target+"?manager=assistant", value)
		var out struct{ ID string }
		if w.Code != want || want == 200 && (json.Unmarshal(w.Body.Bytes(), &out) != nil || out.ID == "") {
			t.Fatalf("patch %s: %d %s", target, w.Code, w.Body.String())
		}
		return out.ID
	}
	id := patch(path, body, 200)
	if id == saved[0].ID || patch(path, body, 200) != id {
		t.Fatal("a retry must return the same new revision")
	}
	patch(path, `{"reason":"Stale edit"}`, 409)
	patch(panelPath+"/unknown", body, 404)
	w := serveAs(s, roleFull, http.MethodGet, panelPath+"?manager=assistant", "")
	var out struct{ Items []improvement }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Items) != 2 {
		t.Fatalf("panel: %d %s", w.Code, w.Body.String())
	}
	row, untouched := out.Items[0], out.Items[1]
	if row.ID != id || row.Reason != "Quick reading" || row.Change != d.Choice || row.Alternative != d.Alternative ||
		row.ReviewWhen != d.ReviewWhen || row.Condition != d.Condition || row.Quote != d.Quote || row.Source == nil ||
		row.Source.Conversation != d.Conversation || row.Correction == "" || row.ScoreReason != "" || !row.ScorePending ||
		untouched.ID != saved[1].ID || untouched.Change != other.Choice || untouched.Reason != other.Reason {
		t.Fatalf("unexpected panel after correction: %+v", out.Items)
	}
	patch(panelPath+"/"+id, `{"condition":""}`, 200)
	history, err := s.ownerHistory(t.Context())
	if err != nil || len(history) != 4 || history[3].Condition != "" || history[3].Reason != row.Reason {
		t.Fatalf("explicit clear, repeated or denied writes: %+v %v", history, err)
	}
}
