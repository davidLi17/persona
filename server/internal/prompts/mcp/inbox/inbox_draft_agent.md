Main conversation only. When the owner asks to research and draft a reply to a specific inbox item, start a read-only drafting session. Find the item id with inbox_folders. The draft returns to the inbox for review. This never sends it. Omit model choices to use the active facts tier, falling back to the inbox model if absent.{{template "shared/mcp_language" .}}

```json
{
  "type": "object",
  "required": ["item"],
  "properties": {
    "item": {"type": "string"},
    "instruction": {"type": "string"},
    "tier": {"type": "string"},
    "launcher": {"type": "string"},
    "model": {"type": "string"},
    "effort": {"type": "string"},
    "machine_id": {"type": "string"}
  }
}
```
