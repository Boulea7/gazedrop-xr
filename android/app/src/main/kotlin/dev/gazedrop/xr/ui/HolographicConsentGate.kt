package dev.gazedrop.xr.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.pico.spatial.ui.design.Text
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.model.InboxItem
import dev.gazedrop.xr.ui.theme.GazeDropPalette as Colors
import dev.gazedrop.xr.ui.theme.GazeDropTokens
import java.util.Locale

internal fun AppLocale.text(zh: String, en: String) = if (this == AppLocale.ZH_CN) zh else en

@Composable
internal fun FileAction(
    label: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    primary: Boolean = false,
    enabled: Boolean = true,
) {
    val shape = RoundedCornerShape(28.dp)
    val ink = when {
        !enabled -> Colors.Secondary
        primary -> Color.White
        else -> Colors.Ink
    }
    val surface = when {
        !enabled -> Colors.Inset
        primary -> Colors.Ink
        else -> Colors.Paper
    }
    Box(
        modifier = modifier.heightIn(min = GazeDropTokens.MinHitTarget).clip(shape)
            .background(surface).border(1.dp, if (enabled && primary) Colors.Ink else Colors.Line, shape)
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 18.dp, vertical = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(text = label, color = ink, fontSize = 16.sp, fontWeight = FontWeight.Medium,
            maxLines = 2, overflow = TextOverflow.Ellipsis)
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
    val name = file?.filename ?: item.capsule?.repoName?.takeIf { it.isNotBlank() }
        ?: locale.text("上下文文件", "Context file")
    val shape = RoundedCornerShape(GazeDropTokens.InnerRadius)
    Column(
        Modifier.fillMaxWidth().clip(shape).background(Colors.Paper).border(1.dp, Colors.Line, shape).padding(20.dp),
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
        if (item.sigil.isNotBlank()) {
            PairingCode(item.sigil, locale)
        }
        DetailText(locale.text("请先与发送方核对配对码。", "Check the pairing code with the sender."))
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            FileAction(locale.text("拒绝", "Decline"), onReject, enabled = !busy)
            FileAction(locale.text("接受并保存", "Accept and save"), onSave,
                primary = true, enabled = !busy && item.sigil.isNotBlank())
        }
    }
}

@Composable
internal fun PairingCode(code: String, locale: AppLocale) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
        DetailText(locale.text("配对码", "Pairing code"))
        Text(text = code, color = Colors.Ink, fontSize = 24.sp, fontWeight = FontWeight.SemiBold)
    }
}

internal fun formatByteSize(bytes: Long): String {
    if (bytes < 1024L) return "$bytes B"
    val kb = bytes / 1024.0
    if (kb < 1024) return String.format(Locale.US, "%.1f KB", kb)
    val mb = kb / 1024
    if (mb < 1024) return String.format(Locale.US, "%.1f MB", mb)
    return String.format(Locale.US, "%.1f GB", mb / 1024)
}
