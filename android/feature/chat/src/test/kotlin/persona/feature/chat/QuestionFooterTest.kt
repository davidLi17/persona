package persona.feature.chat

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.annotation.Config
import persona.core.contracts.Interaction
import persona.core.contracts.Question
import persona.core.contracts.QuestionOption
import persona.core.contracts.Resolution
import persona.core.designsystem.PersonaTheme

/** The compact question list: no pages, explicit answers, and one submit for the whole list. */
@RunWith(AndroidJUnit4::class)
@Config(sdk = [35], qualifiers = "en-w400dp-h800dp-xhdpi", application = QuestionTestApplication::class)
class QuestionFooterTest {
    @get:Rule val rule = createComposeRule()
    private val format = Question("Choose a format", options = listOf(QuestionOption("JSON (Recommended)", "Small and readable"), QuestionOption("CSV")))
    private val tests = Question("Which tests?", multiSelect = true, options = listOf(QuestionOption("Unit"), QuestionOption("UI")))
    private val sent = mutableListOf<Resolution>()

    private fun show(questions: List<Question>) {
        rule.setContent {
            PersonaTheme(reduceMotion = true) {
                InteractionPanel(listOf(Interaction("q", kind = "question", canCancel = true, questions = questions)), null,
                    600.dp, null, emptySet(), { _, resolution -> sent += resolution }, null, {}, terminalHelp = false)
            }
        }
    }

    @Test fun allQuestionsAndInputsAppearTogetherWithOneSubmitAndNoPreselection() {
        show(listOf(format, tests))
        rule.onNodeWithText(format.question).assertIsDisplayed()
        rule.onNodeWithText(tests.question).assertIsDisplayed()
        rule.onAllNodes(hasSetTextAction()).assertCountEquals(2)
        rule.onNodeWithText("JSON").assertIsNotSelected()
        rule.onNodeWithText("Small and readable").assertExists()
        rule.onAllNodesWithText("Submit").assertCountEquals(1)
        rule.onNodeWithText("Submit").assertIsNotEnabled()
        rule.onNodeWithText("Previous").assertDoesNotExist()
        rule.onNodeWithText("Next").assertDoesNotExist()
        rule.onNodeWithContentDescription("Question 1 of 2").assertDoesNotExist()
        rule.onNodeWithContentDescription("Close question without answering").assertIsEnabled()
        rule.onNodeWithText("CSV").performClick()
        rule.onNodeWithText("Unit").performClick()
        rule.onNodeWithText("UI").performClick()
        rule.onNodeWithText("Unit").performClick() // Multi-select still toggles.
        assertTrue(sent.isEmpty())
        rule.onNodeWithText("Submit").assertIsEnabled().performClick()
        assertEquals(Resolution(answers = mapOf(format.question to "CSV", tests.question to "UI")), sent.single())
    }

    @Test fun everyQuestionCanBeAnsweredByTypingIncludingQuestionsWithoutOptions() {
        val questions = (1..5).map { Question("Question $it") }
        show(questions)
        questions.forEachIndexed { index, _ ->
            rule.onNodeWithTag("question-input-$index").performScrollTo().performTextReplacement("Answer $index")
        }
        rule.onNodeWithText("Submit").assertIsEnabled().performClick()
        assertEquals(questions.withIndex().associate { (index, q) -> q.question to "Answer $index" }, sent.single().answers)
    }

    @Test fun aSingleChoiceSubmitsImmediatelyOnlyWithoutTypedWords() {
        show(listOf(format))
        rule.onNodeWithText("JSON").performClick()
        assertEquals(Resolution(answers = mapOf(format.question to "JSON (Recommended)")), sent.single())
    }

    @Test fun typedWordsWinAndStillNeedSubmitAfterPickingAnOption() {
        show(listOf(format))
        rule.onNodeWithTag("question-input-0").performTextReplacement(" YAML ")
        rule.onNodeWithText("CSV").performClick()
        assertTrue(sent.isEmpty())
        rule.onNodeWithTag("question-input-0").assertTextContains(" YAML ")
        rule.onNodeWithText("Submit").assertIsEnabled().performClick()
        assertEquals(Resolution(answers = mapOf(format.question to "YAML")), sent.single())
    }

    @Test fun longPressShowsFullOptionDetailsWithoutAnswering() {
        show(listOf(format))
        rule.onNodeWithText("JSON").performTouchInput { longClick() }
        rule.onAllNodesWithText("Small and readable").assertCountEquals(2)
        assertTrue(sent.isEmpty())
    }
}
