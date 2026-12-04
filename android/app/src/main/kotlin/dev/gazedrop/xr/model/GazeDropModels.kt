package dev.gazedrop.xr.model

import android.net.Uri
import kotlinx.serialization.Serializable

enum class AppLocale(val code: String) {
    ZH_CN("zh-CN"),
    EN("en"),
}

enum class DeviceKind(val wireValue: String) {
    PICO_SPACE_PRO("pico-space-pro"),
    MAC("mac"),
    LINUX("linux"),
    WINDOWS("windows"),
    UNKNOWN("unknown"),
    ;

    companion object {
        fun fromWire(value: String?): DeviceKind = when (value?.trim()?.lowercase()) {
            "pico-space-pro", "pico", "spacepro", "space-pro", "headset" -> PICO_SPACE_PRO
            "mac", "macos", "darwin" -> MAC
            "linux" -> LINUX
            "windows", "win" -> WINDOWS
            else -> UNKNOWN
        }
    }
}

enum class DaemonConnectionState {
    CONNECTING,
    CONNECTED,
    LAN_ONLY,
}

enum class GazeLockPhase {
    IDLE,
    DWELLING,
    HANDSHAKING,
    LOCKED,
    ERROR,
}

enum class BeamSourceTab {
    CAPSULE,
    SCREENSHOTS,
    FILE_CLIPBOARD,
    KIROSHI_SCAN,
}

@Serializable
data class KiroshiScanSpec(
    val label: String = "",
    val value: String = "",
)

@Serializable
data class KiroshiScanResult(
    val id: String = "",
    val entityName: String = "",
    val category: String = "",
    val confidence: Double = 0.0,
    val summary: String = "",
    val specs: List<KiroshiScanSpec> = emptyList(),
    val loreTags: List<String> = emptyList(),
    val detectedText: String = "",
    val suggestedActions: List<String> = emptyList(),
    val analyzerBackend: String = "",
)

@Serializable
data class ActiveAgentInfo(
    val name: String,
    val displayName: String,
    val status: String = "active",
    val repoName: String = "",
    val branch: String = "",
)

@Serializable
data class IdentityCard(
    val peerId: String,
    val displayName: String,
    val deviceKind: String = "mac",
    val avatarColor: String = "#00F0FF",
    val hostname: String = "",
    val addresses: List<String> = emptyList(),
    val port: Int = 9499,
    val activeAgents: List<ActiveAgentInfo> = emptyList(),
    val capabilities: List<String> = listOf("file_beam", "context_capsule", "agent_dispatch"),
    val protocolVersion: String = "1",
    val lastSeen: String = "",
    val source: String = "mdns",
    val isCompanionHost: Boolean = false,
) {
    val kindEnum: DeviceKind get() = DeviceKind.fromWire(deviceKind)

    fun primaryTargetUrl(companionFallbackUrl: String = DEFAULT_COMPANION_URL): String {
        if (isCompanionHost) return companionFallbackUrl
        val preferredHost = addresses.firstOrNull { it.isNotBlank() && !it.contains(':') }
            ?: addresses.firstOrNull { it.isNotBlank() }
            ?: hostname.takeIf { it.isNotBlank() }
            ?: return companionFallbackUrl
        val formattedHost = if (preferredHost.contains(':') && !preferredHost.startsWith("[")) {
            "[$preferredHost]"
        } else {
            preferredHost
        }
        val effectivePort = if (port in 1..65535) port else 9499
        return "http://$formattedHost:$effectivePort"
    }

    companion object {
        const val DEFAULT_COMPANION_URL = "http://127.0.0.1:9499"
    }
}

@Serializable
data class GazeSession(
    val sessionId: String,
    val peerId: String,
    val peerName: String,
    val peerKind: String = "mac",
    val targetUrl: String = "",
    val sigil: String,
    val sigilSymbols: List<String> = emptyList(),
    val sigilNames: List<String> = emptyList(),
    val sigilFingerprint: String = "",
    val status: String = "locked",
    val createdAt: String = "",
    val expiresAt: String = "",
    val sessionToken: String = "",
)

@Serializable
data class CapsuleSender(
    val peerId: String = "",
    val displayName: String = "",
    val deviceKind: String = "mac",
    val avatarColor: String = "#00F0FF",
    val sigil: String = "",
)

@Serializable
data class ContextCapsule(
    val version: String = "1.0",
    val id: String = "",
    val sender: CapsuleSender = CapsuleSender(),
    val repoName: String = "",
    val branch: String = "",
    val gitDiffStat: String = "",
    val summary: String = "",
    val keyFiles: List<String> = emptyList(),
    val fileExcerpts: Map<String, String> = emptyMap(),
    val promptIntent: String = "",
    val targetAgent: String = "",
    val redactions: Int = 0,
    val timestamp: String = "",
)

@Serializable
data class TransferRecord(
    val transferId: String,
    val direction: String = "send",
    val kind: String = "file",
    val peerId: String = "",
    val peerName: String = "",
    val sessionId: String = "",
    val sigil: String = "",
    val filename: String = "",
    val mimeType: String = "application/octet-stream",
    val bytesSent: Long = 0L,
    val totalBytes: Long = 0L,
    val percent: Double = 0.0,
    val speedBps: Double = 0.0,
    val sha256: String = "",
    val sha256Verified: Boolean = false,
    val savedPath: String = "",
    val status: String = "pending",
    val recipientDecision: String? = null,
    val error: String = "",
    val startedAt: String = "",
    val completedAt: String = "",
    val receiptCheck: String? = null,
)

@Serializable
data class InboxItem(
    val id: String,
    val kind: String = "capsule",
    val status: String = "pending_approval",
    val sessionId: String = "",
    val sigil: String = "",
    val sigilSymbols: List<String> = emptyList(),
    val sender: CapsuleSender = CapsuleSender(),
    val capsule: ContextCapsule? = null,
    val transfer: TransferRecord? = null,
    val savedPath: String = "",
    val dispatchedAgent: String = "",
    val handoffPath: String = "",
    val dispatchNote: String = "",
    val rejectReason: String = "",
    val receivedAt: String = "",
    val decidedAt: String = "",
    val isLocalHeadsetInbox: Boolean = false,
    val capsuleId: String = "",
    val sigilNames: List<String> = emptyList(),
)

data class LocalScreenshotItem(
    val id: String,
    val displayName: String,
    val mimeType: String,
    val sizeBytes: Long,
    val contentUri: Uri? = null,
    val filePath: String? = null,
    val modifiedEpochSec: Long = 0L,
)

data class PickedLocalFile(
    val displayName: String,
    val mimeType: String,
    val sizeBytes: Long,
    val uri: Uri,
)

data class RadarPeerPlacement(
    val peer: IdentityCard,
    val angleRad: Float,
    val radiusFrac: Float,
    val normX: Float,
    val normY: Float,
    val worldX: Float,
    val worldY: Float,
    val worldZ: Float,
    val session: GazeSession?,
    val isSelected: Boolean,
    val isLocked: Boolean,
)

data class SpatialTrackingSnapshot(
    val eyeTrackingActive: Boolean = false,
    val handTrackingActive: Boolean = false,
    val hmdTrackingActive: Boolean = false,
    val controllerConnected: Boolean = false,
    val pinchStrength: Float = 0f,
    val pinchCommitted: Boolean = false,
    val gazePointNormX: Float = 0.5f,
    val gazePointNormY: Float = 0.5f,
    val headYawDeg: Float = 0f,
    val headPitchDeg: Float = 0f,
    val spatialMlHookStatus: String = "SpatialML Face/Pose Hook Ready",
    val fullSpaceActive: Boolean = false,
)

data class CapsuleComposerDraft(
    val repoName: String = "",
    val branch: String = "",
    val gitDiffStat: String = "",
    val summary: String = "",
    val keyFilesText: String = "",
    val promptIntent: String = "",
    val targetAgent: String = "claude-code",
    val redactions: Int = 0,
    val isPackingFromMac: Boolean = false,
    val packedLiveFromMac: Boolean = false,
)

data class GazeDropUiState(
    val locale: AppLocale = AppLocale.ZH_CN,
    val selfCard: IdentityCard = IdentityCard(
        peerId = "spacepro-local",
        displayName = "PICO Space Pro",
        deviceKind = "pico-space-pro",
        avatarColor = "#00F0FF",
        port = 9498,
        source = "self",
    ),
    val companionUrl: String = IdentityCard.DEFAULT_COMPANION_URL,
    val daemonState: DaemonConnectionState = DaemonConnectionState.CONNECTING,
    val nsdScanning: Boolean = false,
    val localReceiverPort: Int? = null,
    val peers: List<RadarPeerPlacement> = emptyList(),
    val selectedPeerId: String? = null,
    val dwellingPeerId: String? = null,
    val dwellProgress: Float = 0f,
    val lockPhase: GazeLockPhase = GazeLockPhase.IDLE,
    val lockError: String? = null,
    val sessions: Map<String, GazeSession> = emptyMap(),
    val incomingSessions: List<GazeSession> = emptyList(),
    val confirmedSessionId: String? = null,
    val savedTunnelPeerId: String? = null,
    val pendingDecisions: Set<String> = emptySet(),
    val activeBeamTab: BeamSourceTab = BeamSourceTab.FILE_CLIPBOARD,
    val capsuleDraft: CapsuleComposerDraft = CapsuleComposerDraft(),
    val screenshots: List<LocalScreenshotItem> = emptyList(),
    val selectedScreenshotId: String? = null,
    val pickedFile: PickedLocalFile? = null,
    val composingExcerpt: Boolean = false,
    val excerptDraft: ExcerptDraft = ExcerptDraft(),
    val systemShareRevision: Long = 0,
    val clipboardPreview: String = "",
    val requireReceiverConsentOnFile: Boolean = true,
    val currentAttemptId: String? = null,
    val outgoingDeliveries: List<OutgoingDelivery> = emptyList(),
    val transfers: List<TransferRecord> = emptyList(),
    val incomingProgress: List<IncomingFileProgress> = emptyList(),
    val inbox: List<InboxItem> = emptyList(),
    val selectedDispatchAgent: String = "claude-code",
    val tracking: SpatialTrackingSnapshot = SpatialTrackingSnapshot(),
    val bannerMessage: String? = null,
    val bannerIsError: Boolean = false,
    val deepLinkPendingPeer: String? = null,
    val scanInProgress: Boolean = false,
    val scanHintInput: String = "",
    val latestScanResult: KiroshiScanResult? = null,
    val scanError: String? = null,
    val capsuleWindowOpen: Boolean = false,
) {
    val selectedPeer: RadarPeerPlacement?
        get() = peers.firstOrNull { it.peer.peerId == selectedPeerId }
            ?: peers.firstOrNull()?.takeIf { systemShareRevision == 0L }

    val activeSessionForSelected: GazeSession?
        get() = selectedPeer?.let { sessions[it.peer.peerId] }

    val currentOutgoing: OutgoingDelivery?
        get() = outgoingDeliveries.firstOrNull { it.attemptId == currentAttemptId }

    val isUploading: Boolean
        get() = outgoingDeliveries.any { it.isUploading }

    val outgoingHistory: List<OutgoingDelivery>
        get() {
            val older = transfers.filter { record ->
                record.direction == "send" && outgoingDeliveries.none { it.matchesHistory(record) }
            }
            return outgoingDeliveries + older.map { it.toOutgoingHistory() }
        }

    internal fun updateOutgoing(attemptId: String, change: (OutgoingDelivery) -> OutgoingDelivery) = copy(
        outgoingDeliveries = outgoingDeliveries.map { if (it.attemptId == attemptId) change(it) else it }
            .filterIndexed { index, delivery -> index < 64 || delivery.awaitsDecision },
    )

    internal fun startOutgoing(delivery: OutgoingDelivery): GazeDropUiState = copy(
        currentAttemptId = delivery.attemptId,
        outgoingDeliveries = listOf(delivery) + outgoingDeliveries.map { it.copy(canRetry = false) }
            .filterIndexed { index, prior -> index < 63 || prior.awaitsDecision },
        bannerMessage = null, bannerIsError = false,
    )

    internal fun clearOutgoingFocus() = copy(
        currentAttemptId = null,
        outgoingDeliveries = outgoingDeliveries.map { if (it.canRetry) it.copy(canRetry = false) else it },
    )

    fun beginSystemShare() = clearOutgoingFocus().copy(
        systemShareRevision = systemShareRevision + 1,
        pickedFile = null,
        composingExcerpt = false,
        excerptDraft = ExcerptDraft(),
        selectedPeerId = null,
        peers = peers.map { it.copy(isSelected = false) },
        confirmedSessionId = null,
        deepLinkPendingPeer = null,
        lockPhase = GazeLockPhase.IDLE,
        bannerMessage = null,
        bannerIsError = false,
    )

    val pendingConsentItems: List<InboxItem>
        get() = inbox.filter { it.status == "pending_approval" }

    val activeConsentItem: InboxItem?
        get() = pendingConsentItems.firstOrNull()
}
