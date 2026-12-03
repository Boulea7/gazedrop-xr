package dev.gazedrop.xr.ui

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.Crossfade
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.PointerEventType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.pico.spatial.ui.design.Text
import com.pico.spatial.ui.foundation.material.backgroundMaterial
import com.pico.spatial.ui.platform.Material
import com.pico.spatial.ui.platform.ability.UpperLimbRenderMode
import com.pico.spatial.ui.platform.containers.LocalSpatialNavigator
import com.pico.spatial.ui.platform.containers.StageStyle
import dev.gazedrop.xr.GAZEDROP_CAPSULE_WINDOW_ID
import dev.gazedrop.xr.GAZEDROP_SOPHON_STAGE_ID
import dev.gazedrop.xr.graphics.KiroshiRadarOpticsLayer
import dev.gazedrop.xr.i18n.GazeDropCopy
import dev.gazedrop.xr.i18n.GazeDropStrings
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.model.BeamSourceTab
import dev.gazedrop.xr.model.DaemonConnectionState
import dev.gazedrop.xr.model.GazeDropUiState
import dev.gazedrop.xr.model.GazeLockPhase
import dev.gazedrop.xr.model.RadarPeerPlacement
import dev.gazedrop.xr.state.GazeDropController
import dev.gazedrop.xr.ui.theme.GazeDropPalette
import dev.gazedrop.xr.ui.theme.GazeDropTokens
import java.util.Locale
import kotlin.math.hypot
import kotlin.math.roundToInt
import kotlinx.coroutines.launch

private val COMPOSER_AGENTS = listOf(
    "claude-code" to "Claude Code",
    "codex" to "Codex",
    "antigravity" to "Antigravity",
    "persona" to "Persona",
    "buffin" to "Buffin",
)

@Composable
fun GazeDropHudScreen(
    controller: GazeDropController,
    modifier: Modifier = Modifier,
) {
    val state by controller.state.collectAsState()
    val copy = GazeDropStrings.of(state.locale)
    val navigator = LocalSpatialNavigator.current
    val scope = rememberCoroutineScope()
    val haptics = LocalHapticFeedback.current

    // Tactile haptic confirmation ONLY on lock commit and verified beam receipt (never hover buzz!)
    LaunchedEffect(state.lockPhase) {
        if (state.lockPhase == GazeLockPhase.LOCKED) {
            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
        }
    }
    LaunchedEffect(state.beamArc.verifiedReceipt, state.beamArc.completedSha256) {
        if (state.beamArc.verifiedReceipt && state.beamArc.completedSha256.isNotBlank()) {
            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
        }
    }

    val infinite = rememberInfiniteTransition(label = "hud-optics")
    val timeSec by infinite.animateFloat(
        initialValue = 0f,
        targetValue = 60f,
        animationSpec = infiniteRepeatable(tween(60_000, easing = LinearEasing), RepeatMode.Restart),
        label = "shader-clock",
    )

    Box(
        modifier = modifier
            .fillMaxSize()
            .backgroundMaterial(true, Material.Thin)
            .background(GazeDropPalette.WindowGlass)
            .padding(18.dp),
    ) {
        Column(
            modifier = Modifier.fillMaxSize(),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            // Compact flagship top header bar
            TopHudHeaderBar(
                state = state,
                copy = copy,
                onRefresh = controller::refreshDiscoveryNow,
                onToggleLocale = controller::toggleLocale,
                onToggleInspector = {
                    if (state.capsuleWindowOpen) {
                        controller.setCapsuleWindowOpen(false)
                        runCatching {
                            navigator.closeWindowContainer(GAZEDROP_CAPSULE_WINDOW_ID, GAZEDROP_CAPSULE_WINDOW_ID)
                        }
                    } else {
                        controller.setCapsuleWindowOpen(true)
                        runCatching {
                            navigator.openWindowContainer(
                                GAZEDROP_CAPSULE_WINDOW_ID,
                                GAZEDROP_CAPSULE_WINDOW_ID,
                                android.os.Bundle(),
                            )
                        }
                    }
                },
                onEnterStage = {
                    controller.startFullSpaceTracking()
                    scope.launch {
                        runCatching {
                            navigator.openStage(
                                GAZEDROP_SOPHON_STAGE_ID,
                                StageStyle.Mixed,
                                android.os.Bundle(),
                                UpperLimbRenderMode.Default,
                            )
                        }
                    }
                },
            )

            // Transient crisp status toast banner
            AnimatedVisibility(
                visible = state.bannerMessage != null,
                enter = fadeIn(),
                exit = fadeOut(),
            ) {
                state.bannerMessage?.let { msg ->
                    val accent = if (state.bannerIsError) GazeDropPalette.AlertCrimson else GazeDropPalette.KiroshiCyan
                    Row(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(14.dp))
                            .background(accent.copy(alpha = 0.14f))
                            .border(1.dp, accent.copy(alpha = 0.65f), RoundedCornerShape(14.dp))
                            .clickable(role = Role.Button) { controller.dismissBanner() }
                            .padding(horizontal = 14.dp, vertical = 10.dp),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Text(
                            text = msg,
                            color = GazeDropPalette.TextPrimary,
                            fontSize = 14.sp,
                            maxLines = 1,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        Text(
                            text = "✕",
                            color = accent,
                            fontSize = 14.sp,
                            fontWeight = FontWeight.Bold,
                        )
                    }
                }
            }

            // Main 2-column spatial cockpit
            Row(
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                // LEFT COLUMN (52%): Kiroshi / Sophon LAN Peer Radar + Cyber-Sigil Lock Bar
                KiroshiRadarPanel(
                    state = state,
                    copy = copy,
                    timeSec = timeSec,
                    onPeerEnterHover = { controller.startGazeDwell(it) },
                    onPeerExitHover = controller::cancelGazeDwell,
                    onPeerTap = { peer ->
                        if (peer.isSelected && !peer.isLocked) {
                            controller.lockPeerNow(peer.peer.peerId)
                        } else {
                            controller.selectPeer(peer.peer.peerId)
                        }
                    },
                    onLockNow = { controller.lockPeerNow() },
                    onUnlock = controller::releaseLockForSelected,
                    onPinchDropBeam = { targetPeerId ->
                        if (state.sessions[targetPeerId]?.status == "locked") {
                            controller.selectPeer(targetPeerId)
                            controller.beamActivePayload()
                        } else {
                            controller.lockPeerNow(targetPeerId)
                        }
                    },
                    modifier = Modifier
                        .weight(1.08f)
                        .fillMaxHeight(),
                )

                // RIGHT COLUMN (48%): Sophon Beam Deck + Live Progress + SHA-256 Receipts
                SophonBeamDeckPanel(
                    state = state,
                    copy = copy,
                    controller = controller,
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight(),
                )
            }
        }

        // FLOATING +40dp Z HOLOGRAPHIC CONSENT GATE (Trisolaran Telepathy)
        HolographicConsentGate(
            item = state.activeConsentItem,
            pendingCount = state.pendingConsentItems.size,
            selectedDispatchAgent = state.selectedDispatchAgent,
            copy = copy,
            onSelectAgent = controller::selectDispatchAgent,
            onSave = { controller.approveConsentItem(it, action = "save") },
            onDispatch = { controller.approveConsentItem(it, action = "dispatch") },
            onReject = controller::rejectConsentItem,
        )
    }
}

@Composable
private fun TopHudHeaderBar(
    state: GazeDropUiState,
    copy: GazeDropCopy,
    onRefresh: () -> Unit,
    onToggleLocale: () -> Unit,
    onToggleInspector: () -> Unit,
    onEnterStage: () -> Unit,
) {
    val connAccent = when (state.daemonState) {
        DaemonConnectionState.CONNECTED -> GazeDropPalette.SignalEmerald
        DaemonConnectionState.CONNECTING -> GazeDropPalette.SophonAmber
        DaemonConnectionState.LAN_ONLY -> GazeDropPalette.KiroshiCyan
    }

    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(GazeDropTokens.OuterRadius))
            .background(GazeDropPalette.PanelGlass)
            .border(BorderStroke(1.dp, GazeDropPalette.BorderSubtle), RoundedCornerShape(GazeDropTokens.OuterRadius))
            .padding(horizontal = 18.dp, vertical = 12.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            modifier = Modifier.weight(1f),
        ) {
            // Luminous Sophon Diamond Emblem
            Box(
                modifier = Modifier
                    .size(40.dp)
                    .clip(CircleShape)
                    .background(GazeDropPalette.KiroshiCyan.copy(alpha = 0.16f))
                    .border(1.5.dp, GazeDropPalette.KiroshiCyan, CircleShape),
                contentAlignment = Alignment.Center,
            ) {
                Text(
                    text = "◈",
                    color = GazeDropPalette.SophonAmber,
                    fontSize = 20.sp,
                    fontWeight = FontWeight.Bold,
                )
            }
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(
                    text = copy.appTitle,
                    color = GazeDropPalette.TextPrimary,
                    fontSize = 18.sp,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                    maxLines = 1,
                )
                Text(
                    text = copy.taglineBanner,
                    color = GazeDropPalette.TextSecondary,
                    fontSize = 14.sp,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }

        Row(
            horizontalArrangement = Arrangement.spacedBy(10.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            // Live Daemon + NSD status pill
            Row(
                modifier = Modifier
                    .clip(RoundedCornerShape(GazeDropTokens.PillRadius))
                    .background(connAccent.copy(alpha = 0.14f))
                    .border(1.dp, connAccent.copy(alpha = 0.65f), RoundedCornerShape(GazeDropTokens.PillRadius))
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(
                    modifier = Modifier
                        .size(8.dp)
                        .clip(CircleShape)
                        .background(connAccent),
                )
                Text(
                    text = copy.daemonStatusLabel(state.daemonState),
                    color = connAccent,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                )
            }

            CompactHeaderChip(
                label = copy.openInspectorWindow,
                accent = if (state.capsuleWindowOpen) GazeDropPalette.SophonAmber else GazeDropPalette.KiroshiCyan,
                filled = state.capsuleWindowOpen,
                onClick = onToggleInspector,
            )
            CompactHeaderChip(
                label = copy.enterFullSpace,
                accent = GazeDropPalette.KiroshiCyan,
                filled = true,
                onClick = onEnterStage,
            )
            CompactHeaderChip(
                label = copy.refreshPeers,
                accent = GazeDropPalette.TextSecondary,
                filled = false,
                onClick = onRefresh,
            )
            CompactHeaderChip(
                label = if (state.locale == AppLocale.ZH_CN) "EN" else "中文",
                accent = GazeDropPalette.SophonAmber,
                filled = false,
                onClick = onToggleLocale,
            )
        }
    }
}

@Composable
private fun CompactHeaderChip(
    label: String,
    accent: Color,
    filled: Boolean,
    onClick: () -> Unit,
) {
    Box(
        modifier = Modifier
            .heightIn(min = GazeDropTokens.MinHitTarget)
            .clip(RoundedCornerShape(GazeDropTokens.PillRadius))
            .background(if (filled) accent else accent.copy(alpha = 0.12f))
            .border(1.dp, accent.copy(alpha = if (filled) 1f else 0.55f), RoundedCornerShape(GazeDropTokens.PillRadius))
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 14.dp, vertical = 10.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = if (filled) GazeDropPalette.TextOnAccent else accent,
            fontSize = 14.sp,
            fontWeight = FontWeight.Bold,
            maxLines = 1,
        )
    }
}

@Composable
private fun KiroshiRadarPanel(
    state: GazeDropUiState,
    copy: GazeDropCopy,
    timeSec: Float,
    onPeerEnterHover: (String) -> Unit,
    onPeerExitHover: () -> Unit,
    onPeerTap: (RadarPeerPlacement) -> Unit,
    onLockNow: () -> Unit,
    onUnlock: () -> Unit,
    onPinchDropBeam: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    val selected = state.selectedPeer
    val activeSession = state.activeSessionForSelected
    val smoothDwell by animateFloatAsState(
        targetValue = if (selected?.isLocked == true) 1f else state.dwellProgress,
        animationSpec = spring(dampingRatio = Spring.DampingRatioNoBouncy, stiffness = Spring.StiffnessMediumLow),
        label = "dwell-spring",
    )

    // Draggable Payload Orb offset for pinch-drag beaming straight onto a locked peer!
    var dragDelta by remember { mutableStateOf(Offset.Zero) }
    var isDraggingOrb by remember { mutableStateOf(false) }

    Column(
        modifier = modifier
            .clip(RoundedCornerShape(GazeDropTokens.OuterRadius))
            .background(GazeDropPalette.PanelGlass)
            .border(BorderStroke(1.2.dp, GazeDropPalette.BorderSubtle), RoundedCornerShape(GazeDropTokens.OuterRadius))
            .padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Column {
                Text(
                    text = copy.radarTitle,
                    color = GazeDropPalette.KiroshiCyan,
                    fontSize = 15.sp,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                )
                Text(
                    text = copy.radarSubtitle,
                    color = GazeDropPalette.TextMuted,
                    fontSize = 14.sp,
                )
            }
            Text(
                text = if (state.nsdScanning) copy.nsdActive else copy.nsdIdle,
                color = if (state.nsdScanning) GazeDropPalette.SignalEmerald else GazeDropPalette.TextMuted,
                fontSize = 14.sp,
                fontFamily = FontFamily.Monospace,
            )
        }

        // Interactive Kiroshi Radar Viewport
        BoxWithConstraints(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
                .clip(RoundedCornerShape(GazeDropTokens.InnerRadius))
                .background(Color(0xB8050B14))
                .border(1.dp, GazeDropPalette.BorderSubtle, RoundedCornerShape(GazeDropTokens.InnerRadius)),
        ) {
            val widthPx = constraints.maxWidth.toFloat().coerceAtLeast(1f)
            val heightPx = constraints.maxHeight.toFloat().coerceAtLeast(1f)
            val density = LocalDensity.current
            val cardHalfWPx = with(density) { 108.dp.roundToPx() }
            val cardHalfHPx = with(density) { 46.dp.roundToPx() }
            val marginPx = with(density) { 12.dp.roundToPx() }
            val bottomSafePx = with(density) { 68.dp.roundToPx() }
            val dropHitRadiusPx = with(density) { 110.dp.toPx() }

            val lockTarget = selected?.let { Offset(it.normX, it.normY) }
            val beamTarget = state.peers.firstOrNull { it.peer.peerId == state.beamArc.targetPeerId }
                ?.let { Offset(it.normX, it.normY) }
                ?: lockTarget

            KiroshiRadarOpticsLayer(
                timeSec = timeSec,
                lockTargetNormalized = lockTarget,
                lockProgress = smoothDwell,
                isLocked = selected?.isLocked == true,
                beamActive = state.beamArc.active || isDraggingOrb,
                beamTargetNormalized = beamTarget,
                beamProgress = if (state.beamArc.active) state.beamArc.progress else 1f,
                modifier = Modifier.fillMaxSize(),
            )

            if (state.peers.isEmpty()) {
                Column(
                    modifier = Modifier
                        .align(Alignment.Center)
                        .widthIn(max = 360.dp)
                        .clip(RoundedCornerShape(GazeDropTokens.InnerRadius))
                        .background(GazeDropPalette.CardGlass)
                        .border(1.dp, GazeDropPalette.BorderSubtle, RoundedCornerShape(GazeDropTokens.InnerRadius))
                        .padding(18.dp),
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = copy.radarEmptyTitle,
                        color = GazeDropPalette.KiroshiCyan,
                        fontSize = 16.sp,
                        fontWeight = FontWeight.Bold,
                    )
                    Text(
                        text = copy.radarEmptyHint,
                        color = GazeDropPalette.TextSecondary,
                        fontSize = 14.sp,
                    )
                }
            } else if (state.peers.size <= 3) {
                state.peers.forEach { placement ->
                    val nodeColor = GazeDropPalette.parseHexOrDefault(placement.peer.avatarColor)
                    val cx = (placement.normX * widthPx).roundToInt()
                    val cy = (placement.normY * heightPx).roundToInt()

                    RadarPeerNodeCard(
                        placement = placement,
                        copy = copy,
                        accent = nodeColor,
                        onEnterHover = { onPeerEnterHover(placement.peer.peerId) },
                        onExitHover = onPeerExitHover,
                        onClick = { onPeerTap(placement) },
                        modifier = Modifier.offset {
                            IntOffset(
                                x = (cx - cardHalfWPx).coerceIn(
                                    marginPx,
                                    (widthPx.toInt() - cardHalfWPx * 2 - marginPx).coerceAtLeast(marginPx),
                                ),
                                y = (cy - cardHalfHPx).coerceIn(
                                    marginPx,
                                    (heightPx.toInt() - cardHalfHPx * 2 - bottomSafePx).coerceAtLeast(marginPx),
                                ),
                            )
                        },
                    )
                }
            } else {
                // Non-overlapping 2-column tactical grid over animated radar sweep when 4+ LAN peers are present
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(start = 14.dp, end = 14.dp, top = 14.dp, bottom = 72.dp)
                        .verticalScroll(rememberScrollState()),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    state.peers.chunked(2).forEach { rowPeers ->
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(12.dp),
                        ) {
                            rowPeers.forEach { placement ->
                                val nodeColor = GazeDropPalette.parseHexOrDefault(placement.peer.avatarColor)
                                RadarPeerNodeCard(
                                    placement = placement,
                                    copy = copy,
                                    accent = nodeColor,
                                    onEnterHover = { onPeerEnterHover(placement.peer.peerId) },
                                    onExitHover = onPeerExitHover,
                                    onClick = { onPeerTap(placement) },
                                    modifier = Modifier.weight(1f),
                                )
                            }
                            if (rowPeers.size == 1) {
                                Spacer(modifier = Modifier.weight(1f))
                            }
                        }
                    }
                }
            }

            // Local PICO Space Pro Origin + Draggable Pinch-to-Beam Payload Orb
            val originX = widthPx * 0.5f
            val originY = heightPx * 0.88f
            Box(
                modifier = Modifier
                    .align(Alignment.BottomCenter)
                    .padding(bottom = 12.dp)
                    .offset { IntOffset(dragDelta.x.roundToInt(), dragDelta.y.roundToInt()) }
                    .clip(RoundedCornerShape(GazeDropTokens.PillRadius))
                    .background(
                        Brush.horizontalGradient(
                            listOf(
                                GazeDropPalette.KiroshiCyan.copy(alpha = if (isDraggingOrb) 0.42f else 0.22f),
                                GazeDropPalette.SophonAmber.copy(alpha = if (isDraggingOrb) 0.42f else 0.22f),
                            ),
                        ),
                    )
                    .border(
                        BorderStroke(1.5.dp, if (isDraggingOrb) GazeDropPalette.SophonAmber else GazeDropPalette.KiroshiCyan),
                        RoundedCornerShape(GazeDropTokens.PillRadius),
                    )
                    .pointerInput(state.peers) {
                        detectDragGestures(
                            onDragStart = { isDraggingOrb = true },
                            onDrag = { change, amount ->
                                change.consume()
                                dragDelta += amount
                            },
                            onDragEnd = {
                                val dropX = originX + dragDelta.x
                                val dropY = originY + dragDelta.y
                                val hitPeer = state.peers.minByOrNull { p ->
                                    hypot(p.normX * widthPx - dropX, p.normY * heightPx - dropY)
                                }
                                if (hitPeer != null) {
                                    val dist = hypot(hitPeer.normX * widthPx - dropX, hitPeer.normY * heightPx - dropY)
                                    if (dist <= dropHitRadiusPx) {
                                        onPinchDropBeam(hitPeer.peer.peerId)
                                    }
                                }
                                dragDelta = Offset.Zero
                                isDraggingOrb = false
                            },
                            onDragCancel = {
                                dragDelta = Offset.Zero
                                isDraggingOrb = false
                            },
                        )
                    }
                    .padding(horizontal = 16.dp, vertical = 10.dp),
            ) {
                val dragHint = if (state.locale == AppLocale.ZH_CN) "拖拽投射 ↑" else "Drag to Beam ↑"
                Text(
                    text = "✦ ${state.selfCard.displayName} · ${if (selected?.isLocked == true) dragHint else copy.peerSelfBadge}",
                    color = GazeDropPalette.TextPrimary,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.Bold,
                )
            }
        }

        // Bottom Selected Peer + Mutual X25519 4-Symbol Cyber-Sigil Strip
        SelectedPeerSigilBar(
            selected = selected,
            session = activeSession,
            lockPhase = state.lockPhase,
            dwellProgress = smoothDwell,
            copy = copy,
            onLockNow = onLockNow,
            onUnlock = onUnlock,
        )
    }
}

@Composable
private fun RadarPeerNodeCard(
    placement: RadarPeerPlacement,
    copy: GazeDropCopy,
    accent: Color,
    onEnterHover: () -> Unit,
    onExitHover: () -> Unit,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val borderCol = when {
        placement.isLocked -> GazeDropPalette.SophonAmber
        placement.isSelected -> GazeDropPalette.KiroshiCyan
        else -> accent.copy(alpha = 0.65f)
    }
    val bgCol = if (placement.isSelected || placement.isLocked) GazeDropPalette.CardSelected else GazeDropPalette.CardGlass

    Column(
        modifier = modifier
            .widthIn(min = 196.dp, max = 236.dp)
            .clip(RoundedCornerShape(GazeDropTokens.InnerRadius))
            .background(bgCol)
            .border(BorderStroke(if (placement.isLocked) 2.dp else 1.2.dp, borderCol), RoundedCornerShape(GazeDropTokens.InnerRadius))
            .pointerInput(placement.peer.peerId) {
                awaitPointerEventScope {
                    while (true) {
                        val event = awaitPointerEvent()
                        when (event.type) {
                            PointerEventType.Enter -> onEnterHover()
                            PointerEventType.Exit -> onExitHover()
                        }
                    }
                }
            }
            .clickable(role = Role.Button, onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 9.dp),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Row(
                horizontalArrangement = Arrangement.spacedBy(7.dp),
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier.weight(1f),
            ) {
                Box(
                    modifier = Modifier
                        .size(12.dp)
                        .clip(CircleShape)
                        .background(accent),
                )
                Text(
                    text = placement.peer.displayName,
                    color = GazeDropPalette.TextPrimary,
                    fontSize = 15.sp,
                    fontWeight = FontWeight.Bold,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
            Text(
                text = if (placement.peer.isCompanionHost) copy.peerCompanionBadge else copy.peerLanBadge,
                color = if (placement.isLocked) GazeDropPalette.SophonAmber else GazeDropPalette.KiroshiCyan,
                fontSize = 14.sp,
                fontWeight = FontWeight.SemiBold,
            )
        }

        if (placement.isLocked && placement.session != null) {
            Text(
                text = placement.session.sigil,
                color = GazeDropPalette.SophonAmber,
                fontSize = 15.sp,
                fontWeight = FontWeight.Bold,
                fontFamily = FontFamily.Monospace,
            )
        } else {
            Text(
                text = copy.deviceKindLabel(placement.peer.kindEnum),
                color = GazeDropPalette.TextSecondary,
                fontSize = 14.sp,
            )
        }

        if (placement.peer.activeAgents.isNotEmpty()) {
            Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                placement.peer.activeAgents.take(2).forEach { agent ->
                    Box(
                        modifier = Modifier
                            .clip(RoundedCornerShape(8.dp))
                            .background(GazeDropPalette.KiroshiCyan.copy(alpha = 0.16f))
                            .padding(horizontal = 7.dp, vertical = 3.dp),
                    ) {
                        Text(
                            text = agent.displayName,
                            color = GazeDropPalette.KiroshiCyan,
                            fontSize = 14.sp,
                            fontWeight = FontWeight.SemiBold,
                            maxLines = 1,
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun SelectedPeerSigilBar(
    selected: RadarPeerPlacement?,
    session: dev.gazedrop.xr.model.GazeSession?,
    lockPhase: GazeLockPhase,
    dwellProgress: Float,
    copy: GazeDropCopy,
    onLockNow: () -> Unit,
    onUnlock: () -> Unit,
) {
    val locked = session != null && session.status == "locked"
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(GazeDropTokens.InnerRadius))
            .background(GazeDropPalette.CardGlass)
            .border(
                BorderStroke(1.2.dp, if (locked) GazeDropPalette.BorderAmber else GazeDropPalette.BorderSubtle),
                RoundedCornerShape(GazeDropTokens.InnerRadius),
            )
            .padding(14.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(
            modifier = Modifier.weight(1f),
            verticalArrangement = Arrangement.spacedBy(4.dp),
        ) {
            val statusText = when {
                locked -> copy.lockStatusLocked
                lockPhase == GazeLockPhase.HANDSHAKING -> copy.lockStatusHandshaking
                lockPhase == GazeLockPhase.DWELLING -> "${copy.lockStatusDwelling} ${(dwellProgress * 100).toInt()}%"
                else -> copy.lockStatusIdle
            }
            Text(
                text = statusText,
                color = if (locked) GazeDropPalette.SophonAmber else GazeDropPalette.KiroshiCyan,
                fontSize = 14.sp,
                fontWeight = FontWeight.SemiBold,
            )

            if (session != null && session.status == "locked") {
                Row(
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = session.sigil,
                        color = GazeDropPalette.TextPrimary,
                        fontSize = 24.sp,
                        fontWeight = FontWeight.Bold,
                        fontFamily = FontFamily.Monospace,
                    )
                    Text(
                        text = copy.sigilVerifyCaption,
                        color = GazeDropPalette.TextMuted,
                        fontSize = 14.sp,
                    )
                }
            } else if (selected != null) {
                val agentsSummary = if (selected.peer.activeAgents.isEmpty()) {
                    copy.noActiveAgents
                } else {
                    selected.peer.activeAgents.joinToString(" · ") { a ->
                        if (a.repoName.isNotBlank()) "${a.displayName} (${a.repoName})" else a.displayName
                    }
                }
                Text(
                    text = "${selected.peer.displayName} — $agentsSummary",
                    color = GazeDropPalette.TextSecondary,
                    fontSize = 14.sp,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }

        Spacer(modifier = Modifier.width(12.dp))

        if (locked) {
            SpatialActionPill(
                label = copy.releaseLockAction,
                accent = GazeDropPalette.AlertCrimson,
                filled = false,
                onClick = onUnlock,
            )
        } else {
            SpatialActionPill(
                label = copy.lookToLockAction,
                accent = GazeDropPalette.KiroshiCyan,
                filled = true,
                enabled = selected != null && lockPhase != GazeLockPhase.HANDSHAKING,
                onClick = onLockNow,
            )
        }
    }
}

@Composable
private fun SophonBeamDeckPanel(
    state: GazeDropUiState,
    copy: GazeDropCopy,
    controller: GazeDropController,
    modifier: Modifier = Modifier,
) {
    val locked = state.activeSessionForSelected != null

    Column(
        modifier = modifier
            .clip(RoundedCornerShape(GazeDropTokens.OuterRadius))
            .background(GazeDropPalette.PanelGlass)
            .border(BorderStroke(1.2.dp, GazeDropPalette.BorderSubtle), RoundedCornerShape(GazeDropTokens.OuterRadius))
            .padding(16.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        // Deck title + 4 segmented payload mode tabs
        Text(
            text = copy.beamDeckTitle,
            color = GazeDropPalette.SophonAmber,
            fontSize = 15.sp,
            fontWeight = FontWeight.Bold,
            fontFamily = FontFamily.Monospace,
        )

        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            listOf(
                BeamSourceTab.CAPSULE to copy.tabCapsule,
                BeamSourceTab.SCREENSHOTS to copy.tabScreenshots,
                BeamSourceTab.FILE_CLIPBOARD to copy.tabFileClipboard,
                BeamSourceTab.KIROSHI_SCAN to copy.tabKiroshiScan,
            ).forEach { (tab, title) ->
                val active = state.activeBeamTab == tab
                Box(
                    modifier = Modifier
                        .weight(1f)
                        .heightIn(min = GazeDropTokens.MinHitTarget)
                        .clip(RoundedCornerShape(GazeDropTokens.PillRadius))
                        .background(
                            if (active) GazeDropPalette.KiroshiCyan.copy(alpha = 0.22f) else GazeDropPalette.CardGlass,
                        )
                        .border(
                            width = if (active) 1.5.dp else 1.dp,
                            color = if (active) GazeDropPalette.KiroshiCyan else GazeDropPalette.BorderSubtle,
                            shape = RoundedCornerShape(GazeDropTokens.PillRadius),
                        )
                        .clickable(role = Role.Button) { controller.selectBeamTab(tab) }
                        .padding(horizontal = 8.dp, vertical = 10.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = title,
                        color = if (active) GazeDropPalette.KiroshiCyan else GazeDropPalette.TextSecondary,
                        fontSize = 14.sp,
                        fontWeight = if (active) FontWeight.Bold else FontWeight.Medium,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                    )
                }
            }
        }

        // Smooth Crossfade scrollable body for active payload mode
        Crossfade(
            targetState = state.activeBeamTab,
            animationSpec = tween(durationMillis = 180),
            label = "beam-tab-crossfade",
            modifier = Modifier.weight(1f),
        ) { activeTab ->
            Column(
                modifier = Modifier
                    .fillMaxSize()
                    .verticalScroll(rememberScrollState()),
                verticalArrangement = Arrangement.spacedBy(10.dp),
            ) {
                when (activeTab) {
                    BeamSourceTab.CAPSULE -> CapsuleComposerSection(
                        state = state,
                        copy = copy,
                        locked = locked,
                        controller = controller,
                    )

                    BeamSourceTab.SCREENSHOTS -> ScreenshotsSection(
                        state = state,
                        copy = copy,
                        locked = locked,
                        controller = controller,
                    )

                    BeamSourceTab.FILE_CLIPBOARD -> FileAndClipboardSection(
                        state = state,
                        copy = copy,
                        locked = locked,
                        controller = controller,
                    )

                    BeamSourceTab.KIROSHI_SCAN -> KiroshiScannerSection(
                        state = state,
                        copy = copy,
                        locked = locked,
                        controller = controller,
                    )
                }
            }
        }

        // Live Beam Progress & SHA-256 Verified Receipt Strip
        AnimatedVisibility(visible = state.beamArc.active || state.beamArc.verifiedReceipt) {
            val arc = state.beamArc
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(14.dp))
                    .background(Color(0xD80A192E))
                    .border(
                        1.2.dp,
                        if (arc.verifiedReceipt) GazeDropPalette.SignalEmerald else GazeDropPalette.KiroshiCyan,
                        RoundedCornerShape(14.dp),
                    )
                    .padding(12.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Text(
                        text = "${if (arc.verifiedReceipt) copy.shaVerifiedReceipt else copy.beamingStatus} · ${arc.payloadLabel}",
                        color = if (arc.verifiedReceipt) GazeDropPalette.SignalEmerald else GazeDropPalette.KiroshiCyan,
                        fontSize = 14.sp,
                        fontWeight = FontWeight.Bold,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    Text(
                        text = String.format(Locale.US, "%.1f MB/s · %d%%", arc.speedMbps, (arc.progress * 100).toInt()),
                        color = GazeDropPalette.SophonAmber,
                        fontSize = 14.sp,
                        fontFamily = FontFamily.Monospace,
                    )
                }
                Box(
                    modifier = Modifier
                        .fillMaxWidth()
                        .height(6.dp)
                        .clip(RoundedCornerShape(4.dp))
                        .background(Color(0x33FFFFFF)),
                ) {
                    Box(
                        modifier = Modifier
                            .fillMaxWidth(arc.progress.coerceIn(0.04f, 1f))
                            .fillMaxHeight()
                            .clip(RoundedCornerShape(4.dp))
                            .background(
                                Brush.horizontalGradient(listOf(GazeDropPalette.KiroshiCyan, GazeDropPalette.SophonAmber)),
                            ),
                    )
                }
                if (arc.completedSha256.isNotBlank()) {
                    Text(
                        text = "SHA-256: ${arc.completedSha256.take(32)}…",
                        color = GazeDropPalette.TextMuted,
                        fontSize = 14.sp,
                        fontFamily = FontFamily.Monospace,
                    )
                }
            }
        }

        // Compact Recent Receipts Strip
        if (state.transfers.isNotEmpty()) {
            val latest = state.transfers.first()
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(12.dp))
                    .background(GazeDropPalette.CardGlass)
                    .padding(horizontal = 12.dp, vertical = 8.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(
                    text = "${copy.recentTransfersTitle}: ${latest.filename} (${formatByteSize(latest.totalBytes)})",
                    color = GazeDropPalette.TextSecondary,
                    fontSize = 14.sp,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                Text(
                    text = if (latest.sha256Verified) "SHA-256 ✓" else latest.status,
                    color = GazeDropPalette.SignalEmerald,
                    fontSize = 14.sp,
                    fontWeight = FontWeight.Bold,
                    fontFamily = FontFamily.Monospace,
                )
            }
        }
    }
}

@Composable
private fun CapsuleComposerSection(
    state: GazeDropUiState,
    copy: GazeDropCopy,
    locked: Boolean,
    controller: GazeDropController,
) {
    val draft = state.capsuleDraft

    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        SpatialActionPill(
            label = if (draft.isPackingFromMac) copy.packingFromMac else copy.packFromMac,
            accent = GazeDropPalette.KiroshiCyan,
            filled = false,
            enabled = !draft.isPackingFromMac && state.daemonState == DaemonConnectionState.CONNECTED,
            onClick = controller::packLiveContextFromMac,
        )
        if (draft.packedLiveFromMac) {
            Text(
                text = "✓ ${draft.repoName}@${draft.branch}",
                color = GazeDropPalette.SignalEmerald,
                fontSize = 14.sp,
                fontWeight = FontWeight.SemiBold,
                fontFamily = FontFamily.Monospace,
            )
        }
    }

    if (draft.gitDiffStat.isNotBlank()) {
        Text(
            text = draft.gitDiffStat,
            color = GazeDropPalette.TextSecondary,
            fontSize = 14.sp,
            fontFamily = FontFamily.Monospace,
            maxLines = 2,
            overflow = TextOverflow.Ellipsis,
        )
    }

    CyberTextField(
        label = copy.summaryFieldLabel,
        value = draft.summary,
        onValueChange = { v -> controller.updateCapsuleDraft { it.copy(summary = v) } },
        placeholder = if (state.locale == AppLocale.ZH_CN) "输入当前改动摘要或点击上方自动采集…" else "Enter context summary or pack live from Mac…",
    )

    CyberTextField(
        label = copy.promptIntentLabel,
        value = draft.promptIntent,
        onValueChange = { v -> controller.updateCapsuleDraft { it.copy(promptIntent = v) } },
        placeholder = if (state.locale == AppLocale.ZH_CN) "例如：请接手审查这段 PR diff 并补全边界测试" else "e.g. Review this diff and add edge-case unit tests",
    )

    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(text = copy.targetAgentLabel, color = GazeDropPalette.TextMuted, fontSize = 14.sp)
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            COMPOSER_AGENTS.forEach { (key, label) ->
                val active = draft.targetAgent == key
                Box(
                    modifier = Modifier
                        .heightIn(min = 48.dp)
                        .clip(RoundedCornerShape(GazeDropTokens.PillRadius))
                        .background(if (active) GazeDropPalette.SophonAmber.copy(alpha = 0.22f) else GazeDropPalette.CardGlass)
                        .border(
                            1.dp,
                            if (active) GazeDropPalette.SophonAmber else GazeDropPalette.BorderSubtle,
                            RoundedCornerShape(GazeDropTokens.PillRadius),
                        )
                        .clickable(role = Role.Button) { controller.updateCapsuleDraft { it.copy(targetAgent = key) } }
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    contentAlignment = Alignment.Center,
                ) {
                    Text(
                        text = label,
                        color = if (active) GazeDropPalette.SophonAmber else GazeDropPalette.TextSecondary,
                        fontSize = 14.sp,
                        fontWeight = if (active) FontWeight.Bold else FontWeight.Medium,
                    )
                }
            }
        }
    }

    SpatialActionPill(
        label = copy.beamCapsuleCta,
        accent = GazeDropPalette.SophonAmber,
        filled = true,
        enabled = locked,
        onClick = controller::beamActivePayload,
        modifier = Modifier.fillMaxWidth(),
    )
    Text(text = copy.pinchToBeamHint, color = GazeDropPalette.TextMuted, fontSize = 14.sp)
}

@Composable
private fun ScreenshotsSection(
    state: GazeDropUiState,
    copy: GazeDropCopy,
    locked: Boolean,
    controller: GazeDropController,
) {
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = "${copy.tabScreenshots} (${state.screenshots.size})",
            color = GazeDropPalette.TextPrimary,
            fontSize = 15.sp,
            fontWeight = FontWeight.SemiBold,
        )
        CompactHeaderChip(
            label = copy.refreshScreenshotsCta,
            accent = GazeDropPalette.KiroshiCyan,
            filled = false,
            onClick = controller::refreshLocalMedia,
        )
    }

    if (state.screenshots.isEmpty()) {
        Text(
            text = copy.noScreenshotsHint,
            color = GazeDropPalette.TextSecondary,
            fontSize = 14.sp,
        )
    } else {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            state.screenshots.take(6).forEach { shot ->
                val selected = shot.id == state.selectedScreenshotId
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = 52.dp)
                        .clip(RoundedCornerShape(12.dp))
                        .background(if (selected) GazeDropPalette.CardSelected else GazeDropPalette.CardGlass)
                        .border(
                            1.2.dp,
                            if (selected) GazeDropPalette.KiroshiCyan else GazeDropPalette.BorderSubtle,
                            RoundedCornerShape(12.dp),
                        )
                        .clickable(role = Role.Button) { controller.selectScreenshot(shot.id) }
                        .padding(horizontal = 12.dp, vertical = 10.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = shot.displayName,
                        color = GazeDropPalette.TextPrimary,
                        fontSize = 14.sp,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f),
                    )
                    Text(
                        text = formatByteSize(shot.sizeBytes),
                        color = GazeDropPalette.KiroshiCyan,
                        fontSize = 14.sp,
                        fontFamily = FontFamily.Monospace,
                    )
                }
            }
        }
    }

    SpatialActionPill(
        label = copy.beamScreenshotCta,
        accent = GazeDropPalette.KiroshiCyan,
        filled = true,
        enabled = locked && state.screenshots.isNotEmpty(),
        onClick = controller::beamActivePayload,
        modifier = Modifier.fillMaxWidth(),
    )
}

@Composable
private fun FileAndClipboardSection(
    state: GazeDropUiState,
    copy: GazeDropCopy,
    locked: Boolean,
    controller: GazeDropController,
) {
    // Local File SAF Picker
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        SpatialActionPill(
            label = copy.pickLocalFileCta,
            accent = GazeDropPalette.KiroshiCyan,
            filled = false,
            onClick = controller::requestPickLocalFile,
            modifier = Modifier.weight(1f),
        )
        SpatialActionPill(
            label = copy.beamFileCta,
            accent = GazeDropPalette.KiroshiCyan,
            filled = true,
            enabled = locked && state.pickedFile != null,
            onClick = controller::beamActivePayload,
            modifier = Modifier.weight(1f),
        )
    }

    val picked = state.pickedFile
    Text(
        text = if (picked != null) {
            "📄 ${picked.displayName} (${formatByteSize(picked.sizeBytes)} · ${picked.mimeType})"
        } else {
            copy.noFilePickedHint
        },
        color = if (picked != null) GazeDropPalette.TextPrimary else GazeDropPalette.TextMuted,
        fontSize = 14.sp,
    )

    // Require Consent Gate toggle for file beams
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .heightIn(min = 52.dp)
            .clip(RoundedCornerShape(12.dp))
            .background(GazeDropPalette.CardGlass)
            .clickable(role = Role.Button) { controller.setRequireReceiverConsentOnFile(!state.requireReceiverConsentOnFile) }
            .padding(horizontal = 12.dp, vertical = 10.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(
            text = copy.requireConsentToggle,
            color = GazeDropPalette.TextSecondary,
            fontSize = 14.sp,
        )
        Text(
            text = if (state.requireReceiverConsentOnFile) "ON" else "OFF",
            color = if (state.requireReceiverConsentOnFile) GazeDropPalette.SophonAmber else GazeDropPalette.TextMuted,
            fontSize = 14.sp,
            fontWeight = FontWeight.Bold,
            fontFamily = FontFamily.Monospace,
        )
    }

    // Clipboard quick beam
    Column(
        modifier = Modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(14.dp))
            .background(GazeDropPalette.CardGlass)
            .border(1.dp, GazeDropPalette.BorderSubtle, RoundedCornerShape(14.dp))
            .padding(12.dp),
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Text(
            text = state.clipboardPreview.ifBlank { copy.clipboardEmptyHint },
            color = if (state.clipboardPreview.isNotBlank()) GazeDropPalette.TextPrimary else GazeDropPalette.TextMuted,
            fontSize = 14.sp,
            maxLines = 3,
            overflow = TextOverflow.Ellipsis,
        )
        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
            SpatialActionPill(
                label = copy.readClipboardCta,
                accent = GazeDropPalette.TextSecondary,
                filled = false,
                onClick = controller::refreshClipboard,
                modifier = Modifier.weight(1f),
            )
            SpatialActionPill(
                label = copy.beamClipboardCta,
                accent = GazeDropPalette.SophonAmber,
                filled = true,
                enabled = locked && state.clipboardPreview.isNotBlank(),
                onClick = controller::beamClipboardNow,
                modifier = Modifier.weight(1.2f),
            )
        }
    }
}

@Composable
private fun KiroshiScannerSection(
    state: GazeDropUiState,
    copy: GazeDropCopy,
    locked: Boolean,
    controller: GazeDropController,
) {
    Text(
        text = copy.kiroshiScanTitle,
        color = GazeDropPalette.KiroshiCyan,
        fontSize = 15.sp,
        fontWeight = FontWeight.Bold,
        fontFamily = FontFamily.Monospace,
    )

    CyberTextField(
        label = copy.kiroshiScanHintLabel,
        value = state.scanHintInput,
        onValueChange = controller::updateScanHint,
        placeholder = if (state.locale == AppLocale.ZH_CN) "例如：识别设备型号、路由标签或代码报错" else "e.g. hardware model, QR label, or terminal error",
    )

    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        SpatialActionPill(
            label = if (state.scanInProgress) copy.kiroshiScanning else copy.kiroshiScanCameraCta,
            accent = GazeDropPalette.KiroshiCyan,
            filled = true,
            enabled = !state.scanInProgress,
            onClick = controller::captureCameraAndScan,
            modifier = Modifier.weight(1f),
        )
        SpatialActionPill(
            label = copy.kiroshiScanShotCta,
            accent = GazeDropPalette.HoloViolet,
            filled = false,
            enabled = !state.scanInProgress && state.screenshots.isNotEmpty(),
            onClick = controller::scanSelectedScreenshot,
            modifier = Modifier.weight(1f),
        )
    }

    AnimatedContent(
        targetState = state.latestScanResult,
        transitionSpec = {
            (fadeIn(spring(stiffness = Spring.StiffnessMediumLow)) +
                scaleIn(initialScale = 0.96f, animationSpec = spring(dampingRatio = Spring.DampingRatioNoBouncy)))
                .togetherWith(fadeOut(tween(150)))
        },
        label = "kiroshi-dossier-transition",
    ) { scan ->
        if (scan == null) {
            Text(
                text = state.scanError ?: copy.kiroshiNoResultHint,
                color = if (state.scanError != null) GazeDropPalette.AlertCrimson else GazeDropPalette.TextSecondary,
                fontSize = 14.sp,
            )
        } else {
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(14.dp))
                    .background(GazeDropPalette.CardSelected)
                    .border(1.5.dp, GazeDropPalette.BorderAmber, RoundedCornerShape(14.dp))
                    .padding(14.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                ) {
                    Text(
                        text = scan.entityName,
                        color = GazeDropPalette.SophonAmber,
                        fontSize = 16.sp,
                        fontWeight = FontWeight.Bold,
                    )
                    Text(
                        text = "${scan.category} · ${(scan.confidence * 100).toInt()}%",
                        color = GazeDropPalette.KiroshiCyan,
                        fontSize = 14.sp,
                        fontFamily = FontFamily.Monospace,
                    )
                }
                Text(text = scan.summary, color = GazeDropPalette.TextPrimary, fontSize = 14.sp)
                scan.specs.take(4).forEach { sp ->
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                    ) {
                        Text(text = sp.label, color = GazeDropPalette.TextMuted, fontSize = 14.sp)
                        Text(text = sp.value, color = GazeDropPalette.TextSecondary, fontSize = 14.sp, fontFamily = FontFamily.Monospace)
                    }
                }
                if (scan.loreTags.isNotEmpty()) {
                    Text(
                        text = scan.loreTags.joinToString("  ") { "#$it" },
                        color = GazeDropPalette.KiroshiCyan,
                        fontSize = 14.sp,
                        fontFamily = FontFamily.Monospace,
                    )
                }
                SpatialActionPill(
                    label = copy.kiroshiBeamDossierCta,
                    accent = GazeDropPalette.SophonAmber,
                    filled = true,
                    enabled = locked,
                    onClick = controller::beamLatestScanDossier,
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        }
    }
}

@Composable
private fun CyberTextField(
    label: String,
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(text = label, color = GazeDropPalette.TextMuted, fontSize = 14.sp)
        Box(
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(12.dp))
                .background(Color(0xC8060E1B))
                .border(1.dp, GazeDropPalette.BorderSubtle, RoundedCornerShape(12.dp))
                .padding(horizontal = 12.dp, vertical = 10.dp),
        ) {
            if (value.isEmpty()) {
                Text(text = placeholder, color = GazeDropPalette.TextMuted, fontSize = 14.sp)
            }
            BasicTextField(
                value = value,
                onValueChange = onValueChange,
                textStyle = TextStyle(
                    color = GazeDropPalette.TextPrimary,
                    fontSize = 15.sp,
                ),
                cursorBrush = SolidColor(GazeDropPalette.KiroshiCyan),
                modifier = Modifier.fillMaxWidth(),
            )
        }
    }
}
