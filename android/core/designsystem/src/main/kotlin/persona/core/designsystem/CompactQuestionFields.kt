package persona.core.designsystem

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import persona.core.contracts.Question
import persona.core.contracts.QuestionOption
import persona.core.domain.answer.AnswerBuilder
import persona.core.domain.answer.AnswerDraft
import persona.core.domain.answer.QuestionAnswers

/** Chat and the companion window share the same dense questions, without a card surface or page navigation. */
@Composable
fun CompactQuestionFields(
    questions: List<Question>,
    draft: AnswerDraft,
    onChange: (AnswerDraft) -> Unit,
    onSubmit: (AnswerDraft) -> Unit,
    inputHint: String,
    enabled: Boolean = true,
    inputEnabled: Boolean = enabled,
    optionEnabled: (Question, QuestionOption) -> Boolean = { _, _ -> true },
    recommendations: List<List<String>> = emptyList(),
    bodyStyle: TextStyle = PersonaTheme.type.body,
    detailStyle: TextStyle = PersonaTheme.type.caption,
    ink: Color = PersonaTheme.palette.ink,
    muted: Color = PersonaTheme.palette.ink3,
    accent: Color = PersonaTheme.palette.accent,
    line: Color = PersonaTheme.palette.line,
) {
    var detail by remember(questions) { mutableStateOf<QuestionOption?>(null) }
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        questions.forEachIndexed { qi, question ->
            Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(question.question, style = bodyStyle, color = ink)
                question.body?.takeIf { it.isNotBlank() }?.let { Text(it, style = bodyStyle, color = ink) }
                FlowRow(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    question.options.forEachIndexed { oi, option ->
                        val shown = AnswerBuilder.display(option.label)
                        val recommended = shown.recommended || option.label in recommendations.getOrNull(qi).orEmpty()
                        val selected = option.label in draft.picks[question.question].orEmpty()
                        val available = enabled && optionEnabled(question, option)
                        Surface(
                            modifier = Modifier.widthIn(max = 180.dp)
                                .semantics { this.selected = selected }
                                .combinedClickable(
                                    enabled = available,
                                    role = if (question.multiSelect) Role.Checkbox else Role.RadioButton,
                                    onLongClick = { detail = option },
                                    onClick = {
                                        val next = QuestionAnswers.pick(questions, draft, qi, oi)
                                        onChange(next)
                                        if (QuestionAnswers.submitOnPick(questions, next)) onSubmit(next)
                                    },
                                ),
                            shape = RoundedCornerShape(8.dp),
                            color = if (selected) ink.copy(alpha = 0.08f) else Color.Transparent,
                            border = BorderStroke(if (selected) 2.dp else 1.dp, if (recommended) accent else if (selected) ink else line),
                        ) {
                            Column(Modifier.padding(horizontal = 8.dp, vertical = 5.dp)) {
                                Text(shown.text, style = bodyStyle, color = (if (recommended) accent else ink).copy(alpha = if (available) 1f else 0.4f),
                                    fontWeight = if (selected || recommended) FontWeight.Medium else FontWeight.Normal,
                                    maxLines = 1, overflow = TextOverflow.Ellipsis)
                                option.description?.takeIf(String::isNotBlank)?.let {
                                    Text(it, style = detailStyle, color = muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                }
                            }
                        }
                    }
                }
                val value = draft.other[question.question].orEmpty()
                BasicTextField(
                    value = value,
                    onValueChange = { onChange(draft.copy(page = 0, other = draft.other + (question.question to it))) },
                    enabled = inputEnabled,
                    minLines = 1,
                    maxLines = 6,
                    textStyle = bodyStyle.copy(color = ink),
                    cursorBrush = SolidColor(accent),
                    modifier = Modifier.fillMaxWidth().testTag("question-input-$qi")
                        .semantics { contentDescription = "${question.question}: $inputHint" }
                        .border(1.dp, line, RoundedCornerShape(6.dp)).padding(horizontal = 8.dp, vertical = 6.dp),
                    decorationBox = { field ->
                        Box {
                            if (value.isEmpty()) Text(inputHint, style = bodyStyle, color = muted, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            field()
                        }
                    },
                )
            }
        }
    }
    detail?.let { option ->
        AlertDialog(
            onDismissRequest = { detail = null },
            title = { Text(AnswerBuilder.display(option.label).text) },
            text = { Text(option.description.orEmpty()) },
            confirmButton = { TextButton(onClick = { detail = null }) { Text(stringResource(android.R.string.ok)) } },
        )
    }
}
