package persona.core.data

import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Test
import persona.core.contracts.AssistantSettingsEvent
import persona.core.contracts.ServerEvent

class AssistantConversationPinsTest {
    @Test fun onlyTwoExplicitCapabilitiesEnableOrthogonalPins() {
        val flags = listOf(null, false, true)
        for (supported in flags) for (orthogonal in flags) {
            val profile = buildJsonObject {
                supported?.let { put("conversation_pins_supported", it) }
                orthogonal?.let { put("conversation_pins_orthogonal", it) }
            }
            assertEquals(supported == true && orthogonal == true, profile.supportsOrthogonalPins())
        }
        assertEquals(AssistantSettingsEvent, ServerEvent.decode("""{"type":"assistant_settings"}"""))
    }
}
