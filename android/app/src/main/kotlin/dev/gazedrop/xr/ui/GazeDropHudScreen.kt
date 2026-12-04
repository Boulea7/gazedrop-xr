package dev.gazedrop.xr.ui

import android.os.Bundle
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.border
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.pico.spatial.ui.design.Text
import com.pico.spatial.ui.foundation.material.backgroundMaterial
import com.pico.spatial.ui.platform.Material
import com.pico.spatial.ui.platform.ability.UpperLimbRenderMode
import com.pico.spatial.ui.platform.containers.LocalSpatialNavigator
import com.pico.spatial.ui.platform.containers.StageStyle
import dev.gazedrop.xr.R
import dev.gazedrop.xr.GAZEDROP_SOPHON_STAGE_ID
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.model.DaemonConnectionState
import dev.gazedrop.xr.model.DeliveryFailure
import dev.gazedrop.xr.model.DeliveryPhase
import dev.gazedrop.xr.model.DeviceKind
import dev.gazedrop.xr.model.GazeDropUiState
import dev.gazedrop.xr.model.GazeLockPhase
import dev.gazedrop.xr.model.OutgoingDelivery
import dev.gazedrop.xr.model.RadarPeerPlacement
import dev.gazedrop.xr.state.GazeDropController
import dev.gazedrop.xr.ui.theme.GazeDropPalette as Colors
import dev.gazedrop.xr.ui.theme.GazeDropTokens
import dev.gazedrop.xr.ui.theme.glassSurface
import kotlinx.coroutines.launch
import java.time.Instant

internal enum class SharingTab { SEND, INBOX, HISTORY }

@Composable
fun GazeDropHudScreen(controller: GazeDropController, modifier: Modifier = Modifier) {
    val navigator = LocalSpatialNavigator.current
    val scope = rememberCoroutineScope()
    SharingWindow(controller, modifier, onOpenStage = {
        scope.launch {
            runCatching { navigator.openStage(GAZEDROP_SOPHON_STAGE_ID, StageStyle.Mixed, Bundle(), UpperLimbRenderMode.Default) }
                .onFailure { controller.showStageUnavailable() }
        }
    })
}

@Composable
internal fun SharingWindow(
    controller: GazeDropController,
    modifier: Modifier = Modifier,
    initialTab: SharingTab = SharingTab.SEND,
    onExit: (() -> Unit)? = null,
    onOpenStage: (() -> Unit)? = null,
) {
    val state by controller.state.collectAsState()
    val locale = state.locale
    var tab by rememberSaveable { mutableStateOf(initialTab) }
    var handledShare by rememberSaveable { mutableStateOf(0L) }
    LaunchedEffect(state.systemShareRevision) {
        if (handledShare != state.systemShareRevision) {
            if (state.systemShareRevision != 0L) tab = SharingTab.SEND
            handledShare = state.systemShareRevision
        }
    }
    val count = state.pendingConsentItems.size
    val pairingToReview = state.incomingSessions.any { session -> state.inbox.none { it.sessionId == session.sessionId } &&
        state.incomingProgress.none { it.sessionId == session.sessionId } }
    val labels = mapOf(
        SharingTab.SEND to locale.text("发送", "Send"),
        SharingTab.INBOX to locale.text("收件箱", "Inbox"),
        SharingTab.HISTORY to locale.text("传输记录", "Transfers"),
    )
    val shape = RoundedCornerShape(GazeDropTokens.OuterRadius)
    Column(modifier.fillMaxSize().clip(shape).background(Colors.Paper)) {
        BoxWithConstraints(
            Modifier.fillMaxWidth().backgroundMaterial(true, Material.Thin).background(Colors.ToolbarGlass),
        ) {
            val wide = maxWidth >= 780.dp
            @Composable fun Navigation() {
                Row(Modifier.glassSurface(CircleShape, Colors.Well).padding(4.dp),
                    horizontalArrangement = Arrangement.spacedBy(2.dp)) {
                    SharingTab.entries.forEach { item ->
                        val selected = item == tab
                        val text = labels.getValue(item)
                        val tabSurface = if (selected) Modifier.glassSurface(CircleShape, lift = 2.dp) else Modifier.clip(CircleShape)
                        Box(Modifier.heightIn(min = 56.dp).then(tabSurface)
                            .selectable(selected = selected, role = Role.Tab, onClick = { tab = item }).padding(horizontal = 15.dp),
                            contentAlignment = Alignment.Center) {
                            // T30: inbox count is a circular badge with its own
                            // localized semantics instead of an inline "(n)" suffix.
                            Row(verticalAlignment = Alignment.CenterVertically,
                                horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                                Text(text = text, color = if (selected) Colors.Ink else Colors.Secondary,
                                    fontSize = 16.sp, fontWeight = if (selected) FontWeight.SemiBold else FontWeight.Normal,
                                    maxLines = 1, overflow = TextOverflow.Ellipsis)
                                if (item == SharingTab.INBOX) CountBadge(count, locale)
                            }
                        }
                    }
                }
            }
            @Composable fun Tools() {
                Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (onOpenStage != null) FileAction(locale.text("空间视图", "Space view"), onOpenStage)
                    if (onExit != null) FileAction(locale.text("返回窗口", "Back to window"), onExit)
                    FileAction(if (locale == AppLocale.ZH_CN) "English" else "中文", controller::toggleLocale)
                }
            }
            Column(Modifier.fillMaxWidth().padding(horizontal = 22.dp, vertical = 12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(22.dp)) {
                    // T47: header now carries the locked inbox-slot mark beside
                    // the wordmark; the group exposes one stable brand name.
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                        modifier = Modifier.clearAndSetSemantics { contentDescription = "GazeDrop" },
                    ) {
                        HeaderBrandMark(locale)
                        Text(text = "GazeDrop", color = Colors.Ink, fontSize = 24.sp, fontWeight = FontWeight.SemiBold)
                    }
                    if (wide) Navigation()
                    Spacer(Modifier.weight(1f))
                    Tools()
                }
                if (!wide) Navigation()
            }
        }

        key(tab) {
            Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = 32.dp, vertical = 22.dp),
                verticalArrangement = Arrangement.spacedBy(16.dp)) {
                if (state.bannerIsError && state.bannerMessage != null) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        Box(Modifier.weight(1f)) { DetailText(state.bannerMessage.orEmpty(), Colors.Error) }
                        FileAction(locale.text("关闭", "Dismiss"), controller::dismissBanner)
                    }
                }
                if (count > 0 && tab != SharingTab.INBOX) {
                    FileAction(locale.text("查看 $count 个接收请求", "Review requests ($count)"),
                        { tab = SharingTab.INBOX })
                }
                if (count == 0 && tab != SharingTab.INBOX) {
                    if (state.incomingProgress.isNotEmpty()) {
                        FileAction(locale.text("查看正在接收的文件", "View incoming"), { tab = SharingTab.INBOX })
                    } else if (pairingToReview) {
                        FileAction(locale.text("查看对方的配对码", "View pairing code"), { tab = SharingTab.INBOX })
                    }
                }
                when (tab) {
                    SharingTab.SEND -> SendPane(state, controller) { tab = SharingTab.HISTORY }
                    SharingTab.INBOX -> InboxPane(state, controller)
                    SharingTab.HISTORY -> HistoryPane(state, controller::checkReceipt)
                }
            }
        }
    }
}

@Composable
private fun SendPane(state: GazeDropUiState, controller: GazeDropController, viewHistory: () -> Unit) {
    val locale = state.locale
    val receiver = state.selectedPeer?.peer
    val session = state.activeSessionForSelected
    val verified = session != null && state.confirmedSessionId == session.sessionId
    val progress = state.currentOutgoing
    if (progress != null) {
        val preview = remember(progress.attemptId) { state.pickedFile.takeUnless { progress.isExcerpt } }
        Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.TopCenter) {
            Column(Modifier.widthIn(max = 704.dp).fillMaxWidth().padding(vertical = 8.dp),
                verticalArrangement = Arrangement.spacedBy(16.dp)) {
                TransferReceiptCard(progress, locale, selectedPreview = preview, verified = verified,
                    onCheckReceipt = { controller.checkReceipt(progress.attemptId) },
                    onRetrySend = { controller.retryOutgoing(progress.attemptId) },
                    // T38: UI half of the T37 cancel seam (B zone).
                    onCancelUpload = { controller.cancelActiveTransfer() })
                FlowRow(horizontalArrangement = Arrangement.spacedBy(10.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    if (progress.receiptEnd != null) {
                        FileAction(locale.text("查看传输记录", "View transfers"), viewHistory, primary = true, icon = R.drawable.gd_clock)
                        FileAction(locale.text("准备下一份", "New transfer"), controller::returnToFileDraft)
                        return@FlowRow
                    }
                    // T20: 重试发送 / 查询回执 now live inside the receipt card;
                    // the outer row keeps draft/recipient and next-file actions.
                    if (progress.isExcerpt && progress.phase == DeliveryPhase.FAILED) {
                        FileAction(locale.text("返回摘录草稿", "Return to excerpt"), controller::returnToFileDraft)
                    } else if (progress.phase == DeliveryPhase.FAILED && state.pickedFile != null &&
                        progress.failure != DeliveryFailure.FILE_TOO_LARGE && progress.failure != DeliveryFailure.FILE_UNREADABLE) {
                        FileAction(locale.text("选择接收设备", "Choose a recipient"), controller::returnToFileDraft)
                    }
                    if (!state.isUploading) {
                        FileAction(locale.text("选择下一个文件", "Choose another file"), controller::requestPickLocalFile)
                        if (!progress.isExcerpt || progress.phase != DeliveryPhase.FAILED)
                            FileAction(locale.text("分享摘录", "Share an excerpt"), { controller.setExcerptMode(true) })
                    }
                }
            }
        }
        return
    }
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(if (state.composingExcerpt) locale.text("分享摘录", "Share an excerpt") else locale.text("文件投送", "Send a file"),
            modifier = Modifier.weight(1f), color = Colors.Ink, fontSize = 34.sp, fontWeight = FontWeight.SemiBold)
        FileAction(if (state.composingExcerpt) locale.text("切换到文件", "Switch to file") else locale.text("分享摘录", "Share an excerpt"),
            { controller.setExcerptMode(!state.composingExcerpt) })
    }
    @Composable fun Files(modifier: Modifier) {
        Column(modifier, verticalArrangement = Arrangement.spacedBy(14.dp)) {
            if (state.composingExcerpt) {
                ExcerptComposer(locale, state.excerptDraft, receiver?.displayName?.takeIf { verified }, controller::editExcerpt,
                    controller::previewExcerpt) { preview ->
                    if (receiver != null && session != null) controller.sendExcerpt(preview, receiver.peerId, session.sessionId)
                }
                return@Column
            }
            FileSelection(state.pickedFile, locale, !state.isUploading, controller::requestPickLocalFile)
            if (verified && state.pickedFile != null && receiver != null) {
                FileAction(locale.text("发送给 ${receiver.displayName}", "Send to ${receiver.displayName}"),
                    controller::beamActivePayload, primary = true, enabled = !state.isUploading)
            }
        }
    }
    @Composable fun Recipients(modifier: Modifier) {
        Column(modifier, verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.weight(1f)) { SectionTitle(locale.text("附近设备", "Nearby devices")) }
                ScanningRefreshButton(scanning = state.nsdScanning,
                    contentDescription = locale.text("刷新设备", "Refresh devices"),
                    onRefresh = controller::refreshDiscoveryNow)
            }
            when (peerListPresentation(state.peers.size, state.nsdScanning)) {
                PeerListPresentation.EMPTY -> EmptyPane(R.drawable.gd_radio, locale.text("尚未找到设备", "No devices nearby"),
                    if (state.daemonState == DaemonConnectionState.CONNECTING || state.nsdScanning)
                        locale.text("正在查找同一网络中的设备…", "Looking on your local network…")
                    else locale.text("在另一台设备上打开 GazeDrop。电脑端需运行 gazedropd。",
                        "Open GazeDrop on the other device. On a computer, start gazedropd."))
                PeerListPresentation.SKELETON -> Column(Modifier.fillMaxWidth().heightIn(max = 230.dp)
                    .verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    repeat(3) { index -> key(index) { PeerSkeletonRow() } }
                }
                PeerListPresentation.CONTENT -> Column(Modifier.fillMaxWidth().heightIn(max = 230.dp)
                    .verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    state.peers.forEach { peer ->
                        val menuActions = peerRowActions(peer, state.confirmedSessionId)
                        PeerRow(
                            peer, locale,
                            selected = peer.peer.peerId == state.selectedPeerId,
                            menuActions = menuActions,
                            onMenuAction = { action ->
                                when (action) {
                                    PeerRowAction.FORGET_CONNECTION -> {
                                        controller.selectPeer(peer.peer.peerId)
                                        controller.forgetLocalTunnel()
                                    }
                                    PeerRowAction.REMEMBER_CONNECTION -> {
                                        controller.selectPeer(peer.peer.peerId)
                                        controller.rememberLocalTunnel()
                                    }
                                }
                            },
                            onSelect = { controller.selectPeer(peer.peer.peerId) },
                        )
                    }
                }
            }
            if (receiver != null && session == null) {
                FileAction(if (state.lockPhase == GazeLockPhase.HANDSHAKING) locale.text("正在配对…", "Pairing…")
                    else locale.text("与此设备配对", "Pair with this device"), { controller.lockPeerNow(receiver.peerId) },
                    primary = true, enabled = state.lockPhase != GazeLockPhase.HANDSHAKING)
            } else if (session != null) {
                if (verified) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        Glyph(R.drawable.gd_check_circle, 20.dp, Colors.Accent)
                        DetailText(locale.text("已核对接收设备", "Recipient verified"), Colors.Accent)
                    }
                    if (receiver?.source == "local_invitation") {
                        FileAction(locale.text("记住本机连接", "Remember connection"), controller::rememberLocalTunnel)
                    }
                } else {
                    PairingCode(session.sigil, session.sigilSymbols, session.sigilNames, locale)
                    DetailText(locale.text("请与对方核对这组符号。", "Check these symbols on the other device."))
                    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(GazeDropTokens.ActionSpacing)) {
                        FileAction(locale.text("取消", "Cancel"), controller::releaseLockForSelected,
                            modifier = Modifier.weight(1f))
                        FileAction(locale.text("配对码一致", "Codes match"), { controller.confirmPairing(session.sessionId) },
                            primary = true, modifier = Modifier.weight(1f))
                    }
                }
            }
            // T15: "Forget connection" now lives in the saved-tunnel row's overflow menu.
        }
    }
    BoxWithConstraints(Modifier.fillMaxWidth()) {
        if (maxWidth >= 760.dp) {
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(32.dp)) {
                Files(Modifier.weight(1.16f))
                Recipients(Modifier.weight(1f))
            }
        } else {
            Column(verticalArrangement = Arrangement.spacedBy(22.dp)) {
                Files(Modifier.fillMaxWidth())
                Recipients(Modifier.fillMaxWidth())
            }
        }
    }
}

@Composable
private fun EmptyPane(icon: Int, title: String, hint: String) {
    Row(Modifier.fillMaxWidth().clip(RoundedCornerShape(16.dp)).background(Colors.Inset).padding(18.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
        Box(Modifier.width(52.dp).height(52.dp).clip(CircleShape).background(Colors.Paper), contentAlignment = Alignment.Center) {
            Glyph(icon, 25.dp, Colors.Secondary)
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(5.dp)) {
            Text(title, fontSize = 18.sp, color = Colors.Ink, fontWeight = FontWeight.Medium)
            DetailText(hint)
        }
    }
}

@Composable
private fun PeerRow(
    peer: RadarPeerPlacement,
    locale: AppLocale,
    selected: Boolean,
    menuActions: Set<PeerRowAction>,
    onMenuAction: (PeerRowAction) -> Unit,
    onSelect: () -> Unit,
) {
    val shape = RoundedCornerShape(14.dp)
    val kind = when (peer.peer.kindEnum) {
        DeviceKind.PICO_SPACE_PRO -> "PICO"
        DeviceKind.MAC -> "Mac"
        DeviceKind.LINUX -> "Linux"
        DeviceKind.WINDOWS -> "Windows"
        DeviceKind.UNKNOWN -> locale.text("设备", "Device")
    }
    var menuOpen by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth()
        .glassSurface(shape, if (selected) Colors.SelectedGlass else Colors.Glass, lift = if (selected) 2.dp else 0.dp)) {
        Row(Modifier.fillMaxWidth().heightIn(min = 68.dp)
            .selectable(selected = selected, role = Role.RadioButton, onClick = onSelect)
            .padding(horizontal = 18.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            Box(Modifier.width(44.dp).height(44.dp).glassSurface(RoundedCornerShape(12.dp)),
                contentAlignment = Alignment.Center) {
                Glyph(if (peer.peer.kindEnum == DeviceKind.PICO_SPACE_PRO) R.drawable.gd_radio else R.drawable.gd_monitor,
                    24.dp, Colors.Secondary)
            }
            Column(Modifier.weight(1f)) {
                Text(text = peer.peer.displayName, color = Colors.Ink, fontSize = 19.sp, fontWeight = FontWeight.Medium,
                    maxLines = 2, overflow = TextOverflow.Ellipsis)
                DetailText(if (peer.peer.source == "local_invitation" && peer.session == null)
                    locale.text("本地隧道邀请 · 待配对", "Local tunnel invitation · Not paired") else kind)
            }
            Box(Modifier.width(20.dp).height(20.dp).clip(CircleShape).border(2.dp, if (selected) Colors.Accent else Colors.Secondary, CircleShape),
                contentAlignment = Alignment.Center) {
                if (selected) Box(Modifier.width(10.dp).height(10.dp).clip(CircleShape).background(Colors.Accent))
            }
            if (menuActions.isNotEmpty()) {
                // T15: row-level overflow menu keeps Forget/Remember off the floating action area.
                Box(Modifier.size(GazeDropTokens.MinHitTarget).clip(CircleShape)
                    .clickable(role = Role.Button) { menuOpen = !menuOpen },
                    contentAlignment = Alignment.Center) {
                    Glyph(R.drawable.gd_more_horizontal, 20.dp, Colors.Secondary,
                        locale.text("设备操作菜单", "Device actions"))
                }
            }
        }
        if (menuOpen) {
            Column(Modifier.fillMaxWidth().padding(start = 18.dp, end = 18.dp, bottom = 12.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp)) {
                menuActions.forEach { action ->
                    PeerRowMenuItem(action, locale) {
                        menuOpen = false
                        onMenuAction(action)
                    }
                }
            }
        }
    }
}

@Composable
private fun PeerRowMenuItem(action: PeerRowAction, locale: AppLocale, onClick: () -> Unit) {
    val (label, icon) = when (action) {
        PeerRowAction.FORGET_CONNECTION ->
            locale.text("忘记本机连接", "Forget connection") to R.drawable.gd_x
        PeerRowAction.REMEMBER_CONNECTION ->
            locale.text("记住本机连接", "Remember connection") to R.drawable.gd_check_circle
    }
    Row(Modifier.fillMaxWidth().heightIn(min = GazeDropTokens.MinHitTarget)
        .clip(RoundedCornerShape(12.dp)).background(Colors.Inset)
        .clickable(role = Role.Button, onClick = onClick)
        .padding(horizontal = 16.dp),
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Glyph(icon, 18.dp, Colors.Ink)
        Text(label, color = Colors.Ink, fontSize = 16.sp, fontWeight = FontWeight.Medium,
            maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

@Composable
private fun InboxPane(state: GazeDropUiState, controller: GazeDropController) {
    val locale = state.locale
    var savedOpen by remember { mutableStateOf(false) }
    if (savedOpen) {
        SavedExcerpts(controller, locale) { savedOpen = false }
        return
    }
    Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween) {
        SectionTitle(locale.text("收件箱", "Inbox"))
        FileAction(locale.text("已存摘录", "Saved excerpts"), { savedOpen = true })
    }
    state.incomingProgress.forEach { progress ->
        key(progress.transferId) { IncomingTransferCard(progress, locale) }
    }
    state.incomingSessions.forEach { session ->
        if (state.inbox.none { it.sessionId == session.sessionId } && state.incomingProgress.none { it.sessionId == session.sessionId }) {
            DetailText(locale.text("与 ${session.peerName} 核对配对码", "Compare the code with ${session.peerName}"))
            PairingCode(session.sigil, session.sigilSymbols, session.sigilNames, locale)
        }
    }
    if (state.inbox.isEmpty() && state.incomingProgress.isEmpty()) {
        EmptyPane(R.drawable.gd_inbox, locale.text("暂无接收请求", "No incoming requests"),
            if (state.localReceiverPort != null)
            locale.text("已准备好接收。对方发送文件后，在这里确认保存。", "Ready to receive. Incoming files appear here for your approval.")
        else locale.text("接收服务未能启动，请重新打开 GazeDrop。", "The receiver could not start. Reopen GazeDrop."))
    }
    state.inbox.forEach { item ->
        key(item.id) {
            if (item.status == "pending_approval") {
                IncomingRequest(item, locale, busy = item.id in state.pendingDecisions,
                    onSave = { controller.approveConsentItem(item) }, onReject = { controller.rejectConsentItem(item) })
            } else {
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    val excerpt = item.kind == "text_excerpt"
                    val title = if (excerpt) locale.text("文字摘录", "Text excerpt") else item.transfer?.filename ?:
                        item.capsule?.repoName?.takeIf { it.isNotBlank() } ?: locale.text("上下文文件", "Context file")
                    DetailText(title, Colors.Ink)
                    if (excerpt && item.status == "saved" && item.capsule != null) {
                        SavedExcerptBody(item.capsule.summary, locale)
                    } else DetailText(if (item.status == "saved" && item.transfer != null)
                        locale.text("已保存至 下载 / GazeDrop", "Saved to Downloads / GazeDrop")
                    else incomingStatus(item.status, locale))
                }
            }
        }
    }
}

@Composable
private fun ReceiptCheckAction(progress: OutgoingDelivery, locale: AppLocale, checkReceipt: (String) -> Unit) {
    val label = if (progress.isCheckingReceipt) locale.text("正在查询…", "Checking…") else locale.text("查询回执", "Check receipt")
    FileAction(label, { checkReceipt(progress.attemptId) },
        enabled = !progress.isCheckingReceipt, icon = R.drawable.gd_refresh_cw)
}

private data class HistoryEntry(
    val time: Instant,
    val filename: String,
    val mimeType: String,
    val detail: String,
    val status: String,
    val delivery: OutgoingDelivery? = null,
)

@Composable
private fun HistoryPane(state: GazeDropUiState, checkReceipt: (String) -> Unit) {
    val locale = state.locale
    val outgoing = state.outgoingHistory
    val records = remember(outgoing, state.transfers, locale) {
        fun time(value: String) = runCatching { Instant.parse(value) }.getOrDefault(Instant.MIN)
        val sent = outgoing.map { delivery ->
            val size = delivery.totalBytes?.let { " · ${formatByteSize(it)}" }.orEmpty()
            val peer = delivery.peerName.ifBlank { locale.text("接收设备", "Receiving device") }
            HistoryEntry(time(delivery.startedAt), delivery.filename, delivery.mimeType,
                locale.text("发给 $peer", "To $peer") + size, delivery.statusTitle(locale), delivery)
        }
        val received = state.transfers.filter { it.direction != "send" }.map { item ->
            val peer = item.peerName.ifBlank { locale.text("附近设备", "Nearby device") }
            HistoryEntry(time(item.startedAt), item.filename, item.mimeType,
                locale.text("来自 $peer", "From $peer") + " · ${formatByteSize(item.totalBytes)}", incomingStatus(item.status, locale))
        }
        (sent + received).sortedByDescending { it.time }
    }
    SectionTitle(locale.text("传输记录", "Transfers"))
    if (records.isEmpty()) EmptyPane(R.drawable.gd_clock, locale.text("暂无传输记录", "No transfers yet"),
        locale.text("发送或接收文件后，可以在这里查看结果。", "Send or receive a file to see its status here."))
    records.forEach { item ->
        Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            FileGlyph(item.filename, item.mimeType)
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(3.dp)) {
                Text(item.filename, color = Colors.Ink, fontSize = 18.sp, fontWeight = FontWeight.Medium,
                    maxLines = 2, overflow = TextOverflow.Ellipsis)
                DetailText(item.detail)
                DetailText(item.status, Colors.Ink)
                item.delivery?.let { delivery ->
                    delivery.decisionNote(locale)?.let { DetailText(it) }
                    if (delivery.canCheckReceipt || delivery.isCheckingReceipt)
                        ReceiptCheckAction(delivery, locale, checkReceipt)
                }
            }
        }
    }
}

private fun incomingStatus(status: String, locale: AppLocale): String = when (status) {
    "pending_approval" -> locale.text("等待你确认", "Awaiting your decision")
    "completed" -> locale.text("已送达", "Delivered")
    "saved", "approved" -> locale.text("已保存", "Saved")
    "rejected" -> locale.text("已拒绝", "Declined")
    "failed" -> locale.text("传输失败", "Transfer failed")
    else -> locale.text("等待接收回执", "Awaiting receipt")
}
