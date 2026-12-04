package dev.gazedrop.xr.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.state.GazeDropController
import dev.gazedrop.xr.state.SavedExcerptEntry
import java.text.DateFormat
import java.util.Date
import java.util.Locale
import kotlinx.coroutines.CancellationException

@Composable
internal fun SavedExcerpts(controller: GazeDropController, locale: AppLocale, close: () -> Unit) {
    var entries by remember { mutableStateOf(emptyList<SavedExcerptEntry>()) }
    var next by remember { mutableStateOf<SavedExcerptEntry?>(null) }
    var request by remember { mutableStateOf(0) }
    var loading by remember { mutableStateOf(true) }
    var failed by remember { mutableStateOf(false) }
    var selected by remember { mutableStateOf<String?>(null) }
    val date = remember(locale) {
        DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT,
            if (locale == AppLocale.ZH_CN) Locale.SIMPLIFIED_CHINESE else Locale.ENGLISH)
    }
    LaunchedEffect(request) {
        loading = true
        failed = false
        try {
            val page = controller.savedExcerpts(next)
            entries = (entries + page.entries).distinctBy { it.id }
            next = page.next
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            failed = true
        } finally {
            loading = false
        }
    }
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween) {
        SectionTitle(locale.text("已存摘录", "Saved excerpts"))
        FileAction(locale.text("返回收件箱", "Back to inbox"), close)
    }
    // T30: each excerpt is a standard list row with a chevron and an inline
    // expand area; only the open row composes its body and loads its text.
    for (entry in entries) key(entry.id) {
        val expanded = selected == entry.id
        val meta = date.format(Date(entry.modifiedAt)) + "  ·  " + formatByteSize(entry.size.toLong())
        SavedExcerptRow(
            entry = entry,
            meta = meta,
            expanded = expanded,
            locale = locale,
            onToggle = { selected = toggleSavedExcerptSelection(selected, entry.id) },
        ) {
            var text by remember(entry.id) { mutableStateOf<String?>(null) }
            var read by remember(entry.id) { mutableStateOf(false) }
            LaunchedEffect(entry.id) {
                text = controller.savedExcerptText(entry.id)
                read = true
            }
            text?.let { full ->
                ExcerptBody(full)
                CopyExcerptButton(full, locale)
            } ?: if (read) DetailText(locale.text("此摘录无法读取。", "This excerpt could not be read.")) else Unit
        }
    }
    when {
        loading -> DetailText(locale.text("正在读取…", "Loading…"))
        failed -> FileAction(locale.text("重新读取", "Try again"), { request++ })
        next != null -> FileAction(locale.text("查看更多", "Show more"), { request++ })
        entries.isEmpty() -> DetailText(locale.text("你接受并保存的文字摘录会显示在这里。", "Text excerpts you accept and save appear here."))
    }
}
