package persona.core.domain.answer

import persona.core.contracts.Question

/** Selection for a question list. Navigation is separate from answering; typed words always win. */
object QuestionAnswers {
    fun pick(questions: List<Question>, draft: AnswerDraft, questionIndex: Int, optionIndex: Int): AnswerDraft {
        val question = questions[questionIndex]
        val label = question.options[optionIndex].label
        val selected = draft.picks[question.question].orEmpty()
        val picks = if (!question.multiSelect) setOf(label)
            else if (label in selected) selected - label else selected + label
        return draft.copy(page = 0, picks = draft.picks + (question.question to picks))
    }

    fun ready(questions: List<Question>, draft: AnswerDraft): Boolean = questions.isNotEmpty() && questions.all { question ->
        !draft.other[question.question].isNullOrBlank() ||
            question.options.any { it.label in draft.picks[question.question].orEmpty() }
    }

    fun submitOnPick(questions: List<Question>, draft: AnswerDraft): Boolean =
        questions.size == 1 && !questions.single().multiSelect &&
            draft.other[questions.single().question].isNullOrBlank()
}
