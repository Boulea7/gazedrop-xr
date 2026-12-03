package dev.gazedrop.xr.ui

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.pico.spatial.ui.design.Text
import com.pico.spatial.ui.foundation.layout.zOffset
import com.pico.spatial.ui.foundation.material.backgroundMaterial
import com.pico.spatial.ui.platform.Material
import dev.gazedrop.xr.i18n.GazeDropCopy
import dev.gazedrop.xr.model.InboxItem
import dev.gazedrop.xr.ui.theme.GazeDropPalette
import dev.gazedrop.xr.ui.theme.GazeDropTokens

private val DISPATCH_AGENTS = listOf(
    "claude-code" to "Claude Code",
    "codex" to "Codex",
    "antigravity" to "Antigravity",
    "persona" to "Persona",
    "buffin" to "Buffin",
)

/**
 * Floating +40dp Z Holographic Consent Gate ("Trisolaran Telepathy"):
 * Uses true PICO Spatial Compose 6.3.4 `Modifier.zOffset { 40.dp.toPx() }` so incoming
 * file beams and Agent Context Capsules physically elevate forward in 3D space for explicit
 * user verification before anything is saved or dispatched to a local AI Agent.
 */
@Composable
fun HolographicConsentGate(
    item: InboxItem?,
    pendingCount: Int,
    selectedDispatchAgent: String,
    copy: GazeDropCopy,
    onSelectAgent: (String) -> Unit,
    onSave: (InboxItem) -> Unit,
    onDispatch: (InboxItem) -> Unit,
    onReject: (InboxItem) -> Unit,
    modifier: Modifier = Modifier,
) {
    val haptics = LocalHapticFeedback.current

    AnimatedVisibility(
        visible = item != null,
        enter = fadeIn(spring(stiffness = Spring.StiffnessMediumLow)) +
            scaleIn(initialScale = 0.92f, animationSpec = spring(dampingRatio = Spring.DampingRatioNoBouncy, stiffness = Spring.StiffnessMediumLow)),
        exit = fadeOut() + scaleOut(targetScale = 0.94f),
        modifier = modifier.fillMaxSize(),
    ) {
        val current = item ?: return@AnimatedVisibility
        val isCapsule = current.kind == "capsule" || current.capsule != null
        val borderBrush = Brush.linearGradient(
            listOf(GazeDropPalette.KiroshiCyan, GazeDropPalette.SophonAmber, GazeDropPalette.KiroshiCyan),
        )

        Box(
            modifier = Modifier
                .fillMaxSize()
                .background(GazeDropPalette.ConsentBackdrop),
            contentAlignment = Alignment.Center,
        ) {
            Column(
                modifier = Modifier
                    .zOffset { GazeDropTokens.ConsentZOffset.toPx() }
                    .widthIn(min = 580.dp, max = 760.dp)
                    .clip(RoundedCornerShape(GazeDropTokens.OuterRadius))
                    .backgroundMaterial(true, Material.Thin)
                    .background(GazeDropPalette.ConsentGlass)
                    .border(BorderStroke(2.dp, borderBrush), RoundedCornerShape(GazeDropTokens.OuterRadius))
                    .padding(24.dp),
                verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                // Header badge + pending queue counter
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Text(
                        text = copy.consentGateBadge,
                        color = GazeDropPalette.SophonAmber,
                        fontSize = 14.sp,
                        fontWeight = FontWeight.Bold,
                        fontFamily = FontFamily.Monospace,
                    )
                    if (pendingCount > 1) {
                        Box(
                            modifier = Modifier
                                .clip(RoundedCornerShape(GazeDropTokens.PillRadius))
                                .background(GazeDropPalette.SophonAmber.copy(alpha = 0.18f))
                                .border(1.dp, GazeDropPalette.SophonAmber, RoundedCornerShape(GazeDropTokens.PillRadius))
                                .padding(horizontal = 12.dp, vertical = 4.dp),
                        ) {
                            Text(
                                text = copy.consentQueueCount(pendingCount),
                                color = GazeDropPalette.SophonAmber,
                                fontSize = 14.sp,
                                fontWeight = FontWeight.SemiBold,
                            )
                        }
                    }
                }

                // Title
                Text(
                    text = if (isCapsule) copy.consentGateTitleCapsule else copy.consentGateTitleFile,
                    color = GazeDropPalette.TextPrimary,
                    fontSize = 22.sp,
                    fontWeight = FontWeight.Bold,
                )

                // Sender + Verified 4-Symbol Cyber-Sigil strip
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(GazeDropTokens.InnerRadius))
                        .background(GazeDropPalette.CardGlass)
                        .border(1.dp, GazeDropPalette.BorderSubtle, RoundedCornerShape(GazeDropTokens.InnerRadius))
                        .padding(14.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(
                            text = copy.consentFromLabel,
                            color = GazeDropPalette.TextMuted,
                            fontSize = 14.sp,
                        )
                        Text(
                            text = "${current.sender.displayName.ifBlank { current.sender.peerId }} · ${current.sender.deviceKind}",
                            color = GazeDropPalette.TextPrimary,
                            fontSize = 16.sp,
                            fontWeight = FontWeight.SemiBold,
                        )
                    }
                    Column(horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(
                            text = copy.consentSigilLabel,
                            color = GazeDropPalette.TextMuted,
                            fontSize = 14.sp,
                        )
                        Text(
                            text = current.sigil.ifBlank { "◈ ⬡ △ ⌘" },
                            color = GazeDropPalette.KiroshiCyan,
                            fontSize = 20.sp,
                            fontWeight = FontWeight.Bold,
                            fontFamily = FontFamily.Monospace,
                        )
                    }
                }

                // Content summary (Capsule Repo/Diff/Prompt OR File metadata/SHA-256)
                if (current.capsule != null) {
                    val cap = current.capsule
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(GazeDropTokens.InnerRadius))
                            .background(Color(0xB8081222))
                            .border(1.dp, GazeDropPalette.BorderSubtle, RoundedCornerShape(GazeDropTokens.InnerRadius))
                            .padding(14.dp),
                        verticalArrangement = Arrangement.spacedBy(8.dp),
                    ) {
                        Text(
                            text = "${copy.consentRepoDiffLabel}: ${cap.repoName} @ ${cap.branch}",
                            color = GazeDropPalette.KiroshiCyan,
                            fontSize = 14.sp,
                            fontWeight = FontWeight.SemiBold,
                            fontFamily = FontFamily.Monospace,
                        )
                        if (cap.gitDiffStat.isNotBlank()) {
                            Text(
                                text = cap.gitDiffStat,
                                color = GazeDropPalette.TextSecondary,
                                fontSize = 14.sp,
                                maxLines = 2,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        if (cap.summary.isNotBlank()) {
                            Text(
                                text = cap.summary,
                                color = GazeDropPalette.TextPrimary,
                                fontSize = 15.sp,
                                maxLines = 3,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                        if (cap.promptIntent.isNotBlank()) {
                            Text(
                                text = "${copy.consentPromptLabel}: ${cap.promptIntent}",
                                color = GazeDropPalette.SophonAmber,
                                fontSize = 14.sp,
                                fontWeight = FontWeight.Medium,
                                maxLines = 3,
                                overflow = TextOverflow.Ellipsis,
                            )
                        }
                    }

                    // Agent dispatch selector chips
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Text(
                            text = copy.consentDispatchTarget,
                            color = GazeDropPalette.TextSecondary,
                            fontSize = 14.sp,
                        )
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                        ) {
                            DISPATCH_AGENTS.forEach { (key, label) ->
                                val active = selectedDispatchAgent == key
                                Box(
                                    modifier = Modifier
                                        .heightIn(min = 48.dp)
                                        .clip(RoundedCornerShape(GazeDropTokens.PillRadius))
                                        .background(
                                            if (active) GazeDropPalette.KiroshiCyan.copy(alpha = 0.22f) else GazeDropPalette.CardGlass,
                                        )
                                        .border(
                                            width = if (active) 1.5.dp else 1.dp,
                                            color = if (active) GazeDropPalette.KiroshiCyan else GazeDropPalette.BorderSubtle,
                                            shape = RoundedCornerShape(GazeDropTokens.PillRadius),
                                        )
                                        .clickable(role = Role.Button) { onSelectAgent(key) }
                                        .padding(horizontal = 12.dp, vertical = 10.dp),
                                    contentAlignment = Alignment.Center,
                                ) {
                                    Text(
                                        text = label,
                                        color = if (active) GazeDropPalette.KiroshiCyan else GazeDropPalette.TextSecondary,
                                        fontSize = 14.sp,
                                        fontWeight = if (active) FontWeight.Bold else FontWeight.Medium,
                                    )
                                }
                            }
                        }
                    }
                } else if (current.transfer != null) {
                    val tr = current.transfer
                    Column(
                        modifier = Modifier
                            .fillMaxWidth()
                            .clip(RoundedCornerShape(GazeDropTokens.InnerRadius))
                            .background(Color(0xB8081222))
                            .border(1.dp, GazeDropPalette.BorderSubtle, RoundedCornerShape(GazeDropTokens.InnerRadius))
                            .padding(14.dp),
                        verticalArrangement = Arrangement.spacedBy(6.dp),
                    ) {
                        Text(
                            text = tr.filename,
                            color = GazeDropPalette.TextPrimary,
                            fontSize = 17.sp,
                            fontWeight = FontWeight.Bold,
                        )
                        Text(
                            text = "${formatByteSize(tr.totalBytes)} · ${tr.mimeType}",
                            color = GazeDropPalette.TextSecondary,
                            fontSize = 14.sp,
                        )
                        if (tr.sha256.isNotBlank()) {
                            Text(
                                text = "SHA-256: ${tr.sha256.take(24)}…",
                                color = GazeDropPalette.SignalEmerald,
                                fontSize = 14.sp,
                                fontFamily = FontFamily.Monospace,
                            )
                        }
                    }
                }

                Spacer(modifier = Modifier.height(2.dp))

                // Explicit Consent Actions (with >=24dp destructive Reject separation!)
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    SpatialActionPill(
                        label = copy.consentSaveBtn,
                        accent = GazeDropPalette.KiroshiCyan,
                        filled = !isCapsule,
                        onClick = {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            onSave(current)
                        },
                        modifier = Modifier.weight(1f),
                    )
                    if (isCapsule) {
                        Spacer(modifier = Modifier.width(12.dp))
                        SpatialActionPill(
                            label = copy.consentDispatchBtn,
                            accent = GazeDropPalette.SophonAmber,
                            filled = true,
                            onClick = {
                                haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                                onDispatch(current)
                            },
                            modifier = Modifier.weight(1.15f),
                        )
                    }
                    Spacer(modifier = Modifier.width(GazeDropTokens.DestructiveGap))
                    SpatialActionPill(
                        label = copy.consentRejectBtn,
                        accent = GazeDropPalette.AlertCrimson,
                        filled = false,
                        onClick = {
                            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
                            onReject(current)
                        },
                        modifier = Modifier.widthIn(min = 112.dp),
                    )
                }
            }
        }
    }
}

@Composable
fun SpatialActionPill(
    label: String,
    accent: Color,
    filled: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    enabled: Boolean = true,
) {
    val bg = when {
        !enabled -> Color(0x441B293C)
        filled -> accent
        else -> accent.copy(alpha = 0.14f)
    }
    val fg = when {
        !enabled -> GazeDropPalette.TextMuted
        filled -> GazeDropPalette.TextOnAccent
        else -> accent
    }
    val borderColor = if (enabled) accent.copy(alpha = if (filled) 1f else 0.72f) else GazeDropPalette.BorderSubtle

    Box(
        modifier = modifier
            .heightIn(min = GazeDropTokens.MinHitTarget)
            .clip(RoundedCornerShape(GazeDropTokens.PillRadius))
            .background(bg)
            .border(BorderStroke(1.5.dp, borderColor), RoundedCornerShape(GazeDropTokens.PillRadius))
            .clickable(enabled = enabled, role = Role.Button, onClick = onClick)
            .padding(horizontal = 18.dp, vertical = 12.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = label,
            color = fg,
            fontSize = 15.sp,
            fontWeight = FontWeight.Bold,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
        )
    }
}

fun formatByteSize(bytes: Long): String {
    if (bytes < 1024L) return "$bytes B"
    val kb = bytes / 1024.0
    if (kb < 1024.0) return String.format(java.util.Locale.US, "%.1f KB", kb)
    val mb = kb / 1024.0
    if (mb < 1024.0) return String.format(java.util.Locale.US, "%.2f MB", mb)
    return String.format(java.util.Locale.US, "%.2f GB", mb / 1024.0)
}
