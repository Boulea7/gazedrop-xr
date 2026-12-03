package dev.gazedrop.xr.ui

import android.content.ClipData
import android.content.ClipboardManager
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.model.ExcerptDraft
import dev.gazedrop.xr.model.ExcerptPreview
import dev.gazedrop.xr.ui.theme.GazeDropPalette as Colors
import dev.gazedrop.xr.ui.theme.glassSurface

@Composable
internal fun ExcerptBody(text: String) {
    Box(Modifier.fillMaxWidth().clip(RoundedCornerShape(12.dp)).background(Colors.Inset)
        .heightIn(max = 224.dp).verticalScroll(rememberScrollState()).padding(16.dp)) {
        DetailText(text, Colors.Ink)
    }
}

@Composable
internal fun ExcerptComposer(
    locale: AppLocale, draft: ExcerptDraft, receiver: String?, onEdit: (String) -> Unit, onPreview: () -> Unit,
    onSend: (ExcerptPreview) -> Unit,
) {
    val preview = draft.preview
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        if (preview == null) {
            val label = locale.text("摘录正文", "Excerpt text")
            var focused by remember { mutableStateOf(false) }
            SectionTitle(label)
            BasicTextField(value = draft.text, onValueChange = onEdit, maxLines = 8,
                modifier = Modifier.fillMaxWidth().heightIn(min = 118.dp).onFocusChanged { focused = it.isFocused }
                    .glassSurface(RoundedCornerShape(12.dp), Colors.Well,
                        edge = if (focused) Brush.linearGradient(listOf(Colors.Accent, Colors.Accent)) else Colors.GlassEdge)
                    .padding(16.dp).semantics { contentDescription = label },
                textStyle = TextStyle(color = Colors.Ink, fontSize = 18.sp, lineHeight = 26.sp),
                cursorBrush = SolidColor(Colors.Accent), decorationBox = { field ->
                    Box {
                        if (draft.text.isEmpty()) DetailText(locale.text("输入要分享的文字", "Enter the text to share"))
                        field()
                    }
                })
            DetailText(locale.text("最多 4 KB。发送前可核对预览。", "Up to 4 KB. Review the text before sending."))
            FileAction(locale.text("预览摘录", "Preview excerpt"), onPreview, enabled = draft.text.isNotBlank())
        } else {
            SectionTitle(locale.text("发送预览", "Text to send"))
            ExcerptBody(preview.text)
            if (preview.redactions > 0) DetailText(locale.text("已隐藏 ${preview.redactions} 处疑似密钥。",
                "${preview.redactions} possible secrets hidden."))
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                FileAction(locale.text("编辑摘录", "Edit excerpt"), { onEdit(preview.text) })
                if (receiver != null) FileAction(locale.text("发送给 $receiver", "Send to $receiver"), { onSend(preview) }, primary = true)
            }
        }
    }
}

@Composable
internal fun SavedExcerptBody(text: String, locale: AppLocale) {
    var expanded by remember(text) { mutableStateOf(false) }
    DetailText(locale.text("已保存至 GazeDrop 私有收件箱", "Saved in GazeDrop’s private inbox"))
    if (expanded) ExcerptBody(text)
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        FileAction(if (expanded) locale.text("收起摘录", "Hide excerpt") else locale.text("查看摘录", "View excerpt"),
            { expanded = !expanded })
        if (expanded) CopyExcerptButton(text, locale)
    }
}

@Composable
internal fun CopyExcerptButton(text: String, locale: AppLocale) {
    val context = LocalContext.current
    var copyStatus by remember(text) { mutableStateOf<Boolean?>(null) }
    val label = when (copyStatus) {
        true -> locale.text("已复制", "Copied")
        false -> locale.text("重新复制", "Try copying again")
        null -> locale.text("复制文字", "Copy text")
    }
    FileAction(label, {
        copyStatus = runCatching {
            val clipboard = checkNotNull(context.getSystemService(ClipboardManager::class.java))
            clipboard.setPrimaryClip(ClipData.newPlainText(locale.text("GazeDrop 摘录", "GazeDrop excerpt"), text))
        }.isSuccess
    })
}
