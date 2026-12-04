package dev.gazedrop.xr.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.pico.spatial.ui.design.Text
import dev.gazedrop.xr.R
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.state.SavedExcerptEntry
import dev.gazedrop.xr.ui.theme.GazeDropPalette as Colors
import dev.gazedrop.xr.ui.theme.glassSurface

/** T30: toggling the same row collapses it; selecting another switches the open row. */
internal fun toggleSavedExcerptSelection(selectedId: String?, entryId: String): String? =
    if (selectedId == entryId) null else entryId

/** The chevron points down when collapsed and rotates 180° when expanded. */
internal fun savedExcerptChevronRotation(expanded: Boolean): Float = if (expanded) 180f else 0f

internal fun savedExcerptExpandedStateDescription(expanded: Boolean, locale: AppLocale): String =
    if (expanded) locale.text("已展开摘录内容", "Excerpt content expanded")
    else locale.text("已折叠摘录内容", "Excerpt content collapsed")

/**
 * T30: a standard list row for a saved excerpt — type glyph, title, metadata
 * and a rotating chevron — with the expandable body rendered below by the
 * caller. The whole row is one button with an expanded/collapsed state
 * description for accessibility.
 */
@Composable
internal fun SavedExcerptRow(
    entry: SavedExcerptEntry,
    meta: String,
    expanded: Boolean,
    locale: AppLocale,
    onToggle: () -> Unit,
    expandedContent: @Composable () -> Unit,
) {
    Column(
        Modifier.fillMaxWidth()
            .glassSurface(RoundedCornerShape(16.dp), lift = 1.dp),
        verticalArrangement = Arrangement.spacedBy(0.dp),
    ) {
        Row(
            Modifier.fillMaxWidth()
                .heightIn(min = 64.dp)
                .clickable(role = Role.Button, onClick = onToggle)
                .semantics { stateDescription = savedExcerptExpandedStateDescription(expanded, locale) }
                .padding(horizontal = 16.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Box(
                Modifier.size(40.dp).clip(RoundedCornerShape(10.dp)).background(Colors.Inset),
                contentAlignment = Alignment.Center,
            ) {
                Glyph(R.drawable.gd_file_text, 20.dp, Colors.Secondary)
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(
                    entry.title.ifBlank { locale.text("文字摘录", "Text excerpt") },
                    color = Colors.Ink,
                    fontSize = 17.sp,
                    fontWeight = FontWeight.Medium,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
                Text(meta, color = Colors.Secondary, fontSize = 14.sp, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
            Glyph(
                R.drawable.gd_chevron_down,
                20.dp,
                Colors.Secondary,
                modifier = Modifier.rotate(savedExcerptChevronRotation(expanded)),
            )
        }
        if (expanded) {
            Column(
                Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, bottom = 16.dp),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                expandedContent()
            }
        }
    }
}
