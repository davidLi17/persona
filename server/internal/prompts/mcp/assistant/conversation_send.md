Message another conversation; it waits only for the current turn to end, then delivers without waiting for user silence. Replies use conversation_send. Few hops per user message (main: no cap; a wake-up resets; a first reply adds none). Past the rate it queues: the result says when. Ack or FYI only: wake false. Follow policy refusals; don't retry. Owner-verbatim words to main: start with them. Handing on a user request: set quote (free once).{{template "shared/mcp_language" .}}

```json
{
  "type": "object",
  "required": ["id", "text"],
  "properties": {
    "id": {
      "type": "string",
      "description": "full id or its first 8 characters"
    },
    "text": {
      "type": "string"
    },
    "quote": {
      "type": "string",
      "description": "\"latest\" (this turn), a message id or the user's exact words"
    },
    "wake": {
      "type": "boolean",
      "description": "false: read with the next turn"
    },
    "wake_by": {
      "type": "string",
      "description": "30m/4h/1d or RFC3339 (1m-6d); wake once if unread"
    }
  }
}
```
