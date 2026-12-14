package persona.feature.chat

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.test.ext.junit.runners.AndroidJUnit4
import coil3.ImageLoader
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.annotation.Config
import persona.core.contracts.FeedItem
import persona.core.contracts.Item
import persona.core.contracts.SessionKey
import persona.core.designsystem.AppStyle
import persona.core.designsystem.PersonaTheme
import persona.core.domain.lines.ChatLine
import persona.core.domain.lines.ChatRow
import persona.core.domain.lines.LineItem
import persona.core.domain.tasks.AssistantLines
import java.time.ZoneOffset

@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], qualifiers = "en-w400dp-h1200dp-xhdpi")
class AssistantBackgroundRecordsCrashTest {
    @get:Rule val rule = createComposeRule()

    @Test fun backgroundNoticeAndFeedRevisitingADayRemainInspectable() {
        // The transcript merger appends feed after a non-user notice, revisiting the notice's day.
        val notice = ChatLine.Row(ChatRow("notice", LineItem(Item(
            "notice", role = "system", kind = "notice", text = "Recent background notice",
            ts = "2026-12-12T10:00:00Z",
        ))))
        val feed = listOf(
            FeedItem("older", "main", "2026-12-11T10:00:00Z", "notice", body = buildJsonObject {
                put("text", "Older audit entry")
            }),
            FeedItem("recent", "main", "2026-12-12T11:00:00Z", "notice", body = buildJsonObject {
                put("text", "Recent audit entry")
            }),
        )
        val lines = AssistantLines.lines(listOf(notice), feed, ZoneOffset.UTC)
        assertEquals(2, lines.count { it.id == "day-2026-12-12" })
        showRecords(lines)
        rule.onNodeWithText("Recent background notice").assertIsDisplayed()
        rule.onNodeWithText("Older audit entry", substring = true).assertIsDisplayed()
        rule.onNodeWithText("Recent audit entry", substring = true).assertIsDisplayed()
    }

    @Test fun chronologicalRecordsKeepTheirOrderAndContent() {
        val notice = ChatLine.Row(ChatRow("notice", LineItem(Item(
            "notice", role = "system", kind = "notice", text = "Earlier background notice",
            ts = "2026-12-11T09:00:00Z",
        ))))
        val feed = listOf(
            FeedItem("older", "main", "2026-12-11T10:00:00Z", "notice", body = buildJsonObject {
                put("text", "Older audit entry")
            }),
            FeedItem("recent", "main", "2026-12-12T11:00:00Z", "notice", body = buildJsonObject {
                put("text", "Recent audit entry")
            }),
        )
        val lines = AssistantLines.lines(listOf(notice), feed, ZoneOffset.UTC)
        assertEquals(listOf("day-2026-12-11", "notice", "feed-older", "day-2026-12-12", "feed-recent"),
            lines.map { it.id })
        showRecords(lines)
        val noticeTop = rule.onNodeWithText("Earlier background notice").getUnclippedBoundsInRoot().top
        val olderTop = rule.onNodeWithText("Older audit entry", substring = true).getUnclippedBoundsInRoot().top
        val recentTop = rule.onNodeWithText("Recent audit entry", substring = true).getUnclippedBoundsInRoot().top
        org.junit.Assert.assertTrue(noticeTop < olderTop && olderTop < recentTop)
        rule.onNodeWithText("Recent audit entry", substring = true).assertIsDisplayed()
    }

    private fun showRecords(lines: List<ChatLine>) {
        rule.setContent {
            PersonaTheme(darkTheme = false, reduceMotion = true, style = AppStyle.Brief) {
                val context = LocalContext.current
                val loader = remember { ImageLoader.Builder(context).build() }
                DisposableEffect(loader) { onDispose { loader.shutdown() } }
                Box(Modifier.fillMaxSize().background(PersonaTheme.palette.background)) {
                    AssistantBackgroundRecords(
                        lines, SessionKey("computer", "main"), loader,
                        onToggle = {}, onFold = {}, folding = emptySet(), foldErrors = emptyMap(),
                        onFullText = {}, onDismiss = {},
                    )
                }
            }
        }
    }
}
