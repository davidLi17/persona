package persona.feature.assistant.settings

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.width
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performSemanticsAction
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertFalse
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import persona.core.designsystem.PersonaTheme

@RunWith(AndroidJUnit4::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [35], qualifiers = "en-w360dp-h900dp-xhdpi")
class AssistantSettingsNarrowTitlesTest {
    @get:Rule val rule = createComposeRule()

    @Test fun followUpTitleFitsNarrowSettings() {
        rule.setContent {
            PersonaTheme(reduceMotion = true) {
                Box(Modifier.width(328.dp)) { FollowUpModeRow("steer", true) {} }
            }
        }
        val layouts = mutableListOf<TextLayoutResult>()
        rule.onNodeWithText("Follow-up messages", useUnmergedTree = true)
            .performSemanticsAction(SemanticsActions.GetTextLayoutResult) { assertTrue(it(layouts)) }
        assertTrue(layouts.isNotEmpty())
        val layout = layouts.single()
        val last = layout.lineCount - 1
        assertFalse(layout.isLineEllipsized(last))
        assertFalse(layout.didOverflowHeight)
        assertEquals("Follow-up messages".length, layout.getLineEnd(last, visibleEnd = true))
        for (line in 0..last) {
            assertTrue(layout.getLineRight(line) <= layout.layoutInput.constraints.maxWidth)
        }
    }
}
