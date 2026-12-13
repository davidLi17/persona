package persona.feature.settings

import android.content.Context
import android.content.res.Configuration
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import java.util.Locale
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.annotation.Config
import persona.core.designsystem.PersonaTheme

@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], qualifiers = "en-w400dp-h1200dp-xhdpi")
class AssistantTokenSpeedSettingsTest {
    @get:Rule val rule = createComposeRule()

    private val context: Context get() = ApplicationProvider.getApplicationContext()

    @Test fun loadsAndSavesTheCurrentAssistantsPreference() {
        var saved = true
        rule.setContent {
            PersonaTheme(reduceMotion = true) {
                AssistantTokenSpeedOption(load = { saved }, save = { saved = it; saved })
            }
        }
        val row = rule.onNodeWithTag("settings-assistant-token-speed")
        row.assertIsDisplayed().assertIsOn()
        row.performClick()
        rule.waitForIdle()
        assertFalse(saved)
        row.assertIsOff()
        row.performClick()
        rule.waitForIdle()
        assertTrue(saved)
        row.assertIsOn()
    }

    @Test fun searchFindsAppearanceByTpsAndTokPerSecInAllThreeLanguages() {
        val enConfig = Configuration(context.resources.configuration).apply {
            setLocale(Locale.forLanguageTag("en"))
        }
        val enToggleTitle = context.createConfigurationContext(enConfig).resources.getString(R.string.settings_assistant_token_speed)

        for (language in listOf("en", "zh-CN", "ja")) {
            val config = Configuration(context.resources.configuration).apply {
                setLocale(Locale.forLanguageTag(language))
            }
            val resources = context.createConfigurationContext(config).resources
            val title = resources.getString(R.string.settings_style_title)
            val aliases = resources.getString(R.string.settings_search_appearance_aliases)
            val toggleTitle = resources.getString(R.string.settings_assistant_token_speed)
            val toggleHint = resources.getString(R.string.settings_assistant_token_speed_hint)
            assertTrue("$language toggle title must be non-blank", toggleTitle.isNotBlank())
            assertTrue("$language toggle hint must be non-blank", toggleHint.isNotBlank())
            if (language != "en") {
                assertNotEquals("$language toggle title must be localized", enToggleTitle, toggleTitle)
            }
            val localizedAliasToken = aliases.split(" ").last { it.isNotBlank() && !it.equals("TPS", ignoreCase = true) && it != "tok/s" }
            for (query in listOf("TPS", "tok/s", localizedAliasToken)) {
                assertTrue(
                    "$language: '$query' must match Appearance settings search",
                    settingsSearchMatches(query, title, aliases = aliases),
                )
            }
        }
    }
}
