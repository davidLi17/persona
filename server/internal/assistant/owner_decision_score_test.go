package assistant

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestOwnerMemoryRanking(t *testing.T) {
	// Simulated assessments from the shared semantic judgment, newest first.
	current := []OwnerDecision{
		{Kind: "knowledge", Choice: "上次余额", Score: 0, ScoreReason: "数值随时变，现查成本低"},
		{Kind: "decision", Choice: "余额每次现查", Score: 0, ScoreReason: "容易重获，仍按本人要求"},
		{Kind: "knowledge", Choice: "设置页路径", Score: 5, ScoreReason: "入口偶尔改名，可直接搜索"},
		{Kind: "knowledge", Choice: "保留本地队列", Score: 82, ScoreReason: "为离线工作做过取舍，避免再次误删"},
		{Kind: "knowledge", Choice: "先保留迁移映射", Score: 97, ScoreReason: "复现需要两天，避免重建数据"},
		{Kind: "knowledge", Choice: "离线回放方法", Score: 82, ScoreReason: "可免去再次排查"},
		{Kind: "inference", Choice: "未经确认的推断", Score: 100},
		{Topic: verificationTopic, Choice: selfTestChoice},
	}
	before := slices.Clone(current)
	got := selectOwnerMemories(current)
	want := []OwnerDecision{current[1], current[7], current[4], current[3], current[5]}
	if !slices.Equal(got, want) || !slices.Equal(current, before) {
		t.Fatalf("ranking or source changed: %+v / %+v", got, current)
	}
	current[2].Score = 98
	got = selectOwnerMemories(current)
	if len(got) != 5 || got[2] != current[2] || slices.Contains(got, current[5]) {
		t.Fatalf("score did not change selected knowledge: %+v", got)
	}
}

func TestOwnerMemorySelectionAndPanel(t *testing.T) {
	s, _, _, _ := improvementExample(t)
	ctx := t.Context()
	now := time.Now().UTC()
	records := []OwnerDecision{
		{ID: "old", Topic: "locale", Scope: "personal", Kind: "decision", Choice: "默认英文", Quote: "以前默认英文", Score: 99},
		{ID: "lesson", Topic: "migration", Scope: "personal", Kind: "knowledge", Choice: "保留迁移映射", Score: 97, ScoreReason: "丢失后复原需两天"},
		{ID: "tradeoff", Topic: "offline", Scope: "personal", Kind: "knowledge", Choice: "离线优先", Reason: "断网也能录入", ReviewWhen: "网络恢复", Score: 82, ScoreReason: "避免重复讨论取舍"},
		{ID: "balance", Topic: "snapshot", Scope: "personal", Kind: "knowledge", Choice: "过时的余额快照", ScoreReason: "余额变化快，随时可查"},
		{ID: "new", Topic: "locale", Scope: "personal", Kind: "decision", Choice: "默认中文", Quote: "以后日常用中文，专名保留原文", Conversation: "aside", MessageID: "send",
			ReplacesID: "old", Replaces: "以前默认英文", Condition: "日常交流", Alternative: "专名保留原文", ScoreReason: "容易重获，仍遵从要求"},
	}
	for i := range records {
		records[i].At = now.Add(time.Duration(i) * time.Second)
	}
	if err := s.store().PutSetting(ctx, ownerDecisionsKey, records); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"turn":     s.ownerDecisionTurn(ctx, ContextParams{MachineID: "server", SessionID: "main"}),
		"dispatch": s.ownerDecisionHandoff(ctx, "server", &PlanTask{Project: "alpha"}, StartFacts{}),
	} {
		for _, want := range []string{"默认中文", "专名保留原文", "保留迁移映射", "离线优先", "断网也能录入", "网络恢复"} {
			if !strings.Contains(text, want) {
				t.Fatalf("%s missing %s in %s", name, want, text)
			}
		}
		if strings.Contains(text, "默认英文") || strings.Contains(text, "过时的余额快照") || strings.Index(text, "保留迁移映射") > strings.Index(text, "离线优先") {
			t.Fatalf("%s wrong selection: %s", name, text)
		}
	}
	w := serveAs(s, roleFull, http.MethodGet, panelPath, "")
	var out struct{ Items []improvement }
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil || len(out.Items) != 4 {
		t.Fatalf("panel: %d %s", w.Code, w.Body.String())
	}
	row := out.Items[0]
	if row.Usage != "decision" || row.Score == nil || *row.Score != 0 || row.ScoreReason != records[4].ScoreReason ||
		row.Change != records[4].Choice || row.Source == nil || row.Source.Conversation != "aside" || row.Source.Item != "" ||
		row.Previous != records[0].Quote || row.Status != "pending" || len(row.Evidence) != 0 ||
		out.Items[1].Usage != "stored" || out.Items[2].Usage != "ranked" {
		t.Fatalf("wrong source, value or effect: %s", w.Body.String())
	}
}
