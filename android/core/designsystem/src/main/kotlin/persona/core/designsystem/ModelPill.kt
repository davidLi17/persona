package persona.core.designsystem

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Text
import androidx.compose.material3.minimumInteractiveComponentSize
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.disabled
import androidx.compose.ui.semantics.role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.rememberTextMeasurer
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import persona.core.designsystem.icons.PersonaIcons
import persona.core.designsystem.icons.PhIcons

/** Toolbar density. The actual space left by the other controls decides which marks fit. */
enum class ModelPillWidth {
    Wide, Narrow, Small, Compact, AgentComposer;

    companion object {
        fun of(composerDp: Float): ModelPillWidth = when {
            composerDp >= WIDE -> Wide
            composerDp >= NARROW -> Narrow
            composerDp >= SMALL -> Small
            else -> Compact
        }

        private const val WIDE = 600f
        private const val NARROW = 520f
        private const val SMALL = 420f
    }
}

@Composable
fun ComposerModelPillSlot(
    composerDp: Float,
    compactShell: Boolean,
    modifier: Modifier = Modifier,
    content: @Composable (ModelPillWidth) -> Unit,
) {
    Box(modifier, contentAlignment = Alignment.CenterEnd) {
        content(if (compactShell) ModelPillWidth.AgentComposer else ModelPillWidth.of(composerDp))
    }
}

/** The next message's setup while a switch is pending, otherwise the current one. */
data class ModelPillContent(
    val provider: String,
    val model: String? = null,
    val engine: AgentMarkSpec? = null,
    val effort: String? = null,
    val ultracode: Boolean = false,
    val pending: Boolean = false,
    /** The words for a list being read with no model known yet ("Loading model…"); null: not loading. */
    val loading: String? = null,
    /** The model's list could not be read and no model is known: the warning in the danger color. */
    val failed: Boolean = false,
    /** Non-standard acknowledged live speed (`fast`, `ultrafast`); null for Standard or unreported (#14495). */
    val speed: String? = null,
)

/** A provider's letter tile (the web's `ProviderMark`): its first letter in a small framed square, in the secondary ink. */
@Composable
fun JProviderTile(name: String, modifier: Modifier = Modifier, size: Dp = Tokens.Size.markS) {
    val palette = PersonaTheme.palette
    val shape = RoundedCornerShape(Tokens.Space.xs)
    Box(modifier.size(size).clip(shape).border(Tokens.Size.line, palette.ink2, shape), contentAlignment = Alignment.Center) {
        Text(name.trim().take(1).uppercase(), style = PersonaTheme.type.micro.copy(fontWeight = FontWeight.SemiBold,
            fontSize = PersonaTheme.type.micro.fontSize * TILE_LETTER), color = palette.ink2, maxLines = 1)
    }
}

private const val TILE_LETTER = 0.85f

private val qualifier = Regex("""^(.*?)\s*[(（\[]([^()（）\[\]]*)[)）\]]\s*$""")
private val contextSize = Regex(
    """(\d+(?:\.\d+)?)\s*([km])(?:\s*(?:context|ctx|tokens?|上下文|コンテキスト))?""", RegexOption.IGNORE_CASE,
)

/** Web pillShortName keeps a context size but drops other trailing qualifiers. */
internal fun pillShortName(name: String): String {
    val match = qualifier.matchEntire(name) ?: return name
    val base = match.groupValues[1].trim().ifEmpty { return name }
    val size = contextSize.matchEntire(match.groupValues[2].trim()) ?: return base
    return "$base ${size.groupValues[1]}${size.groupValues[2].uppercase()}"
}

/** Keep the model, effort and speed readable even on a compact phone. */
@Composable
fun JModelPill(
    content: ModelPillContent,
    spoken: String,
    onClick: (() -> Unit)?,
    modifier: Modifier = Modifier,
    width: ModelPillWidth = ModelPillWidth.Narrow,
    open: Boolean = false,
    enabled: Boolean = true,
) {
    val palette = PersonaTheme.palette
    val small = width != ModelPillWidth.Wide && width != ModelPillWidth.Narrow
    val text = if (small) PersonaTheme.type.micro else PersonaTheme.type.caption
    val mark = if (small) Tokens.Size.markXS else Tokens.Size.markS
    val gap = Tokens.Space.xs
    val density = LocalDensity.current
    val measurer = rememberTextMeasurer()
    BoxWithConstraints(
        modifier.heightIn(min = Tokens.Size.wellXS)
            .then(if (onClick != null) Modifier.minimumInteractiveComponentSize() else Modifier)
            .clip(CircleShape)
            .then(if (open) Modifier.background(palette.surfaceStrong).border(Tokens.Size.line, palette.line, CircleShape) else Modifier)
            .then(if (onClick != null) Modifier.clickable(enabled = enabled, role = Role.Button, onClick = onClick) else Modifier)
            .clearAndSetSemantics {
                contentDescription = spoken
                if (onClick != null) role = Role.Button
                if (!enabled) disabled()
            }
            .stableAlpha(if (enabled) 1f else DISABLED)
            .padding(horizontal = gap),
        contentAlignment = Alignment.CenterEnd,
    ) {
        val speed = content.speed?.takeIf { it == "fast" || it == "ultrafast" }
        val iconWidth = with(density) { mark.roundToPx() + gap.roundToPx() }
        val fixed = iconWidth * listOf(content.pending, content.ultracode, speed != null,
            content.loading != null || content.failed).count { it } +
            if (speed == "ultrafast") with(density) { mark.roundToPx() } else 0
        val model = content.model ?: content.loading ?: content.provider
        fun label(name: String) = if (content.effort == null) name else "$name · ${content.effort}"
        fun roomAfter(value: String) = constraints.maxWidth - fixed -
            measurer.measure(value, style = text, softWrap = false).size.width
        val full = label(model)
        val room = roomAfter(full)
        val engine = content.engine?.takeIf { room >= iconWidth * 2 }
        val shown = if (room >= iconWidth) full else label(pillShortName(model))
        val caret = room >= iconWidth || (shown != full && roomAfter(shown) >= iconWidth)
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(gap)) {
            if (content.pending) JIcon(PhIcons.Clock, null, size = mark, tint = palette.ink3)
            when {
                content.loading != null -> JSpinner(Modifier.size(mark))
                content.failed -> JIcon(PhIcons.Warning, null, size = mark, tint = palette.danger.dot)
                engine != null -> JAgentMark(engine, Modifier.testTag("pill-engine"), size = mark)
            }
            // On very small screens or at large font scales wrap the text, leaving the speed mark intact.
            Text(shown, Modifier.weight(1f, fill = false), style = text, color = palette.ink)
            if (speed != null) JSpeedMark(speed, size = mark, tint = palette.ink2, modifier = Modifier.testTag("pill-speed-$speed"))
            if (content.ultracode) JIcon(PhIcons.Stack, null, size = mark, tint = palette.ink2)
            if (caret) JIcon(PhIcons.CaretDown, null, size = mark, tint = palette.ink2)
        }
    }
}

/** Single bolt for Fast, paired bolts for Ultrafast (web `SpeedMark.tsx`, #14495). */
@Composable
internal fun JSpeedMark(speed: String?, size: Dp, tint: Color, modifier: Modifier = Modifier) {
    when (speed) {
        "fast" -> JIcon(PersonaIcons.speed, null, modifier = modifier, size = size, tint = tint)
        "ultrafast" -> Row(modifier, verticalAlignment = Alignment.CenterVertically) {
            JIcon(PersonaIcons.speed, null, size = size, tint = tint)
            JIcon(PersonaIcons.speed, null, size = size, tint = tint)
        }
    }
}

private const val DISABLED = 0.5f

/**
 * The line across the chat where the replies' model changed (#5055, the web's `ModelChangeDivider` from #5034): a chip
 * "Opus 5.5 → Sonnet 4.5" between two hairlines, not a control. The screen reader hears [spoken].
 */
@Composable
fun JModelChangeDivider(text: String, spoken: String, modifier: Modifier = Modifier) {
    val palette = PersonaTheme.palette
    androidx.compose.foundation.layout.BoxWithConstraints(modifier.fillMaxWidth().padding(vertical = Tokens.Space.s)
        .clearAndSetSemantics { contentDescription = spoken }) {
        // the chip is measured first, keeping a short stretch of line each side; the lines share what it leaves
        val chip = maxWidth - (Tokens.Space.l + Tokens.Space.m) * 2
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Tokens.Space.m)) {
            Box(Modifier.weight(1f).height(Tokens.Size.line).background(palette.line))
            Row(Modifier.widthIn(max = chip).clip(CircleShape).border(Tokens.Size.line, palette.line, CircleShape)
                .padding(horizontal = Tokens.Space.s, vertical = Tokens.Space.xs),
                verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Tokens.Space.sm)) {
                JIcon(persona.core.designsystem.icons.PersonaIcons.model, null, size = Tokens.Size.markXS, tint = palette.ink3)
                Text(text, style = PersonaTheme.type.micro, color = palette.ink3, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            Box(Modifier.weight(1f).height(Tokens.Size.line).background(palette.line))
        }
    }
}
