package dev.gazedrop.xr.ui

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.progressSemantics
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.pico.spatial.ui.design.Text
import dev.gazedrop.xr.R
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.model.DeliveryFailure
import dev.gazedrop.xr.model.DeliveryPhase
import dev.gazedrop.xr.model.IncomingFileProgress
import dev.gazedrop.xr.model.OutgoingDelivery
import dev.gazedrop.xr.model.PickedLocalFile
import dev.gazedrop.xr.model.ReceiptEnd
import dev.gazedrop.xr.platform.loadPickedPreview
import dev.gazedrop.xr.ui.theme.GazeDropPalette as Colors
import dev.gazedrop.xr.ui.theme.GazeColorTokens
import dev.gazedrop.xr.ui.theme.GazeDropTokens
import dev.gazedrop.xr.ui.theme.glassSurface

private val ReceiptEdge = Brush.linearGradient(
    0f to Color.White, .34f to Color.White.copy(alpha = .85f), .74f to Color.Transparent, 1f to Color.Transparent,
)

internal fun DeliveryPhase.title(locale: AppLocale) = when (this) {
    DeliveryPhase.PREPARING -> locale.text("正在准备文件", "Preparing file")
    DeliveryPhase.TRANSFERRING -> locale.text("正在发送", "Sending")
    DeliveryPhase.VERIFYING -> locale.text("正在确认送达", "Confirming delivery")
    DeliveryPhase.AWAITING_DECISION -> locale.text("等待对方决定", "Awaiting recipient")
    DeliveryPhase.RECEIPT_UNAVAILABLE -> locale.text("回执暂不可用", "Receipt unavailable")
    DeliveryPhase.DELIVERED -> locale.text("保存结果未知", "Save status unknown")
    DeliveryPhase.SAVED -> locale.text("对方已保存", "Saved by recipient")
    DeliveryPhase.DECLINED -> locale.text("对方已拒绝", "Declined by recipient")
    DeliveryPhase.FAILED -> locale.text("未能确认送达", "Delivery unconfirmed")
    DeliveryPhase.UNKNOWN -> locale.text("送达状态未知", "Delivery unknown")
}

internal fun OutgoingDelivery.cardTitle(locale: AppLocale): String = when (failure.takeIf { phase == DeliveryPhase.FAILED }) {
    DeliveryFailure.FILE_UNREADABLE -> locale.text("无法读取所选文件", "File could not be read")
    DeliveryFailure.FILE_TOO_LARGE -> locale.text("文件超过大小上限", "File is too large")
    DeliveryFailure.PAIRING_EXPIRED -> locale.text("需要重新配对", "Pairing expired")
    DeliveryFailure.EXCERPT_UNSUPPORTED -> locale.text("此接收端不支持摘录", "This device does not support text excerpts")
    else -> if ((awaitsDecision || phase == DeliveryPhase.DELIVERED) && !deliveryAcknowledged)
        DeliveryPhase.UNKNOWN.title(locale) else phase.title(locale)
}

internal fun OutgoingDelivery.statusTitle(locale: AppLocale): String {
    val current = cardTitle(locale)
    return if (deliveryAcknowledged && (awaitsDecision || phase == DeliveryPhase.DELIVERED))
        locale.text("已送达，$current", "Delivered · $current") else current
}

internal fun OutgoingDelivery.decisionNote(locale: AppLocale): String? {
    if (phase == DeliveryPhase.UNKNOWN || (awaitsDecision || phase == DeliveryPhase.DELIVERED) && !deliveryAcknowledged)
        return locale.text("缺少可核对的送达回执，请在原接收设备查看。", "Check the original receiving device for delivery.")
    return when (phase) {
        DeliveryPhase.AWAITING_DECISION ->
            locale.text("接收方可在收件箱保存或拒绝。", "The recipient can save or decline it in their inbox.")
        DeliveryPhase.RECEIPT_UNAVAILABLE ->
            locale.text("将用原配对继续查询，你也可以立即重查。", "GazeDrop will check again. You can also check now.")
        DeliveryPhase.DELIVERED -> when (receiptEnd) {
            ReceiptEnd.PAIRING_EXPIRED -> locale.text("原配对已到期，请在原接收设备的收件箱核实。", "Pairing expired. Check the original receiver’s inbox.")
            ReceiptEnd.RECEIVER_CLOSED -> locale.text("接收端已关闭回执查询，请在原接收设备的收件箱核实。", "The receiver closed this receipt. Check its inbox.")
            null -> locale.text("可在原接收设备的收件箱核实。", "Check the original receiver’s inbox to confirm.")
        }
        else -> null
    }
}

private fun OutgoingDelivery.receiptNote(locale: AppLocale): String? = when (phase) {
    DeliveryPhase.PREPARING -> locale.text("正在读取文件并计算校验值。", "Reading the file and calculating its checksum.")
    DeliveryPhase.TRANSFERRING -> if (isExcerpt) locale.text("正在发送预览中的文字。", "Sending the reviewed text.")
        else locale.text("正在传送文件数据。", "Transferring file data.")
    DeliveryPhase.VERIFYING -> locale.text("文件已发出，正在等待接收设备校验。", "The file was sent. Waiting for the receiving device to verify it.")
    DeliveryPhase.AWAITING_DECISION, DeliveryPhase.RECEIPT_UNAVAILABLE, DeliveryPhase.DELIVERED, DeliveryPhase.UNKNOWN -> decisionNote(locale)
    DeliveryPhase.SAVED, DeliveryPhase.DECLINED -> null
    DeliveryPhase.FAILED -> when (failure) {
        DeliveryFailure.FILE_UNREADABLE -> locale.text("请在文件选择器中重新选择一份可读取的文件。", "Choose a readable file in the file picker.")
        DeliveryFailure.FILE_TOO_LARGE -> locale.text("单个文件最大为 2 GiB。请选择较小的文件。", "Choose a file of 2 GiB or less.")
        DeliveryFailure.PAIRING_EXPIRED -> locale.text("再次核对接收设备的配对码即可发送。", "Verify the recipient’s pairing code again to send.")
        DeliveryFailure.EXCERPT_UNSUPPORTED -> locale.text("草稿已保留，可以选择另一台接收设备。", "Your draft is available. You can choose another recipient.")
        else -> locale.text("请先查看对方的收件箱，再决定是否重试。", "Check the receiving inbox before retrying.")
    }
}

@Composable
internal fun TransferReceiptCard(
    progress: OutgoingDelivery,
    locale: AppLocale,
    modifier: Modifier = Modifier,
    selectedPreview: PickedLocalFile? = null,
    verified: Boolean = false,
    onCheckReceipt: (() -> Unit)? = null,
    onRetrySend: (() -> Unit)? = null,
    onCancelUpload: (() -> Unit)? = null,
) {
    val uploading = progress.phase == DeliveryPhase.TRANSFERRING
    val written = progress.bytesSent?.takeIf { uploading && it >= 0 }
    val meter = receiptMeterPolicy(progress)
    val fraction = if (meter.kind == ReceiptMeterKind.DETERMINATE) meter.fraction.toDouble() else null
    val peer = progress.peerName.ifBlank { locale.text("接收设备", "Receiving device") }
    // T18: phase-driven tone + icon so waiting/declined/unknown never look like
    // a completed green check; the meter is gated by the same policy.
    val statusTone = receiptStatusTone(progress.phase)
    val statusColor = statusTone.color()
    val statusIconRes = receiptStatusIconRes(receiptStatusIconKind(progress.phase))

    Column(modifier.fillMaxWidth().glassSurface(RoundedCornerShape(22.dp), edge = ReceiptEdge, lift = 3.dp)
        .padding(horizontal = 24.dp, vertical = 22.dp), verticalArrangement = Arrangement.spacedBy(22.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(13.dp)) {
            ReceiptFileIcon(progress, selectedPreview)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Text(progress.filename, color = Colors.Ink, fontSize = 19.sp, fontWeight = FontWeight.SemiBold,
                    maxLines = 2, overflow = TextOverflow.Ellipsis)
                Text(locale.text("发给 $peer", "To $peer"), color = Colors.Secondary, fontSize = 16.sp,
                    maxLines = 2, overflow = TextOverflow.Ellipsis)
            }
        }
        Column(Modifier.heightIn(min = 72.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                if (statusIconRes != 0) {
                    Glyph(statusIconRes, 25.dp, statusColor)
                }
                Text(progress.cardTitle(locale), modifier = Modifier.weight(1f).semantics { liveRegion = LiveRegionMode.Polite },
                    color = statusColor, fontSize = 27.sp, fontWeight = FontWeight.SemiBold)
                if (fraction != null) {
                    Text("${(fraction * 100).toInt()}%", color = Colors.Accent, fontSize = 22.sp, fontWeight = FontWeight.Medium)
                }
            }
            if (meter.kind == ReceiptMeterKind.DETERMINATE) TransferMeter(meter.fraction)
            if (written != null) {
                val amount = if (progress.totalBytes != null) "${formatByteSize(written)} / ${formatByteSize(progress.totalBytes)}"
                    else locale.text("已发送 ${formatByteSize(written)}", "${formatByteSize(written)} sent")
                val speed = progress.speedBytesPerSecond?.takeIf { it.isFinite() && it >= 1.0 }
                DetailText(if (speed == null) amount else "$amount  ·  ${formatByteSize(speed.toLong())}/s")
            } else {
                val detail = progress.receiptNote(locale) ?: progress.totalBytes?.let {
                    locale.text("文件大小 ${formatByteSize(it)}", "File size ${formatByteSize(it)}")
                }
                if (detail != null) DetailText(detail)
            }
        }
        ReceiptCardActionRow(progress, locale, verified, onCheckReceipt, onRetrySend)
        // T38: while the upload is active the card offers the stop action;
        // the controller seam (B T37 cancelActiveTransfer) aborts the call and
        // parks the delivery in a retryable cancelled state that T20's retry
        // button then picks up.
        if (receiptCancelAvailable(progress) && onCancelUpload != null) {
            FileAction(
                label = locale.text("取消发送", "Cancel send"),
                onClick = onCancelUpload,
                icon = R.drawable.gd_x,
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}

/** Actions rendered inside the receipt card itself (T20), not in the outer action FlowRow. */
internal enum class ReceiptCardAction { CHECK_RECEIPT, RETRY_SEND }

internal fun receiptCardActions(progress: OutgoingDelivery, verified: Boolean): Set<ReceiptCardAction> = buildSet {
    if (progress.canCheckReceipt || progress.isCheckingReceipt) add(ReceiptCardAction.CHECK_RECEIPT)
    if (progress.canRetry && verified && progress.failure != DeliveryFailure.FILE_TOO_LARGE) {
        add(ReceiptCardAction.RETRY_SEND)
    }
}

@Composable
private fun ReceiptCardActionRow(
    progress: OutgoingDelivery,
    locale: AppLocale,
    verified: Boolean,
    onCheckReceipt: (() -> Unit)?,
    onRetrySend: (() -> Unit)?,
) {
    val actions = receiptCardActions(progress, verified)
    val showCheck = ReceiptCardAction.CHECK_RECEIPT in actions && onCheckReceipt != null
    val showRetry = ReceiptCardAction.RETRY_SEND in actions && onRetrySend != null
    if (!showCheck && !showRetry) return
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(GazeDropTokens.ActionSpacing)) {
        if (showCheck) {
            val checking = progress.isCheckingReceipt
            FileAction(
                label = if (checking) locale.text("正在查询…", "Checking…")
                else locale.text("查询回执", "Check receipt"),
                onClick = onCheckReceipt!!,
                enabled = !checking,
                icon = R.drawable.gd_refresh_cw,
                modifier = Modifier.weight(1f),
            )
        }
        if (showRetry) {
            FileAction(
                label = locale.text("重试发送", "Retry sending"),
                onClick = onRetrySend!!,
                primary = true,
                icon = R.drawable.gd_upload_cloud,
                modifier = Modifier.weight(1f),
            )
        }
    }
}

private fun transferFraction(bytes: Long?, total: Long?): Double? =
    if (bytes != null && bytes >= 0 && total != null && total > 0) (bytes.toDouble() / total).coerceIn(0.0, 1.0)
    else null

@Composable
private fun TransferMeter(fraction: Float) {
    val track = RoundedCornerShape(5.dp)
    Box(Modifier.fillMaxWidth().height(7.dp).clip(track).background(Colors.MeterTrack).progressSemantics(fraction)) {
        if (fraction > 0f) Box(Modifier.fillMaxWidth(fraction).height(7.dp).clip(track)
            .background(Brush.verticalGradient(listOf(GazeColorTokens.ProgressStart, Colors.Accent))))
    }
}

@Composable
internal fun IncomingTransferCard(progress: IncomingFileProgress, locale: AppLocale) {
    val verifying = progress.bytesReceived == progress.totalBytes
    val peer = progress.peerName.ifBlank { locale.text("附近设备", "Nearby device") }
    Column(Modifier.fillMaxWidth().glassSurface(RoundedCornerShape(22.dp), edge = ReceiptEdge, lift = 2.dp).padding(22.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            FileGlyph(progress.filename, progress.mimeType)
            Column(Modifier.weight(1f)) {
                Text(progress.filename, color = Colors.Ink, fontSize = 19.sp, fontWeight = FontWeight.SemiBold,
                    maxLines = 2, overflow = TextOverflow.Ellipsis)
                DetailText(locale.text("来自 $peer", "From $peer"))
            }
        }
        val title = if (verifying) locale.text("正在校验文件", "Verifying file") else locale.text("正在接收", "Receiving")
        Text(title, color = Colors.Ink, fontSize = 24.sp, fontWeight = FontWeight.SemiBold,
            modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite })
        if (verifying) {
            DetailText(locale.text("校验完成后，你可以选择保存或拒绝。", "After verification you can save or decline the file."))
        } else {
            transferFraction(progress.bytesReceived, progress.totalBytes)?.let { TransferMeter(it.toFloat()) }
            DetailText("${formatByteSize(progress.bytesReceived)} / ${formatByteSize(progress.totalBytes)}")
        }
    }
}

@Composable
private fun ReceiptFileIcon(progress: OutgoingDelivery, selectedPreview: PickedLocalFile?) {
    if (selectedPreview != null && selectedPreview.mimeType.startsWith("image/")) {
        val context = LocalContext.current
        val bitmap by produceState<android.graphics.Bitmap?>(null, selectedPreview.uri) {
            value = loadPickedPreview(context, selectedPreview, 160)
        }
        bitmap?.let {
            Image(bitmap = it.asImageBitmap(), contentDescription = null,
                modifier = Modifier.size(54.dp).clip(RoundedCornerShape(12.dp)).background(Colors.Inset),
                contentScale = ContentScale.Fit)
            return
        }
    }
    FileGlyph(progress.filename, progress.mimeType, size = 54.dp)
}
