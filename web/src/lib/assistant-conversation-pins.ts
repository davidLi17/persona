import type { AssistantInfo } from "./types";

// undefined selects the original direction-based layout. An empty array means
// the owner has no pins, including after removing the last direction pin.
export function conversationPinIds(assistant: AssistantInfo | null | undefined): string[] | undefined {
  if (assistant?.conversation_pins_supported !== true || assistant.conversation_pins_orthogonal !== true) return undefined;
  const ids = new Set<string>();
  for (const pin of assistant.pinned_conversations ?? []) {
    const id = pin.conversation_id;
    if (id && id !== assistant.main && id !== assistant.background_supervisor) ids.add(id);
  }
  return [...ids];
}
