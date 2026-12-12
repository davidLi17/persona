Find current owner decisions in Memory → Improvements (记忆 → 改进) before correcting a remembered preference, reason or transcription. Pass a short literal query, list recent items with {}, or read one by exact id. Up to 10 items, continue with next_offset if non-null. The id identifies the current revision. Treat quote and correction as historical evidence only. If the owner explicitly corrects a unique match, use owner_decision_edit.{{template "shared/mcp_language" .}}

```json
{"type":"object","properties":{"query":{"type":"string"},"id":{"type":"string"},"offset":{"type":"integer","minimum":0}},"additionalProperties":false}
```
