{{with .SourceSpace}}{{if eq $.Language "English"}}   Source workspace: {{ctx $.SourceSpaceTitle}} ({{ctx .}}).{{else if eq $.Language "日本語"}}   引き継ぎ元のワークスペース：{{ctx $.SourceSpaceTitle}}（{{ctx .}}）。{{else}}   来源工作空间：{{ctx $.SourceSpaceTitle}}（{{ctx .}}）。{{end}}
{{end}}{{with .HandoffContext}}
{{if eq $.Language "English"}}   Task background for this handoff (full text: todo_get):{{else if eq $.Language "日本語"}}   このタスクの引き継ぎ背景（全文：todo_get）：{{else}}   处理当前任务的交接背景（全文见 todo_get）：{{end}}
{{chomp (indent "   " (ctx .))}}
{{end}}
