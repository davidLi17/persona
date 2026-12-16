package persona.feature.assistant

import persona.core.contracts.Direction
import persona.core.contracts.ExternalDirection
import persona.core.contracts.Session
import persona.core.contracts.SessionKey
import persona.core.contracts.api.AssistantSnapshot

/** Direction tree node for a direction lead (pinned or unpinned) or an ordinary conversation home. */
internal fun ConversationGroups.sidebarTreeNode(session: Session): Direction? =
    if (!session.archived && session.sessionId in leaderIds) {
        tree?.direction(session.sessionId)?.takeUnless { it.secretary }
    } else {
        conversationHome(session)
    }

/**
 * Resolves pinned conversations in hub order when `conversation_pins_orthogonal` is active (`P ∩ {M, B} = ∅`,
 * allowing active direction leads to be pinned alongside ordinary chats, #32533).
 */
internal fun orthogonalPinnedConversations(snapshot: AssistantSnapshot): List<Session> {
    if (!snapshot.conversationPinsOrthogonal) return emptyList()
    if (snapshot.pinnedConversations.isEmpty()) return emptyList()
    val background = snapshot.backgroundSupervisor?.takeIf(String::isNotBlank)
    val eligible = snapshot.conversations.distinctBy { it.key }.filter {
        !it.archived && it.key != snapshot.mainSession && it.sessionId != background
    }
    if (eligible.isEmpty()) return emptyList()
    val seenKeys = HashSet<SessionKey>()
    val seenConversations = HashSet<String>()
    return snapshot.pinnedConversations.mapNotNull { rawPin ->
        val pin = rawPin
        if (pin.conversationId.isBlank()) return@mapNotNull null
        if (pin.conversationId == background || !seenConversations.add(pin.conversationId)) return@mapNotNull null
        val matched = eligible.firstOrNull {
            it.sessionId == pin.conversationId && pin.machineId.isNotEmpty() && it.machineId == pin.machineId
        } ?: eligible.firstOrNull { it.sessionId == pin.conversationId }
        matched?.takeIf { seenKeys.add(it.key) }
    }
}
