package persona.core.contracts

import org.junit.Assert.*
import org.junit.Test
import persona.core.contracts.api.AgentModel

class ModelNamesFixtureTest {
    @Test fun namesMatchTheWebSpelling() {
        for ((id, expected) in listOf(
            "claude-opus-5-5" to "Opus5.5",
            "claude-opus-5.5" to "Opus5.5",
            "gpt-6.3-astra" to "GPT 6.3 astra",
            "gemini-4-neon" to "Gemini 4 Neon",
        )) {
            assertEquals(expected, ModelNames.display(id))
            assertEquals(expected, AgentModel(id).label)
            assertEquals(id, AgentModel(id).id)
        }
        assertEquals("Opus5.5", AgentModel("claude-opus-5-5", "Claude Opus 5.5").label)
        assertEquals("Opus5.5", AgentModel("claude-opus-5-5", "Opus 5.5 (1M context)").label)
    }
    @Test fun identityIgnoresRoutingAndDisplaySeparators() {
        assertTrue(ModelNames.same("gateway/claude-opus-5-5[1m]", "Opus5.5"))
        assertTrue(ModelNames.same("gpt-6.3-astra", "GPT 6.3 astra"))
        assertFalse(ModelNames.same("opus", "seed-ultrafast"))
    }
    @Test fun absentModelSwitchPreservesLegacyWireValues() {
        val old = JsonCodec.decodeFromString<Item>("""{"id":"n1","seq":1,"role":"system","kind":"notice","text":"Set model to sonnet"}""")
        assertNull(old.modelSwitch)
        val current = JsonCodec.decodeFromString<Item>("""{"id":"n2","seq":2,"role":"system","kind":"notice","model_switch":"claude-sonnet-4-5"}""")
        assertEquals("claude-sonnet-4-5", current.modelSwitch)
    }
}
