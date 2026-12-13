package inboxautoagent

import (
	"strings"

	"github.com/nwverse/persona/server/internal/assistantwire"
	"github.com/nwverse/persona/server/internal/lazyre"
)

var (
	reWorkIssueRef = lazyre.New(`(?i)(?:^|[\s(\[（【])(?:#\d{2,}|(?:pr|mr)\s*[!#]?\d+)`) // i18n-ignore: matches full-width brackets before issue/PR refs
	reWorkFileExt  = lazyre.New(`(?i)[a-z0-9_/-]\.(?:go|ts|tsx|js|jsx|py|rb|rs|java|kt|cpp|cc|h|sql|json|yaml|yml|toml|md|csv|xlsx|xls|pdf|log|sh|proto|thrift)\b`)

	workResearchSignals = []string{
		// URLs, attachments, media, and document links
		"http://", "https://", "[image:", "[file:",
		"[图片]", "[文件]", "[文档]", // i18n-ignore: matches Chinese attachment placeholders in incoming chat messages
		"feishu.cn/", "larkoffice.com/", "github.com/",
		// English engineering / investigation / knowledge-work cues
		"pull request", "merge request", "stack trace", "traceback", "coredump",
		"sql", "grafana", "kibana", "datadog", "prometheus", "oncall", "incident",
		"outage", "regression", "rollback", "deploy", "deployment", "pipeline",
		"ci failed", "build failed", "test failed", "endpoint", "schema", "migration",
		"benchmark", "latency", "throughput", "error rate", "p99", "p95",
		"spreadsheet", "dashboard", "investigate", "diagnose", "debug", "troubleshoot",
		"root cause", "analyze", "analysis", "review the pr", "review pr", "code review",
		"check logs", "check the log", "pull metrics", "query the", "documentation",
		"knowledge base", "wiki", "ticket", "jira", "bug report",
		// Chinese work / lookup / research cues
		"查一下", "帮查", "帮忙查", "帮我查", "帮我看", "帮忙看", "排查", "定位", // i18n-ignore: matches Chinese work/lookup cues to guard against false L0
		"报错", "异常", "故障", "告警", "日志", "代码", "接口", "脚本", // i18n-ignore: matches Chinese engineering cues to guard against false L0
		"报表", "数据", "指标", "文档", "飞书文档", "知识库", "表格", "多维表格", // i18n-ignore: matches Chinese doc/data cues to guard against false L0
		"方案", "评审", "合入", "发布", "上线", "回滚", "压测", "排期", // i18n-ignore: matches Chinese release/review cues to guard against false L0
		"进展", "进度", "总结", "整理", "汇总", "核对", "对账", "分析", // i18n-ignore: matches Chinese status/analysis cues to guard against false L0
		"调研", "对比", "审批", "工单", "需求", "缺陷", "监控", "查询", // i18n-ignore: matches Chinese research/ticket cues to guard against false L0
		"链接", "截图", "附件", "资料", // i18n-ignore: matches Chinese artifact/link cues to guard against false L0
		// Japanese work / lookup / research cues
		"調査", "調べて", "確認して", "ログ", "エラー", "障害", "コード", "レビュー", // i18n-ignore: matches Japanese work/lookup cues to guard against false L0
		"ドキュメント", "分析", "集計", "スクリプト", "デプロイ", "リリース", "チケット", // i18n-ignore: matches Japanese engineering cues to guard against false L0
	}
)

// NormalizeResponseTier parses a model-supplied response_tier string into a canonical InboxResponseTier,
// returning "" for empty or unrecognized values.
func NormalizeResponseTier(raw string) assistantwire.InboxResponseTier {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(assistantwire.ResponseTierNotifyOnly), "l0":
		return assistantwire.ResponseTierNotifyOnly
	case string(assistantwire.ResponseTierDirectReply), "l1":
		return assistantwire.ResponseTierDirectReply
	case string(assistantwire.ResponseTierAgentEligible), "l2":
		return assistantwire.ResponseTierAgentEligible
	default:
		return ""
	}
}

// ContainsWorkResearchSignal reports whether any provided message text contains cues indicating
// a work/research/lookup request that must not be downgraded to L0 notify-only.
func ContainsWorkResearchSignal(parts ...string) bool {
	for _, raw := range parts {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if reWorkIssueRef.MatchString(s) || reWorkFileExt.MatchString(s) {
			return true
		}
		lower := strings.ToLower(s)
		for _, sig := range workResearchSignals {
			if strings.Contains(lower, sig) {
				return true
			}
		}
	}
	return false
}

// ResolveTriageResponseTier validates and clamps a model-supplied response_tier for an item.
// Non-action items always clear response_tier. To avoid missing real work requests, notify_only (L0)
// is conservatively upgraded to direct_reply (L1) when document/moment context or work/research signals are present.
func ResolveTriageResponseTier(
	tier, rawResponseTier string,
	title, summary, preview, contextText string,
	hasDoc, hasMail, hasMoment bool,
) assistantwire.InboxResponseTier {
	if tier != "action" {
		return ""
	}
	rt := NormalizeResponseTier(rawResponseTier)
	if rt == "" {
		return ""
	}
	if rt == assistantwire.ResponseTierNotifyOnly {
		if hasDoc || hasMoment || ContainsWorkResearchSignal(title, summary, preview, contextText) {
			return assistantwire.ResponseTierDirectReply
		}
	}
	_ = hasMail
	return rt
}
