package dev.gazedrop.xr.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.pico.spatial.ui.design.Text
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.ui.theme.GazeDropPalette as Colors

/**
 * T30: the unified circular inbox count badge. Counts above 99 collapse to
 * "99+" so the badge never grows into the tab label; the accessible
 * description carries the exact count and is localized.
 */
internal fun inboxCountBadgeLabel(count: Int): String = when {
    count <= 0 -> ""
    count > 99 -> "99+"
    else -> count.toString()
}

internal fun inboxCountDescription(count: Int, locale: AppLocale): String {
    val noun = if (count == 1)
        locale.text("个待处理接收请求", "pending incoming request")
    else
        locale.text("个待处理接收请求", "pending incoming requests")
    return "$count $noun"
}

@Composable
internal fun CountBadge(
    count: Int,
    locale: AppLocale,
    modifier: Modifier = Modifier,
) {
    if (count <= 0) return
    Box(
        modifier = modifier
            .heightIn(min = 20.dp)
            .clip(CircleShape)
            .background(Colors.CountBg)
            .clearAndSetSemantics { contentDescription = inboxCountDescription(count, locale) }
            .padding(horizontal = 6.dp, vertical = 1.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = inboxCountBadgeLabel(count),
            color = Colors.CountInk,
            fontSize = 12.sp,
            fontWeight = FontWeight.SemiBold,
            maxLines = 1,
        )
    }
}
