package persona.feature.chat

import persona.core.designsystem.text
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.ui.res.stringResource
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.style.TextOverflow
import persona.core.contracts.Interaction
import persona.core.designsystem.PersonaTypography
import persona.core.domain.answer.permissionSummary

/** Shared by the request inbox and the conversation authorization panel. */
@Composable
fun PermissionRequestSummary(request: Interaction, maxLines: Int = Int.MAX_VALUE, linkify: Boolean = true, editedText: String? = null) {
    ApprovalPreview(request, editedText)
    val summary = remember(request) { request.permissionSummary() }
    val original = summary.text.text()
    // Older clients get a complete summary. Leave sender, reply and privacy warnings in place,
    // but never show the original body again below the edited draft.
    val text = request.messagePreview?.body
        ?.takeIf { request.toolName == "message_send" && it.isNotEmpty() && original.endsWith("\n$it") }
        ?.let { original.dropLast(it.length + 1).substringBeforeLast("\n\n", original) } ?: original
    Text(if (summary.monospace || !linkify) AnnotatedString(text) else chatLinkAnnotations(text),
        style = PersonaTypography.cardBody,
        fontFamily = if (summary.monospace) FontFamily.Monospace else null,
        maxLines = if (summary.monospace) 2 else maxLines, overflow = TextOverflow.Ellipsis)
    summary.description?.let {
        Text(it, style = PersonaTypography.meta, color = MaterialTheme.colorScheme.onSurfaceVariant,
            maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/** Keep all approval surfaces on the same literal preview, including the agent list. */
@Composable
fun ApprovalPreview(request: Interaction, editedText: String? = null) {
    request.messagePreview?.let { preview ->
        val target = preview.targetName?.takeIf { it.isNotBlank() } ?: preview.targetId
        if (!target.isNullOrBlank()) Text(stringResource(R.string.chat_preview_to, target), style = PersonaTypography.cardBody)
        preview.subject?.takeIf { it.isNotBlank() }?.let { Text(it, style = PersonaTypography.cardBody) }
        if (preview.mentions.isNotEmpty()) Text(preview.mentions.joinToString(" ") { "@" + it.removePrefix("@") },
            style = PersonaTypography.meta, color = MaterialTheme.colorScheme.onSurfaceVariant)
        Text(editedText ?: preview.body, style = PersonaTypography.cardBody)
        if (preview.truncated) Text(stringResource(R.string.chat_preview_cut), style = PersonaTypography.meta)
    }
    request.contextView?.let { evidence ->
        Text(evidence.fallback, style = PersonaTypography.meta, color = MaterialTheme.colorScheme.onSurfaceVariant)
        evidence.previewUrl?.let { ChatLinkText(it) }
    }
    request.contextText?.takeIf { it.isNotBlank() }?.let {
        Text(it, style = PersonaTypography.meta, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}
