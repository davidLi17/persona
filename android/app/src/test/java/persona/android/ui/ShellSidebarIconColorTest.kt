package persona.android.ui

import android.app.Application
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.runtime.mutableStateOf
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.rules.RuleChain
import org.junit.runner.RunWith
import org.robolectric.annotation.Config
import persona.core.contracts.api.ExtensionUiPlace
import persona.core.designsystem.JHue
import persona.core.designsystem.NavItem
import persona.core.designsystem.PersonaTheme
import persona.feature.chat.StarredMessagesState

@RunWith(AndroidJUnit4::class)
@Config(application = Application::class, sdk = [35])
class ShellSidebarIconColorTest {
    private val rule = createComposeRule()
    @get:Rule val host = RuleChain.outerRule(ComponentActivityHostRule()).around(rule)

    @Test fun starredEntryHasNoAttentionBadgeForSavedMessages() {
        val count = mutableStateOf<Int?>(1)
        var result: List<NavItem> = emptyList()
        rule.setContent {
            PersonaTheme(reduceMotion = true) {
                result = ShellTopNavigationPages(
                    starredState = StarredMessagesState(count = count.value),
                    showLarkMessages = false,
                    merged = false,
                    hasMetrics = false,
                    extensionPages = emptyList(),
                )
            }
        }
        for (savedCount in listOf(1, 42, 0)) {
            rule.runOnIdle { count.value = savedCount }
            rule.waitForIdle()
            assertEquals(0, result.single { it.key == "starred" }.badge)
            assertEquals(false, result.single { it.key == "starred" }.dot)
        }
        rule.runOnIdle { count.value = null }
        rule.waitForIdle()
        assertEquals(0, result.count { it.key == "starred" })
    }

    @Test fun shellTopNavigationPagesPropagatesExtensionIconColorAndIgnoresInvalidValues() {
        var result: List<NavItem> = emptyList()
        val places = listOf(
            ExtensionUiPlace("example-garden", "garden", "Garden", "nav_page", icon = "calendar", iconColor = "green"),
            ExtensionUiPlace("example-alert", "alert", "Alert", "nav_page", icon = "bell", iconColor = "RED"),
            ExtensionUiPlace("example-notes", "notes", "Notes", "nav_page", icon = "list"),
            ExtensionUiPlace("example-odd", "odd", "Odd", "nav_page", icon = "chart", iconColor = "brown"),
        )
        rule.setContent {
            PersonaTheme(reduceMotion = true) {
                result = ShellTopNavigationPages(
                    starredState = null,
                    showLarkMessages = true,
                    merged = false,
                    hasMetrics = true,
                    extensionPages = places,
                )
            }
        }
        rule.waitForIdle()
        val byKey = result.associateBy { it.key }
        assertNull(byKey.getValue("messages").iconHue)
        assertNull(byKey.getValue("machines").iconHue)
        assertEquals(JHue.Green, byKey.getValue("extension:example-garden/garden").iconHue)
        assertEquals(JHue.Red, byKey.getValue("extension:example-alert/alert").iconHue)
        assertNull(byKey.getValue("extension:example-notes/notes").iconHue)
        assertNull(byKey.getValue("extension:example-odd/odd").iconHue)
    }
}
