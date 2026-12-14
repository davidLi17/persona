Run a routine or follow-up once now using its saved settings, even when disabled. Use the id from list_followups. Keeps the original schedule and enabled state. An active run blocks a second run. Check list_followups for the result. 对 AI 说：「把早报现在跑一次」。{{template "shared/mcp_language" .}}

```json
{
  "type": "object",
  "required": ["id"],
  "properties": {
    "id": {
      "type": "string",
      "description": "Task id from list_followups"
    }
  }
}
```
