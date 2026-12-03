package dev.gazedrop.xr.ui

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.pico.spatial.ui.design.Text
import com.pico.spatial.ui.platform.containers.LocalSpatialNavigator
import dev.gazedrop.xr.graphics.KiroshiRadarOpticsLayer
import dev.gazedrop.xr.i18n.GazeDropStrings
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.state.GazeDropController
import dev.gazedrop.xr.ui.theme.GazeDropPalette
import dev.gazedrop.xr.ui.theme.GazeDropTokens
import kotlin.math.roundToInt
import kotlinx.coroutines.launch

/**
 * Full Space Mixed Reality Stage (`GazeDropSophonStage`) for PICO Space Pro:
 * - Transparent VST passthrough with Eye Gaze / Head Ray / 6DoF Controller Look-to-Lock
 * - Floating holographic peer beacons across FOV with live 1.0s Kiroshi Lock Ring + Cyber-Sigil
 * - Hand-pinch or trigger commits active file/screenshot/Agent Capsule beam
 * - Floating +40dp Z Holographic Consent Gate elevates cleanly over passthrough
 */
@Composable
fun GazeDropSophonStageScreen(
    controller: GazeDropController,
    modifier: Modifier = Modifier,
) {
    val state by controller.state.collectAsState()
    val copy = GazeDropStrings.of(state.locale)
    val navigator = LocalSpatialNavigator.current
    val scope = rememberCoroutineScope()

    val infinite = rememberInfiniteTransition(label = "stage-optics")
    val timeSec by infinite.animateFloat(
        initialValue = 0f,
        targetValue = 60f,
        animationSpec = infiniteRepeatable(tween(60_000, easing = LinearEasing), RepeatMode.Restart),
        label = "stage-time",
    )

    DisposableEffect(controller) {
        controller.startFullSpaceTracking()
        onDispose { controller.stopFullSpaceTracking() }
    }

    Box(
        modifier = modifier
            .fillMaxSize()
            .padding(24.dp),
    ) {
        // Floating VST Kiroshi Lock Ring + Neon Sophon Beam Arc overlay
        val targetPeer = state.selectedPeer
        val lockOffset = targetPeer?.let { Offset(it.normX, it.normY * 0.78f) }

        KiroshiRadarOpticsLayer(
            timeSec = timeSec,
            lockTargetNormalized = lockOffset,
            lockProgress = state.dwellProgress,
            isLocked = targetPeer?.isLocked == true,
            beamActive = state.beamArc.active,
            beamTargetNormalized = lockOffset,
            beamProgress = state.beamArc.progress,
            modifier = Modifier.fillMaxSize(),
        )

        // Spatial floating peer beacons across the MR FOV
        BoxWithConstraints(
            modifier = Modifier
                .fillMaxSize()
                .padding(bottom = 170.dp),
        ) {
            val maxW = constraints.maxWidth.toFloat()
            val maxH = constraints.maxHeight.toFloat()
            val density = LocalDensity.current
            val halfWPx = with(density) { 118.dp.roundToPx() }
            val halfHPx = with(density) { 48.dp.roundToPx() }
            val padPx = with(density) { 16.dp.roundToPx() }

            state.peers.forEach { placement ->
                val px = (placement.normX * maxW).roundToInt() - halfWPx
                val py = (placement.normY * 0.78f * maxH).roundToInt() - halfHPx
                val accent = GazeDropPalette.parseHexOrDefault(placement.peer.avatarColor)

                Column(
                    modifier = Modifier
                        .offset {
                            IntOffset(
                                x = px.coerceIn(padPx, (maxW.toInt() - halfWPx * 2 - padPx).coerceAtLeast(padPx)),
                                y = py.coerceIn(padPx, (maxH.toInt() - halfHPx * 2 - padPx).coerceAtLeast(padPx)),
                            )
                        }
                        .widthIn(min = 210.dp, max = 260.dp)
                        .clip(RoundedCornerShape(GazeDropTokens.InnerRadius))
                        .background(GazeDropPalette.PanelGlass)
                        .border(
                            BorderStroke(
                                width = if (placement.isLocked) 2.dp else 1.2.dp,
                                color = if (placement.isLocked) GazeDropPalette.SophonAmber else accent,
                            ),
                            RoundedCornerShape(GazeDropTokens.InnerRadius),
                        )
                        .clickable(role = Role.Button) {
                            if (placement.isLocked) {
                                controller.selectPeer(placement.peer.peerId)
                            } else {
                                controller.startGazeDwell(placement.peer.peerId)
                            }
                        }
                        .padding(12.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    Text(
                        text = placement.peer.displayName,
                        color = GazeDropPalette.TextPrimary,
                        fontSize = 16.sp,
                        fontWeight = FontWeight.Bold,
                    )
                    Text(
                        text = if (placement.isLocked) {
                            val prefix = if (state.locale == AppLocale.ZH_CN) "已锁定" else "LOCKED"
                            "$prefix · ${placement.session?.sigil.orEmpty()}"
                        } else {
                            copy.deviceKindLabel(placement.peer.kindEnum)
                        },
                        color = if (placement.isLocked) GazeDropPalette.SophonAmber else accent,
                        fontSize = 14.sp,
                        fontFamily = FontFamily.Monospace,
                    )
                    if (placement.peer.activeAgents.isNotEmpty()) {
                        Text(
                            text = placement.peer.activeAgents.joinToString(" · ") { it.displayName },
                            color = GazeDropPalette.KiroshiCyan,
                            fontSize = 14.sp,
                        )
                    }
                }
            }
        }

        // Bottom ergonomic MR command dock
        Column(
            modifier = Modifier
                .align(Alignment.BottomCenter)
                .fillMaxWidth(0.92f)
                .clip(RoundedCornerShape(GazeDropTokens.OuterRadius))
                .background(GazeDropPalette.PanelGlass)
                .border(BorderStroke(1.5.dp, GazeDropPalette.BorderBright), RoundedCornerShape(GazeDropTokens.OuterRadius))
                .padding(18.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(modifier = Modifier.weight(1f)) {
                    Text(
                        text = copy.stageHeader,
                        color = GazeDropPalette.KiroshiCyan,
                        fontSize = 18.sp,
                        fontWeight = FontWeight.Bold,
                        fontFamily = FontFamily.Monospace,
                    )
                    Text(
                        text = "Eye=${state.tracking.eyeTrackingActive} · Hand=${state.tracking.handTrackingActive} · Ctrl=${state.tracking.controllerConnected} · ${state.tracking.spatialMlHookStatus}",
                        color = GazeDropPalette.TextSecondary,
                        fontSize = 14.sp,
                        fontFamily = FontFamily.Monospace,
                    )
                }

                SpatialActionPill(
                    label = copy.exitFullSpace,
                    accent = GazeDropPalette.SophonAmber,
                    filled = true,
                    onClick = {
                        controller.stopFullSpaceTracking()
                        scope.launch { runCatching { navigator.closeStage() } }
                    },
                )
            }

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                SpatialActionPill(
                    label = copy.lookToLockAction,
                    accent = GazeDropPalette.KiroshiCyan,
                    filled = false,
                    onClick = { controller.lockPeerNow() },
                    modifier = Modifier.weight(1f),
                )
                SpatialActionPill(
                    label = copy.stagePinAnchorBtn,
                    accent = GazeDropPalette.KiroshiCyan,
                    filled = false,
                    onClick = { controller.pinSelectedPeerAnchor() },
                    modifier = Modifier.weight(1f),
                )
                SpatialActionPill(
                    label = copy.kiroshiScanCameraCta,
                    accent = GazeDropPalette.HoloViolet,
                    filled = false,
                    onClick = { controller.captureCameraAndScan() },
                    modifier = Modifier.weight(1f),
                )
                SpatialActionPill(
                    label = copy.stageBeamNowBtn,
                    accent = GazeDropPalette.SophonAmber,
                    filled = true,
                    enabled = state.activeSessionForSelected != null,
                    onClick = { controller.beamActivePayload() },
                    modifier = Modifier.weight(1.2f),
                )
            }
        }

        // Floating +40dp Z Holographic Consent Gate over Full Space MR Stage too!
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
