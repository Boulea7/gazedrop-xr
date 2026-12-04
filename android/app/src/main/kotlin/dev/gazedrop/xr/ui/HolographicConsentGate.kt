package dev.gazedrop.xr.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.interaction.collectIsHoveredAsState
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.LocalIndication
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.SemanticsPropertyReceiver
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.pico.spatial.ui.design.Text
import dev.gazedrop.xr.R
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.model.InboxItem
import dev.gazedrop.xr.model.PairingSymbols
import dev.gazedrop.xr.ui.theme.GazeDropPalette as Colors
import dev.gazedrop.xr.ui.theme.GazeDropTokens
import dev.gazedrop.xr.ui.theme.glassSurface
import java.util.Locale

internal fun AppLocale.text(zh: String, en: String) = if (this == AppLocale.ZH_CN) zh else en

/** Visual emphasis of a [FileAction]; kept pure so hit-target/contrast policy is JVM-testable (T27). */
internal enum class ActionTone { DISABLED, PRIMARY, SECONDARY }

internal fun fileActionTone(enabled: Boolean, primary: Boolean): ActionTone = when {
    !enabled -> ActionTone.DISABLED
    primary -> ActionTone.PRIMARY
    else -> ActionTone.SECONDARY
}

/**
 * Gaze focus (Spatial focus drives the eye cursor) and pointer hover both get
 * the accent edge so the wearer can see which action the gaze is on (T27).
 */
internal fun fileActionHighlighted(enabled: Boolean, focused: Boolean, hovered: Boolean): Boolean =
    enabled && (focused || hovered)

/** Layout of the accept/decline pair for a given card content width and font scale (T23). */
internal enum class ConsentButtonLayout { EQUAL_ROW, STACKED }

/**
 * At narrow widths (e.g. a 390dp window at fontScale 1.2) two equal buttons
 * would force the labels onto two lines or ellipsize the primary action. Below
 * the budget the pair stacks full-width so every label stays on one line.
 */
internal fun consentButtonLayout(availableWidthDp: Float, fontScale: Float = 1f): ConsentButtonLayout {
    val twoButtonsMinimumDp = 2f * 150f * fontScale + GazeDropTokens.ActionSpacing.value
    return if (availableWidthDp >= twoButtonsMinimumDp) ConsentButtonLayout.EQUAL_ROW
    else ConsentButtonLayout.STACKED
}

@Composable
internal fun FileAction(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    primary: Boolean = false,
    enabled: Boolean = true,
    icon: Int? = null,
) {
    val shape = RoundedCornerShape(28.dp)
    val tone = fileActionTone(enabled, primary)
    val ink = when (tone) {
        ActionTone.DISABLED -> Colors.Secondary
        ActionTone.PRIMARY -> Color.White
        ActionTone.SECONDARY -> Colors.Ink
    }
    val interaction = remember { MutableInteractionSource() }
    val focused by interaction.collectIsFocusedAsState()
    val hovered by interaction.collectIsHoveredAsState()
    val pressed by interaction.collectIsPressedAsState()
    val highlighted = fileActionHighlighted(enabled, focused, hovered)
    val fill = when {
        !enabled || pressed && !primary -> Colors.Well
        primary -> Colors.PrimaryGlass
        else -> Colors.Glass
    }
    val edge = when {
        highlighted -> Brush.linearGradient(listOf(Colors.Accent, Colors.Accent))
        enabled && primary -> Colors.PrimaryEdge
        else -> Colors.GlassEdge
    }
    Row(
        modifier.heightIn(min = GazeDropTokens.MinHitTarget)
            .glassSurface(shape, fill, edge, lift = if (enabled && !pressed) 2.dp else 0.dp)
            .clickable(interactionSource = interaction, indication = LocalIndication.current,
                enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 18.dp, vertical = 10.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally),
    ) {
        if (icon != null) Glyph(icon, 18.dp, ink)
        // T23: button labels stay on one line and ellipsize instead of wrapping
        // into an uneven second line in narrow windows or at large font scale.
        Text(text = label, color = ink, fontSize = 16.sp, fontWeight = FontWeight.Medium,
            maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

@Composable
internal fun DetailText(text: String, color: Color = Colors.Secondary) {
    Text(text = text, color = color, fontSize = 17.sp)
}

@Composable
internal fun SectionTitle(text: String) {
    Text(text = text, color = Colors.Ink, fontSize = 22.sp, fontWeight = FontWeight.SemiBold)
}

@Composable
internal fun IncomingRequest(
    item: InboxItem,
    locale: AppLocale,
    busy: Boolean,
    onSave: () -> Unit,
    onReject: () -> Unit,
) {
    val file = item.transfer
    val sender = item.sender.displayName.ifBlank { locale.text("附近设备", "Nearby device") }
    val name = if (item.kind == "text_excerpt") locale.text("文字摘录", "Text excerpt")
        else file?.filename ?: item.capsule?.repoName?.takeIf { it.isNotBlank() }
        ?: locale.text("上下文文件", "Context file")
    val shape = RoundedCornerShape(GazeDropTokens.InnerRadius)
    Column(
        Modifier.fillMaxWidth().glassSurface(shape, lift = 4.dp).padding(22.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        DetailText(locale.text("来自 $sender", "From $sender"))
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            FileGlyph(name, file?.mimeType ?: "application/json")
            Column(verticalArrangement = Arrangement.spacedBy(3.dp)) {
                SectionTitle(name)
                file?.let { DetailText(formatByteSize(it.totalBytes)) }
            }
        }
        if (item.kind == "text_excerpt" && item.capsule != null) ExcerptBody(item.capsule.summary)
        if (item.sigil.isNotBlank()) {
            PairingCode(item.sigil, item.sigilSymbols, item.sigilNames, locale)
        }
        DetailText(locale.text("请先与发送方核对配对码。", "Check the pairing code with the sender."))
        // T27: >=20dp gap and 64dp-min targets keep gaze/pinch from mis-triggering
        // Decline vs Accept; Decline stays the low-emphasis action. T23: at narrow
        // widths the pair stacks full-width so labels never wrap or truncate.
        BoxWithConstraints(Modifier.fillMaxWidth()) {
            val layout = consentButtonLayout(maxWidth.value, LocalDensity.current.fontScale)
            if (layout == ConsentButtonLayout.EQUAL_ROW) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(GazeDropTokens.ActionSpacing)) {
                    FileAction(locale.text("拒绝", "Decline"), onReject, enabled = !busy,
                        modifier = Modifier.weight(1f))
                    FileAction(locale.text("接受并保存", "Accept and save"), onSave,
                        primary = true, enabled = !busy && item.sigil.isNotBlank(), icon = R.drawable.gd_check_circle,
                        modifier = Modifier.weight(1f))
                }
            } else {
                Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(GazeDropTokens.ActionSpacing)) {
                    FileAction(locale.text("拒绝", "Decline"), onReject, enabled = !busy,
                        modifier = Modifier.fillMaxWidth())
                    FileAction(locale.text("接受并保存", "Accept and save"), onSave,
                        primary = true, enabled = !busy && item.sigil.isNotBlank(), icon = R.drawable.gd_check_circle,
                        modifier = Modifier.fillMaxWidth())
                }
            }
        }
    }
}

@Composable
internal fun PairingCode(code: String, symbols: List<String>, names: List<String>, locale: AppLocale) {
    // T16: deterministic vector tiles replace system-font glyph rendering so
    // the four symbols are identical across headsets and the Web companion
    // (T17). The semantics node still exposes the ordered localized names.
    val tiles = PairingSymbolTiles.resolve(names, symbols)
    Row(Modifier.clearAndSetSemantics(pairingCodeSemantics(code, symbols, names, locale)),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
        DetailText(locale.text("配对码", "Pairing code"))
        if (tiles != null) {
            PairingSymbolTileRow(tiles)
        } else {
            Text(text = code, color = Colors.Ink, fontSize = 24.sp, fontWeight = FontWeight.SemiBold)
        }
    }
}

internal fun pairingCodeSemantics(
    code: String, symbols: List<String>, names: List<String>, locale: AppLocale,
): SemanticsPropertyReceiver.() -> Unit = {
    contentDescription = PairingSymbols.spoken(code, symbols, names, locale)
}

internal fun formatByteSize(bytes: Long): String {
    if (bytes < 1024L) return "$bytes B"
    val kb = bytes / 1024.0
    if (kb < 1024) return String.format(Locale.US, "%.1f KB", kb)
    val mb = kb / 1024
    if (mb < 1024) return String.format(Locale.US, "%.1f MB", mb)
    return String.format(Locale.US, "%.1f GB", mb / 1024)
}
