package persona.feature.settings

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import persona.core.contracts.api.AgentModel
import persona.core.contracts.api.ModelBinding
import persona.core.contracts.api.ModelConfigurationDraft
import persona.core.contracts.api.ModelProvider
import persona.core.contracts.api.ModelPurpose
import persona.core.contracts.api.ModelPurposeDetail
import persona.core.contracts.api.ProviderModels

class ModelVariantFoldingSettingsTest {
    private val neonEfforts = listOf("low", "medium", "high", "xhigh")

    private val agyModels = listOf(
        AgentModel("gemini-4-neon-low", "Gemini 4 Neon (Low)", efforts = neonEfforts, defaultEffort = "low"),
        AgentModel("gemini-4-neon-medium", "Gemini 4 Neon (Medium)", efforts = neonEfforts, defaultEffort = "medium"),
        AgentModel("gemini-4-neon-high", "Gemini 4 Neon (High)", efforts = neonEfforts, defaultEffort = "high"),
        AgentModel("gemini-4-neon-xhigh", "Gemini 4 Neon (XHigh)", efforts = neonEfforts, defaultEffort = "xhigh"),
        AgentModel("gemini-4-solo-high", "Gemini 4 Solo (High)", defaultEffort = "high"),
    )

    @Test fun modelPurposeStateFoldsAgyVariantsAndMapsEffortToConcreteSibling() {
        val provider = ModelProvider(id = "launcher.agy", name = "Antigravity CLI", kind = "launcher", agent = "agy")
        val purpose = ModelPurpose(
            id = "assistant",
            name = "Assistant",
            group = "Assistant",
            kind = "launcher",
            fields = listOf("provider", "model", "effort"),
            effective = ModelBinding(provider = "launcher.agy", model = "gemini-4-neon-medium"),
            override = ModelBinding(provider = "launcher.agy", model = "gemini-4-neon-xhigh"),
        )
        val state = ModelPurposeState(
            detail = ModelPurposeDetail(purpose = purpose, providers = listOf(provider)),
            draft = ModelConfigurationDraft(provider = "launcher.agy", model = "gemini-4-neon-xhigh", effort = ""),
            models = ProviderModelsState(
                provider = "launcher.agy",
                list = ProviderModels(agent = "agy", models = agyModels),
                loaded = true,
            ),
        )
        assertTrue(state.launcherBinding.folded)
        assertEquals("xhigh", state.launcherBinding.value)
        assertEquals("medium", state.launcherBinding.defaultEffort)
        assertEquals(listOf("low", "medium", "high", "xhigh"), state.launcherBinding.choices)

        val pickedLow = state.draftPickingEffort("low")
        assertEquals("gemini-4-neon-low", pickedLow.model)
        assertEquals("", pickedLow.effort)

        val pickedDefault = state.draftPickingEffort("")
        assertEquals("gemini-4-neon-medium", pickedDefault.model)
        assertEquals("", pickedDefault.effort)
    }

}
