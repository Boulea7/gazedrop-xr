package dev.gazedrop.xr.ui

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.pico.spatial.ui.design.Text
import com.pico.spatial.ui.foundation.material.backgroundMaterial
import com.pico.spatial.ui.platform.Material
import com.pico.spatial.ui.platform.containers.LocalSpatialNavigator
import dev.gazedrop.xr.GAZEDROP_CAPSULE_WINDOW_ID
import dev.gazedrop.xr.i18n.GazeDropStrings
import dev.gazedrop.xr.state.GazeDropController
import dev.gazedrop.xr.ui.theme.GazeDropPalette
import dev.gazedrop.xr.ui.theme.GazeDropTokens

/**
 * Detached secondary spatial WindowContainer (`GazeDropCapsuleWindow`) for side-by-side
 * inspection of Agent Context Capsules, Kiroshi Optical Scan Dossiers, and SHA-256 transfer receipts.
 */
@Composable
fun GazeDropCapsuleInspectorWindow(
    controller: GazeDropController,
    modifier: Modifier = Modifier,
) {
    val state by controller.state.collectAsState()
    val copy = GazeDropStrings.of(state.locale)
    val navigator = LocalSpatialNavigator.current

    Column(
        modifier = modifier
            .fillMaxSize()
            .backgroundMaterial(true, Material.Thin)
            .background(GazeDropPalette.WindowGlass)
            .padding(20.dp),
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                text = copy.inspectorTitle,
                color = GazeDropPalette.KiroshiCyan,
                fontSize = 18.sp,
                fontWeight = FontWeight.Bold,
                fontFamily = FontFamily.Monospace,
            )
            SpatialActionPill(
                label = copy.closeInspectorWindow,
                accent = GazeDropPalette.SophonAmber,
                filled = false,
                onClick = {
                    controller.setCapsuleWindowOpen(false)
                    runCatching {
                        navigator.closeWindowContainer(GAZEDROP_CAPSULE_WINDOW_ID, GAZEDROP_CAPSULE_WINDOW_ID)
                    }
                },
            )
        }

        Column(
            modifier = Modifier
                .weight(1f)
                .verticalScroll(rememberScrollState()),
            verticalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            // Active Capsule Draft or latest inbox capsule
            val capDraft = state.capsuleDraft
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(GazeDropTokens.InnerRadius))
                    .background(GazeDropPalette.PanelGlass)
                    .border(BorderStroke(1.dp, GazeDropPalette.BorderSubtle), RoundedCornerShape(GazeDropTokens.InnerRadius))
                    .padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = "${copy.tabCapsule} · ${capDraft.repoName.ifBlank { "workspace" }}@${capDraft.branch.ifBlank { "main" }}",
                    color = GazeDropPalette.KiroshiCyan,
                    fontSize = 16.sp,
                    fontWeight = FontWeight.Bold,
                )
                if (capDraft.gitDiffStat.isNotBlank()) {
                    Text(
                        text = capDraft.gitDiffStat,
                        color = GazeDropPalette.TextSecondary,
                        fontSize = 14.sp,
                        fontFamily = FontFamily.Monospace,
                    )
                }
                if (capDraft.summary.isNotBlank()) {
                    Text(text = capDraft.summary, color = GazeDropPalette.TextPrimary, fontSize = 15.sp)
                }
                if (capDraft.promptIntent.isNotBlank()) {
                    Text(
                        text = "${copy.promptIntentLabel}: ${capDraft.promptIntent}",
                        color = GazeDropPalette.SophonAmber,
                        fontSize = 14.sp,
                    )
                }
            }

            // Latest Kiroshi Optical Scan Dossier
            state.latestScanResult?.let { scan ->
                Column(
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(GazeDropTokens.InnerRadius))
                        .background(GazeDropPalette.PanelGlass)
                        .border(BorderStroke(1.5.dp, GazeDropPalette.BorderAmber), RoundedCornerShape(GazeDropTokens.InnerRadius))
                        .padding(16.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    Text(
                        text = "${copy.kiroshiScanTitle} · ${scan.entityName}",
                        color = GazeDropPalette.SophonAmber,
                        fontSize = 16.sp,
                        fontWeight = FontWeight.Bold,
                    )
                    Text(
                        text = "${scan.category} · ${(scan.confidence * 100).toInt()}% · ${scan.analyzerBackend}",
                        color = GazeDropPalette.KiroshiCyan,
                        fontSize = 14.sp,
                        fontFamily = FontFamily.Monospace,
                    )
                    Text(text = scan.summary, color = GazeDropPalette.TextPrimary, fontSize = 15.sp)
                    scan.specs.forEach { spec ->
                        Row(
                            modifier = Modifier.fillMaxWidth(),
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Text(text = spec.label, color = GazeDropPalette.TextMuted, fontSize = 14.sp)
                            Text(text = spec.value, color = GazeDropPalette.TextPrimary, fontSize = 14.sp, fontFamily = FontFamily.Monospace)
                        }
                    }
                    if (scan.detectedText.isNotBlank()) {
                        Text(
                            text = "OCR / QR: ${scan.detectedText}",
                            color = GazeDropPalette.SignalEmerald,
                            fontSize = 14.sp,
                            fontFamily = FontFamily.Monospace,
                        )
                    }
                }
            }

            // Recent SHA-256 Receipts
            Column(
                modifier = Modifier
                    .fillMaxWidth()
                    .clip(RoundedCornerShape(GazeDropTokens.InnerRadius))
                    .background(GazeDropPalette.PanelGlass)
                    .border(BorderStroke(1.dp, GazeDropPalette.BorderSubtle), RoundedCornerShape(GazeDropTokens.InnerRadius))
                    .padding(16.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                Text(
                    text = copy.recentTransfersTitle,
                    color = GazeDropPalette.TextPrimary,
                    fontSize = 15.sp,
                    fontWeight = FontWeight.Bold,
                )
                if (state.transfers.isEmpty()) {
                    Text(text = copy.noTransfersYet, color = GazeDropPalette.TextMuted, fontSize = 14.sp)
                } else {
                    state.transfers.take(8).forEach { rec ->
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(10.dp))
                                .background(GazeDropPalette.CardGlass)
                                .padding(10.dp),
                            horizontalArrangement = Arrangement.SpaceBetween,
                        ) {
                            Column(modifier = Modifier.weight(1f)) {
                                Text(
                                    text = "${rec.filename} → ${rec.peerName}",
                                    color = GazeDropPalette.TextPrimary,
                                    fontSize = 14.sp,
                                    fontWeight = FontWeight.SemiBold,
                                )
                                Text(
                                    text = "${formatByteSize(rec.totalBytes)} · ${rec.sigil} · ${rec.sha256.take(14)}",
                                    color = GazeDropPalette.TextMuted,
                                    fontSize = 14.sp,
                                    fontFamily = FontFamily.Monospace,
                                )
                            }
                            Text(
                                text = if (rec.sha256Verified) "SHA-256 ✓" else rec.status,
                                color = if (rec.sha256Verified) GazeDropPalette.SignalEmerald else GazeDropPalette.SophonAmber,
                                fontSize = 14.sp,
                                fontWeight = FontWeight.Bold,
                            )
                        }
                    }
                }
            }
        }
    }
}
