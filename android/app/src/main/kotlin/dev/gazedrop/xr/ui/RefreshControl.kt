package dev.gazedrop.xr.ui

import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.rotate
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import dev.gazedrop.xr.R
import dev.gazedrop.xr.ui.theme.GazeDropPalette as Colors
import dev.gazedrop.xr.ui.theme.GazeDropTokens
import dev.gazedrop.xr.ui.theme.glassSurface

/**
 * T28: how the nearby-device list should present itself given discovery state.
 * Pure so the scanning/idle/empty decision is JVM-testable.
 */
internal enum class PeerListPresentation { CONTENT, SKELETON, EMPTY }

internal fun peerListPresentation(peerCount: Int, nsdScanning: Boolean): PeerListPresentation = when {
    peerCount > 0 -> PeerListPresentation.CONTENT
    nsdScanning -> PeerListPresentation.SKELETON
    else -> PeerListPresentation.EMPTY
}

/**
 * Refresh control that reflects the live NSD scan state: while scanning the
 * icon spins and the button is disabled so a second tap cannot restart the
 * scan; idle it is a normal 64dp hit target (T27).
 */
@Composable
internal fun ScanningRefreshButton(
    scanning: Boolean,
    contentDescription: String,
    onRefresh: () -> Unit,
) {
    val transition = rememberInfiniteTransition(label = "refresh-spin")
    val angle by transition.animateFloat(
        initialValue = 0f,
        targetValue = 360f,
        animationSpec = infiniteRepeatable(
            animation = tween(durationMillis = 900, easing = LinearEasing),
            repeatMode = RepeatMode.Restart,
        ),
        label = "refresh-angle",
    )
    Box(
        Modifier.size(GazeDropTokens.MinHitTarget)
            .clip(CircleShape)
            .clickable(enabled = !scanning, role = Role.Button, onClick = onRefresh),
        contentAlignment = Alignment.Center,
    ) {
        Glyph(
            id = R.drawable.gd_refresh_cw,
            size = 22.dp,
            tint = if (scanning) Colors.Accent else Colors.Secondary,
            description = contentDescription,
            modifier = Modifier.rotate(if (scanning) angle else 0f),
        )
    }
}

/** Pulsing placeholder row shown while the first NSD scan is still running (T28). */
@Composable
internal fun PeerSkeletonRow() {
    val transition = rememberInfiniteTransition(label = "peer-skeleton")
    val alpha by transition.animateFloat(
        initialValue = 0.45f,
        targetValue = 1f,
        animationSpec = infiniteRepeatable(
            animation = tween(durationMillis = 720, easing = LinearEasing),
            repeatMode = RepeatMode.Reverse,
        ),
        label = "skeleton-alpha",
    )
    Row(
        Modifier.fillMaxWidth().heightIn(min = 68.dp)
            .glassSurface(RoundedCornerShape(14.dp)).padding(horizontal = 18.dp, vertical = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Box(Modifier.size(44.dp).clip(RoundedCornerShape(12.dp)).background(Colors.Inset.copy(alpha = alpha)))
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Box(Modifier.fillMaxWidth(0.55f).height(16.dp).clip(RoundedCornerShape(8.dp))
                .background(Colors.Inset.copy(alpha = alpha)))
            Box(Modifier.fillMaxWidth(0.35f).height(12.dp).clip(RoundedCornerShape(6.dp))
                .background(Colors.Inset.copy(alpha = alpha)))
        }
    }
}
