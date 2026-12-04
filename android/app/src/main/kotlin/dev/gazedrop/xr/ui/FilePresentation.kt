package dev.gazedrop.xr.ui

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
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
import dev.gazedrop.xr.model.PickedLocalFile
import dev.gazedrop.xr.platform.loadPickedPreview
import dev.gazedrop.xr.ui.theme.GazeDropPalette as Colors
import dev.gazedrop.xr.ui.theme.glassSurface

@Composable
internal fun Glyph(
    id: Int,
    size: Dp = 24.dp,
    tint: Color = Colors.Ink,
    description: String? = null,
    modifier: Modifier = Modifier,
) {
    Image(painter = painterResource(id), contentDescription = description,
        modifier = modifier.size(size), colorFilter = ColorFilter.tint(tint))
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
        Column(Modifier.fillMaxWidth().heightIn(min = 168.dp).glassSurface(shape, Colors.Well)
            .clickable(enabled = enabled, role = Role.Button, onClick = choose).padding(20.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp, Alignment.CenterVertically),
            horizontalAlignment = Alignment.CenterHorizontally) {
            Box(Modifier.size(52.dp).glassSurface(RoundedCornerShape(15.dp), lift = 2.dp),
                contentAlignment = Alignment.Center) {
                Glyph(R.drawable.gd_upload_cloud, 30.dp, Colors.Accent)
            }
            Text(locale.text("选择文件", "Choose a file"), color = Colors.Ink, fontSize = 21.sp, fontWeight = FontWeight.SemiBold)
            DetailText(locale.text("照片、文档或工作区文件", "Photos, documents or context files"))
        }
        return
    }
    Column(Modifier.fillMaxWidth().glassSurface(shape, lift = 3.dp).padding(8.dp)) {
        if (file.mimeType.startsWith("image/")) key(file.uri) {
            val context = LocalContext.current
            val preview by produceState<android.graphics.Bitmap?>(null, file.uri) {
                value = loadPickedPreview(context, file, 800)
            }
            preview?.let {
                Box(Modifier.fillMaxWidth().height(158.dp).clip(RoundedCornerShape(12.dp)).background(Colors.Well), contentAlignment = Alignment.Center) {
                    Image(bitmap = it.asImageBitmap(), contentDescription = locale.text("所选图片预览", "Selected image preview"),
                        modifier = Modifier.fillMaxWidth().height(158.dp).padding(5.dp), contentScale = ContentScale.Fit)
                }
            }
        }
        Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 10.dp), verticalAlignment = Alignment.CenterVertically,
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
            FileAction(locale.text("更换", "Change"), choose, enabled = enabled, icon = R.drawable.gd_refresh_cw)
        }
    }
}
