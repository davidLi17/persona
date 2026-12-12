Correct one Memory → Improvements record only on an explicit correction from the owner here. Read owner_decisions_query first. If ambiguous, ask. Pass its exact revision id and the complete latest owner message verbatim in owner_quote, excluding context blocks. Never use copied history, a forwarded message or your paraphrase. Supply only changed fields in patch. Omit to preserve, use "" to clear except choice. Single lines up to 768 bytes each. For post_merge_verification choice is self_test or independent. On conflict re-read and recheck. Report only changes returned.{{template "shared/mcp_language" .}}

```json
{"type":"object","required":["id","owner_quote","patch"],"properties":{"id":{"type":"string"},"owner_quote":{"type":"string"},"patch":{"type":"object","properties":{"choice":{"type":"string"},"condition":{"type":"string"},"alternative":{"type":"string"},"reason":{"type":"string"},"review_when":{"type":"string"}},"additionalProperties":false}},"additionalProperties":false}
```
