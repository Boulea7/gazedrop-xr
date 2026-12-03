package dev.gazedrop.xr.ui

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.produceState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.pico.spatial.ui.design.Text
import dev.gazedrop.xr.R
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.model.GazeDropUiState
import dev.gazedrop.xr.model.PickedLocalFile
import dev.gazedrop.xr.platform.loadPickedPreview
import dev.gazedrop.xr.ui.theme.GazeDropPalette as Colors

@Composable
internal fun Glyph(id: Int, size: Dp = 24.dp, tint: Color = Colors.Ink, description: String? = null) {
    Image(painter = painterResource(id), contentDescription = description,
        modifier = Modifier.size(size), colorFilter = ColorFilter.tint(tint))
}

@Composable
internal fun FileGlyph(name: String, mime: String, size: Dp = 48.dp) {
    val extension = name.substringAfterLast('.', "").lowercase()
    val (id, tint) = when {
        mime.startsWith("image/") -> R.drawable.gd_image to Color(0xFF406762)
        mime.startsWith("video/") -> R.drawable.gd_film to Color(0xFF665580)
        mime.startsWith("audio/") -> R.drawable.gd_music to Color(0xFF775277)
        extension in setOf("zip", "gz", "tar", "rar", "7z") -> R.drawable.gd_archive to Color(0xFF7A5A3D)
        extension in setOf("json", "kt", "swift", "py", "js", "ts", "html") -> R.drawable.gd_code to Colors.Accent
        mime.startsWith("text/") || extension in setOf("pdf", "doc", "docx", "md") -> R.drawable.gd_file_text to Color(0xFF4D6584)
        else -> R.drawable.gd_file to Colors.Secondary
    }
    Box(Modifier.size(size).clip(RoundedCornerShape(12.dp)).background(tint.copy(alpha = .085f)),
        contentAlignment = Alignment.Center) { Glyph(id, size * .50f, tint) }
}

@Composable
internal fun FileSelection(
    file: PickedLocalFile?,
    locale: AppLocale,
    enabled: Boolean,
    choose: () -> Unit,
) {
    val shape = RoundedCornerShape(18.dp)
    if (file == null) {
        Column(Modifier.fillMaxWidth().heightIn(min = 168.dp).clip(shape)
            .background(Colors.Inset).border(1.dp, Colors.Line, shape)
            .clickable(enabled = enabled, role = Role.Button, onClick = choose).padding(20.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally) {
            Box(Modifier.size(52.dp).clip(RoundedCornerShape(15.dp)).background(Colors.Paper),
                contentAlignment = Alignment.Center) {
                Glyph(R.drawable.gd_upload_cloud, 30.dp, Colors.Accent)
            }
            Text(locale.text("选择文件", "Choose a file"), color = Colors.Ink, fontSize = 21.sp, fontWeight = FontWeight.SemiBold)
            DetailText(locale.text("照片、文档或工作区文件", "Photos, documents or context files"))
        }
        return
    }
    Column(Modifier.fillMaxWidth().clip(shape).border(1.dp, Colors.Line, shape)) {
        if (file.mimeType.startsWith("image/")) key(file.uri) {
            val context = LocalContext.current
            val preview by produceState<android.graphics.Bitmap?>(null, file.uri) {
                value = loadPickedPreview(context, file, 800)
            }
            preview?.let {
                Box(Modifier.fillMaxWidth().height(148.dp).background(Colors.Inset), contentAlignment = Alignment.Center) {
                    Image(bitmap = it.asImageBitmap(), contentDescription = locale.text("所选图片预览", "Selected image preview"),
                        modifier = Modifier.fillMaxWidth().height(148.dp).padding(6.dp), contentScale = ContentScale.Fit)
                }
            }
        }
        Row(Modifier.fillMaxWidth().padding(14.dp), verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            FileGlyph(file.displayName, file.mimeType)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Text(file.displayName, color = Colors.Ink, fontSize = 18.sp, fontWeight = FontWeight.Medium,
                    maxLines = 2, overflow = TextOverflow.Ellipsis)
                val ext = file.displayName.substringAfterLast('.', "").uppercase().take(14)
                val metadata = listOfNotNull(ext.takeIf { it.isNotEmpty() },
                    file.sizeBytes.takeIf { it >= 0 }?.let(::formatByteSize)).joinToString(" · ")
                if (metadata.isNotEmpty()) DetailText(metadata)
            }
            FileAction(locale.text("更换", "Change"), choose, enabled = enabled)
        }
    }
}

@Composable
internal fun DeliveryProgress(state: GazeDropUiState) {
    val arc = state.beamArc
    if (!arc.active && !arc.verifiedReceipt) return
    val locale = state.locale
    val record = state.transfers.firstOrNull { it.direction == "send" && it.peerId == arc.targetPeerId && it.filename == arc.payloadLabel }
    val decided = record?.status in setOf("saved", "completed", "rejected")
    val percentage = (arc.progress * 100).toInt().coerceIn(0, 100)
    val steps = listOf(
        locale.text("配对", "Paired") to true,
        locale.text("发送", "Upload") to arc.verifiedReceipt,
        locale.text("送达", "Delivered") to arc.verifiedReceipt,
        locale.text("接收", "Decision") to decided,
    )
    Column(Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(Colors.Inset).padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
            Text(arc.payloadLabel, color = Colors.Ink, fontSize = 17.sp, fontWeight = FontWeight.Medium,
                maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
            if (arc.active && arc.totalBytes > 0) DetailText("$percentage%")
        }
        if (arc.active) {
            Box(Modifier.fillMaxWidth().height(5.dp).clip(CircleShape).background(Colors.Line)) {
                if (percentage > 0) Box(Modifier.fillMaxWidth(percentage / 100f).height(5.dp).background(Colors.Accent))
            }
        }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            steps.forEachIndexed { index, (label, done) ->
                val declined = index == 3 && record?.status == "rejected"
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(4.dp)) {
                    if (done && !declined) Glyph(R.drawable.gd_check_circle, 17.dp, Colors.Accent)
                    else Glyph(R.drawable.gd_clock, 17.dp, if (declined) Colors.Error else Colors.Secondary)
                    Text(label, color = if (declined) Colors.Error else Colors.Secondary, fontSize = 14.sp)
                }
            }
        }
        DetailText(when {
            arc.active && arc.totalBytes == 0L -> locale.text("正在准备文件…", "Preparing file…")
            arc.active -> locale.text("发送给 ${arc.targetPeerName}", "Sending to ${arc.targetPeerName}")
            record?.status == "rejected" -> locale.text("对方已拒绝，文件未保存。", "The recipient declined the file.")
            decided -> locale.text("对方已保存文件。", "The recipient saved the file.")
            else -> locale.text("文件已送达，等待接收方决定。", "Delivered. Waiting for the recipient.")
        })
    }
}
