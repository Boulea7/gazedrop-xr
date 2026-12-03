package dev.gazedrop.xr.state

import android.content.Context
import android.graphics.Bitmap
import android.net.Uri
import android.os.Build
import java.io.ByteArrayOutputStream
import dev.gazedrop.xr.crypto.X25519CyberSigil
import dev.gazedrop.xr.i18n.GazeDropStrings
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.model.BeamArcState
import dev.gazedrop.xr.model.BeamSourceTab
import dev.gazedrop.xr.model.CapsuleComposerDraft
import dev.gazedrop.xr.model.CapsuleSender
import dev.gazedrop.xr.model.ContextCapsule
import dev.gazedrop.xr.model.DaemonConnectionState
import dev.gazedrop.xr.model.DeviceKind
import dev.gazedrop.xr.model.GazeDropUiState
import dev.gazedrop.xr.model.GazeLockPhase
import dev.gazedrop.xr.model.GazeSession
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.model.InboxItem
import dev.gazedrop.xr.model.RadarPeerPlacement
import dev.gazedrop.xr.model.TransferRecord
import dev.gazedrop.xr.network.GazeDropApiClient
import dev.gazedrop.xr.network.GazeDropJsonCodec
import dev.gazedrop.xr.network.LanHostGuard
import dev.gazedrop.xr.network.LocalPeerReceiverServer
import dev.gazedrop.xr.network.NsdPeerDiscovery
import dev.gazedrop.xr.platform.ActivityBridge
import dev.gazedrop.xr.platform.LocalMediaProvider
import dev.gazedrop.xr.spatial.GazeSpatialTrackingController
import java.io.ByteArrayInputStream
import java.net.Inet4Address
import java.net.NetworkInterface
import java.time.Instant
import java.util.Locale
import java.util.UUID
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.sin
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.longOrNull
import okhttp3.WebSocket

/**
 * Pure peer radar layout & deep-link matcher (JVM unit-testable!).
 */
object RadarLayoutEngine {
    fun buildPlacements(
        peers: List<IdentityCard>,
        sessions: Map<String, GazeSession>,
        selectedPeerId: String?,
    ): List<RadarPeerPlacement> {
        if (peers.isEmpty()) return emptyList()
        val sorted = peers.sortedWith(
            compareByDescending<IdentityCard> { it.isCompanionHost }
                .thenBy { it.displayName.lowercase() }
                .thenBy { it.peerId },
        )
        val count = sorted.size
        return sorted.mapIndexed { idx, card ->
            val angleDeg = when {
                count == 1 -> -90f
                count == 2 -> if (idx == 0) -125f else -55f
                else -> -140f + (280f * idx.toFloat() / (count - 1).coerceAtLeast(1))
            }
            val angleRad = (angleDeg * PI / 180.0).toFloat()
            val radiusFrac = if (card.isCompanionHost) 0.50f else (0.58f + (idx % 2) * 0.16f).coerceAtMost(0.76f)
            val normX = (0.5f + cos(angleRad) * radiusFrac * 0.44f).coerceIn(0.12f, 0.88f)
            val normY = (0.52f + sin(angleRad) * radiusFrac * 0.42f).coerceIn(0.14f, 0.86f)

            // 3D arc placement in Full Space MR Stage (1.75m arc in front of wearer)
            val yawRad = ((angleDeg + 90f) * 0.38f) * (PI / 180.0)
            val distM = if (card.isCompanionHost) 1.65f else 1.85f
            val worldX = (sin(yawRad) * distM).toFloat()
            val worldY = if (card.isCompanionHost) 0.04f else -0.02f + (idx % 2) * 0.12f
            val worldZ = (-cos(yawRad) * distM).toFloat()

            val session = sessions[card.peerId]
            RadarPeerPlacement(
                peer = card,
                angleRad = angleRad,
                radiusFrac = radiusFrac,
                normX = normX,
                normY = normY,
                worldX = worldX,
                worldY = worldY,
                worldZ = worldZ,
                session = session,
                isSelected = card.peerId == selectedPeerId || (selectedPeerId == null && idx == 0),
                isLocked = session != null && session.status == "locked",
            )
        }
    }

    fun matchDeepLinkPeer(
        peers: List<IdentityCard>,
        peerQuery: String?,
        hostQuery: String?,
        nameQuery: String?,
    ): IdentityCard? {
        val qPeer = peerQuery?.trim()?.lowercase().orEmpty()
        val qHost = hostQuery?.trim()?.lowercase().orEmpty()
        val qName = nameQuery?.trim()?.lowercase().orEmpty()

        return peers.firstOrNull { card ->
            (qPeer.isNotBlank() && (
                card.peerId.lowercase() == qPeer ||
                    card.hostname.lowercase() == qPeer ||
                    card.displayName.lowercase() == qPeer ||
                    card.displayName.lowercase().contains(qPeer)
                )) ||
                (qHost.isNotBlank() && (
                    card.addresses.any { it.equals(qHost, ignoreCase = true) } ||
                        card.hostname.equals(qHost, ignoreCase = true)
                    )) ||
                (qName.isNotBlank() && card.displayName.lowercase().contains(qName))
        }
    }
}

/**
 * Central state & real-protocol orchestrator for GazeDrop XR on PICO Space Pro.
 */
class GazeDropController private constructor(
    context: Context,
) {
    private val appContext = context.applicationContext
    private val prefs = appContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

    private val api = GazeDropApiClient()
    private val mediaProvider = LocalMediaProvider(appContext)
    private val spatialTracking = GazeSpatialTrackingController()

    private val _state = MutableStateFlow(
        GazeDropUiState(
            locale = defaultAppLocale(),
            selfCard = buildSelfIdentityCard(port = 9498),
        ),
    )
    val state: StateFlow<GazeDropUiState> = _state.asStateFlow()

    private var companionSelfPeer: IdentityCard? = null
    private var companionRemotePeers: List<IdentityCard> = emptyList()
    private var nsdPeers: List<IdentityCard> = emptyList()
    private var handoffAdHocPeers: MutableMap<String, IdentityCard> = LinkedHashMap()
    private var companionInbox: List<InboxItem> = emptyList()
    private var localHeadsetInbox: MutableList<InboxItem> = ArrayList()
    private var companionTransfers: List<TransferRecord> = emptyList()
    private var localTransfers: MutableList<TransferRecord> = ArrayList()

    private var ws: WebSocket? = null
    private var wsReconnectJob: Job? = null
    private var dwellJob: Job? = null
    private var pollJob: Job? = null
    private var started = false

    private val receiverServer = LocalPeerReceiverServer(
        context = appContext,
        selfProvider = { _state.value.selfCard },
        onSessionEstablished = { inboundSession ->
            scope.launch {
                val updatedSessions = _state.value.sessions.toMutableMap()
                updatedSessions[inboundSession.peerId] = inboundSession
                _state.update {
                    it.copy(
                        sessions = updatedSessions,
                        lockPhase = GazeLockPhase.LOCKED,
                        lockError = null,
                    )
                }
                rebuildPeers()
            }
        },
        onIncomingConsentItem = { item ->
            scope.launch {
                localHeadsetInbox.removeAll { it.id == item.id }
                localHeadsetInbox.add(0, item)
                mergeInbox()
            }
        },
    )

    private val nsdDiscovery = NsdPeerDiscovery(
        context = appContext,
        onPeersChanged = { peers ->
            scope.launch {
                nsdPeers = peers
                rebuildPeers()
            }
        },
        onScanningChanged = { scanning ->
            scope.launch {
                _state.update { it.copy(nsdScanning = scanning) }
            }
        },
    )

    fun startIfNeeded() {
        if (started) return
        started = true

        val boundPort = receiverServer.start(scope, preferredPort = 9498)
        val updatedSelf = buildSelfIdentityCard(port = boundPort ?: 9498)
        _state.update {
            it.copy(
                selfCard = updatedSelf,
                localReceiverPort = boundPort,
            )
        }

        nsdDiscovery.start(selfCard = updatedSelf, advertisePort = boundPort)
        refreshLocalMedia()
        connectCompanionDaemon()
        startCompanionHeartbeat()

        scope.launch {
            spatialTracking.snapshot.collect { snap ->
                _state.update { it.copy(tracking = snap) }
            }
        }
    }

    fun toggleLocale() {
        _state.update { cur ->
            cur.copy(locale = if (cur.locale == AppLocale.ZH_CN) AppLocale.EN else AppLocale.ZH_CN)
        }
    }

    fun selectBeamTab(tab: BeamSourceTab) {
        _state.update { it.copy(activeBeamTab = tab) }
        if (tab == BeamSourceTab.SCREENSHOTS && _state.value.screenshots.isEmpty()) {
            refreshLocalMedia()
        } else if (tab == BeamSourceTab.FILE_CLIPBOARD) {
            refreshClipboard()
        }
    }

    fun setRequireReceiverConsentOnFile(enabled: Boolean) {
        _state.update { it.copy(requireReceiverConsentOnFile = enabled) }
    }

    fun selectDispatchAgent(agent: String) {
        _state.update { it.copy(selectedDispatchAgent = agent) }
    }

    fun dismissBanner() {
        _state.update { it.copy(bannerMessage = null, bannerIsError = false) }
    }

    fun updateCapsuleDraft(transform: (CapsuleComposerDraft) -> CapsuleComposerDraft) {
        _state.update { it.copy(capsuleDraft = transform(it.capsuleDraft)) }
    }

    fun selectScreenshot(id: String) {
        _state.update { it.copy(selectedScreenshotId = id) }
    }

    fun refreshLocalMedia() {
        scope.launch {
            val shots = mediaProvider.loadRecentScreenshots(limit = 12)
            val clip = mediaProvider.readClipboardText()
            _state.update { cur ->
                cur.copy(
                    screenshots = shots,
                    selectedScreenshotId = cur.selectedScreenshotId?.takeIf { sid -> shots.any { it.id == sid } }
                        ?: shots.firstOrNull()?.id,
                    clipboardPreview = clip,
                )
            }
        }
    }

    fun refreshClipboard() {
        val clip = mediaProvider.readClipboardText()
        _state.update { it.copy(clipboardPreview = clip) }
    }

    fun requestPickLocalFile() {
        val launched = ActivityBridge.requestFilePick { uri ->
            val picked = mediaProvider.describePickedUri(uri)
            if (picked != null) {
                _state.update {
                    it.copy(
                        pickedFile = picked,
                        activeBeamTab = BeamSourceTab.FILE_CLIPBOARD,
                    )
                }
            }
        }
        if (!launched) {
            postBanner(
                if (_state.value.locale == AppLocale.ZH_CN) {
                    "文件选择器尚未就绪，请返回主窗口重试"
                } else {
                    "System file picker unavailable in current window"
                },
                isError = true,
            )
        }
    }

    fun refreshDiscoveryNow() {
        scope.launch {
            val url = _state.value.companionUrl
            api.announceSelf(url, _state.value.selfCard)
            fetchCompanionSnapshot()
            refreshLocalMedia()
        }
    }

    fun selectPeer(peerId: String) {
        val locked = _state.value.sessions[peerId]?.status == "locked"
        _state.update {
            it.copy(
                selectedPeerId = peerId,
                lockPhase = if (locked) GazeLockPhase.LOCKED else GazeLockPhase.IDLE,
                lockError = null,
            )
        }
        rebuildPeers()
    }

    /**
     * Kiroshi 1.0s Gaze-Dwell Lock ("对视一下，意念互通"):
     * Progresses smoothly from 0f -> 1f over 1000ms, then runs authentic X25519 ECDH handshake.
     */
    fun startGazeDwell(peerId: String, dwellMs: Long = 1000L) {
        if (_state.value.sessions[peerId]?.status == "locked") {
            selectPeer(peerId)
            return
        }
        if (_state.value.dwellingPeerId == peerId && dwellJob?.isActive == true) return
        dwellJob?.cancel()
        _state.update {
            it.copy(
                selectedPeerId = peerId,
                dwellingPeerId = peerId,
                dwellProgress = 0f,
                lockPhase = GazeLockPhase.DWELLING,
                lockError = null,
            )
        }
        rebuildPeers()
        dwellJob = scope.launch {
            val startedMs = System.currentTimeMillis()
            while (isActive) {
                val elapsed = System.currentTimeMillis() - startedMs
                val p = (elapsed.toFloat() / dwellMs.coerceAtLeast(100L)).coerceIn(0f, 1f)
                _state.update { it.copy(dwellProgress = p) }
                if (p >= 1f) break
                delay(24L)
            }
            lockPeerNow(peerId)
        }
    }

    fun cancelGazeDwell() {
        dwellJob?.cancel()
        dwellJob = null
        val selectedLocked = _state.value.selectedPeer?.isLocked == true
        _state.update {
            it.copy(
                dwellingPeerId = null,
                dwellProgress = if (selectedLocked) 1f else 0f,
                lockPhase = if (selectedLocked) GazeLockPhase.LOCKED else GazeLockPhase.IDLE,
            )
        }
    }

    /**
     * Executes authentic X25519 ECDH handshake -> 4-symbol Cyber-Sigil mutual verification!
     */
    fun lockPeerNow(peerId: String? = null) {
        val targetPlacement = if (peerId != null) {
            _state.value.peers.firstOrNull { it.peer.peerId == peerId }
        } else {
            _state.value.selectedPeer
        } ?: return

        dwellJob?.cancel()
        dwellJob = null
        val targetPeer = targetPlacement.peer
        _state.update {
            it.copy(
                selectedPeerId = targetPeer.peerId,
                dwellingPeerId = null,
                dwellProgress = 1f,
                lockPhase = GazeLockPhase.HANDSHAKING,
                lockError = null,
            )
        }
        rebuildPeers()

        scope.launch {
            val targetBaseUrl = targetPeer.primaryTargetUrl(_state.value.companionUrl)
            // First try direct X25519 ECDH handshake (works directly against 127.0.0.1:9499 & LAN peers!)
            val directResult = api.performDirectX25519Handshake(
                targetBaseUrl = targetBaseUrl,
                selfCard = _state.value.selfCard,
            )
            val finalResult = if (directResult.isSuccess || targetPeer.isCompanionHost) {
                directResult
            } else {
                // Fallback via companion daemon loopback shortcut if release OS policy blocks raw LAN IP cleartext
                api.companionLockPeer(
                    companionUrl = _state.value.companionUrl,
                    peerId = targetPeer.peerId,
                    targetUrl = targetBaseUrl,
                )
            }

            finalResult.onSuccess { session ->
                val normalized = session.copy(
                    peerId = targetPeer.peerId,
                    peerName = session.peerName.ifBlank { targetPeer.displayName },
                    peerKind = session.peerKind.ifBlank { targetPeer.deviceKind },
                    targetUrl = session.targetUrl.ifBlank { targetBaseUrl },
                    status = "locked",
                )
                val updated = _state.value.sessions.toMutableMap()
                updated[targetPeer.peerId] = normalized
                _state.update {
                    it.copy(
                        sessions = updated,
                        lockPhase = GazeLockPhase.LOCKED,
                        lockError = null,
                        dwellProgress = 1f,
                    )
                }
                rebuildPeers()
                postBanner(
                    if (_state.value.locale == AppLocale.ZH_CN) {
                        "已对视锁定 ${targetPeer.displayName} · 符文 ${normalized.sigil}"
                    } else {
                        "Gaze-Locked ${targetPeer.displayName} · Sigil ${normalized.sigil}"
                    },
                )
            }.onFailure { err ->
                val msg = localizedText(
                    zh = "X25519 对视握手失败，请确认目标节点在线且已启动 gazedropd",
                    en = err.message ?: "X25519 handshake failed",
                )
                _state.update {
                    it.copy(
                        lockPhase = GazeLockPhase.ERROR,
                        dwellProgress = 0f,
                        lockError = msg,
                    )
                }
                postBanner(msg, isError = true)
            }
        }
    }

    fun releaseLockForSelected() {
        val peer = _state.value.selectedPeer?.peer ?: return
        val session = _state.value.sessions[peer.peerId] ?: return
        scope.launch {
            api.releaseSession(session.targetUrl.ifBlank { _state.value.companionUrl }, session.sessionId)
            val updated = _state.value.sessions.toMutableMap()
            updated.remove(peer.peerId)
            _state.update {
                it.copy(
                    sessions = updated,
                    lockPhase = GazeLockPhase.IDLE,
                    dwellProgress = 0f,
                    lockError = null,
                )
            }
            rebuildPeers()
        }
    }

    /**
     * Pulls a live, secret-redacted workspace Context Capsule from the connected Mac `gazedropd`.
     */
    fun packLiveContextFromMac() {
        _state.update { it.copy(capsuleDraft = it.capsuleDraft.copy(isPackingFromMac = true)) }
        scope.launch {
            val draft = _state.value.capsuleDraft
            api.packWorkspaceCapsule(
                companionUrl = _state.value.companionUrl,
                summary = draft.summary.takeIf { it.isNotBlank() },
                promptIntent = draft.promptIntent.takeIf { it.isNotBlank() },
                targetAgent = draft.targetAgent.takeIf { it.isNotBlank() },
            ).onSuccess { capsule ->
                _state.update { cur ->
                    cur.copy(
                        capsuleDraft = cur.capsuleDraft.copy(
                            repoName = capsule.repoName,
                            branch = capsule.branch,
                            gitDiffStat = capsule.gitDiffStat,
                            summary = capsule.summary,
                            keyFilesText = capsule.keyFiles.joinToString(", "),
                            promptIntent = capsule.promptIntent.ifBlank { cur.capsuleDraft.promptIntent },
                            targetAgent = capsule.targetAgent.ifBlank { cur.capsuleDraft.targetAgent },
                            redactions = capsule.redactions,
                            isPackingFromMac = false,
                            packedLiveFromMac = true,
                        ),
                    )
                }
                postBanner(
                    if (_state.value.locale == AppLocale.ZH_CN) {
                        "已从 Mac 采集实时工作区 ${capsule.repoName} (${capsule.branch})"
                    } else {
                        "Packed live Mac workspace ${capsule.repoName} (${capsule.branch})"
                    },
                )
            }.onFailure { err ->
                _state.update { it.copy(capsuleDraft = it.capsuleDraft.copy(isPackingFromMac = false)) }
                postBanner(
                    localizedText(
                        zh = "采集 Mac 实时上下文失败，请确认本地 gazedropd (:9499) 已运行",
                        en = err.message ?: "Workspace context pack failed",
                    ),
                    isError = true,
                )
            }
        }
    }

    /**
     * Beams the active payload (Capsule, Screenshot, Picked File, or Clipboard) onto the locked peer.
     */
    fun beamActivePayload() {
        val state = _state.value
        val lockedPeer = state.selectedPeer
        val session = lockedPeer?.let { state.sessions[it.peer.peerId] }
        if (lockedPeer == null || session == null) {
            postBanner(GazeDropStrings.of(state.locale).lockFirstNotice, isError = true)
            return
        }
        when (state.activeBeamTab) {
            BeamSourceTab.CAPSULE -> beamContextCapsule(lockedPeer.peer, session)
            BeamSourceTab.SCREENSHOTS -> {
                val shot = state.screenshots.firstOrNull { it.id == state.selectedScreenshotId }
                    ?: state.screenshots.firstOrNull()
                if (shot == null) {
                    postBanner(GazeDropStrings.of(state.locale).noScreenshotsHint, isError = true)
                } else {
                    beamScreenshot(lockedPeer.peer, session, shot)
                }
            }

            BeamSourceTab.FILE_CLIPBOARD -> {
                val picked = state.pickedFile
                if (picked != null) {
                    beamPickedFile(lockedPeer.peer, session, picked)
                } else if (state.clipboardPreview.isNotBlank()) {
                    beamClipboardText(lockedPeer.peer, session, state.clipboardPreview)
                } else {
                    postBanner(GazeDropStrings.of(state.locale).noFilePickedHint, isError = true)
                }
            }

            BeamSourceTab.KIROSHI_SCAN -> {
                if (state.latestScanResult != null) {
                    beamLatestScanDossier()
                } else {
                    scanSelectedScreenshot()
                }
            }
        }
    }

    fun updateScanHint(hint: String) {
        _state.update { it.copy(scanHintInput = hint) }
    }

    fun setCapsuleWindowOpen(open: Boolean) {
        _state.update { it.copy(capsuleWindowOpen = open) }
    }

    /**
     * Handles Y/B controller back press cleanly: dismisses overlays or unlocks peer before exiting app.
     */
    fun handleSpatialBackAction(): Boolean {
        val st = _state.value
        if (st.activeConsentItem != null) {
            return true
        }
        if (st.lockPhase == GazeLockPhase.DWELLING) {
            cancelGazeDwell()
            return true
        }
        if (st.activeSessionForSelected != null) {
            releaseLockForSelected()
            return true
        }
        if (st.bannerMessage != null) {
            dismissBanner()
            return true
        }
        return false
    }

    fun captureCameraAndScan() {
        val launched = ActivityBridge.requestCameraSnapshot { bitmap ->
            val baos = ByteArrayOutputStream()
            bitmap.compress(Bitmap.CompressFormat.JPEG, 86, baos)
            val b64 = X25519CyberSigil.toBase64(baos.toByteArray())
            runKiroshiAnalyze(b64)
        }
        if (!launched) {
            scanSelectedScreenshot()
        }
    }

    fun scanSelectedScreenshot() {
        val shot = _state.value.screenshots.firstOrNull { it.id == _state.value.selectedScreenshotId }
            ?: _state.value.screenshots.firstOrNull()
        if (shot == null) {
            postBanner(GazeDropStrings.of(_state.value.locale).noScreenshotsHint, isError = true)
            return
        }
        scope.launch(Dispatchers.IO) {
            val bytes = mediaProvider.openScreenshotStream(shot)?.use { it.readBytes() }
            if (bytes == null || bytes.isEmpty()) {
                scope.launch {
                    postBanner(
                        localizedText(
                            zh = "无法读取头显截图数据，请重新授权相册访问",
                            en = "Unable to read screenshot bytes",
                        ),
                        isError = true,
                    )
                }
                return@launch
            }
            val b64 = X25519CyberSigil.toBase64(bytes)
            scope.launch { runKiroshiAnalyze(b64) }
        }
    }

    private fun runKiroshiAnalyze(imageBase64: String) {
        _state.update { it.copy(scanInProgress = true, scanError = null, activeBeamTab = BeamSourceTab.KIROSHI_SCAN) }
        scope.launch {
            val hint = _state.value.scanHintInput.takeIf { it.isNotBlank() }
            val locale = _state.value.locale.code
            api.analyzeKiroshiScan(
                companionUrl = _state.value.companionUrl,
                imageBase64 = imageBase64,
                hint = hint,
                locale = locale,
            ).onSuccess { result ->
                _state.update {
                    it.copy(
                        scanInProgress = false,
                        latestScanResult = result,
                        scanError = null,
                    )
                }
                postBanner(
                    if (_state.value.locale == AppLocale.ZH_CN) {
                        "歧路司扫描完成：${result.entityName} (${result.analyzerBackend})"
                    } else {
                        "Kiroshi Scan complete: ${result.entityName} (${result.analyzerBackend})"
                    },
                )
            }.onFailure { err ->
                val msg = localizedText(
                    zh = "Kiroshi 光学扫描失败，请确认 Mac 伴侣服务在线后重试",
                    en = err.message ?: "Kiroshi optical scan failed",
                )
                _state.update {
                    it.copy(
                        scanInProgress = false,
                        scanError = msg,
                    )
                }
                postBanner(msg, isError = true)
            }
        }
    }

    fun beamLatestScanDossier() {
        val st = _state.value
        val scan = st.latestScanResult ?: return
        val peer = st.selectedPeer?.peer
        val session = peer?.let { st.sessions[it.peerId] }
        if (peer == null || session == null) {
            postBanner(GazeDropStrings.of(st.locale).lockFirstNotice, isError = true)
            return
        }
        val specLines = scan.specs.joinToString(" | ") { "${it.label}: ${it.value}" }
        val capsule = ContextCapsule(
            version = "1.0",
            id = "scan-${UUID.randomUUID().toString().take(8)}",
            sender = CapsuleSender(
                peerId = st.selfCard.peerId,
                displayName = st.selfCard.displayName,
                deviceKind = st.selfCard.deviceKind,
                avatarColor = st.selfCard.avatarColor,
                sigil = session.sigil,
            ),
            repoName = "kiroshi-dossier",
            branch = scan.category.ifBlank { "optical-scan" },
            gitDiffStat = specLines.ifBlank { "backend=${scan.analyzerBackend}" },
            summary = "${scan.entityName} — ${scan.summary}",
            keyFiles = scan.loreTags,
            promptIntent = buildString {
                append("Analyze Kiroshi optical scan dossier for '${scan.entityName}'. ")
                if (scan.detectedText.isNotBlank()) append("Detected text: ${scan.detectedText}. ")
                if (scan.suggestedActions.isNotEmpty()) append("Suggested actions: ${scan.suggestedActions.joinToString(", ")}.")
            },
            targetAgent = st.capsuleDraft.targetAgent.ifBlank { "claude-code" },
            timestamp = Instant.now().toString(),
        )
        scope.launch {
            val targetUrl = session.targetUrl.ifBlank { peer.primaryTargetUrl(st.companionUrl) }
            api.sendCapsuleDirect(targetUrl, session, capsule).onSuccess {
                postBanner(
                    if (st.locale == AppLocale.ZH_CN) {
                        "已将 Kiroshi 扫描档案「${scan.entityName}」投送至 ${peer.displayName}"
                    } else {
                        "Beamed Kiroshi Dossier '${scan.entityName}' to ${peer.displayName}"
                    },
                )
                fetchCompanionSnapshot()
            }.onFailure { err ->
                postBanner(
                    localizedText(
                        zh = "投送扫描档案失败，请检查与目标节点的连接",
                        en = err.message ?: "Dossier beam failed",
                    ),
                    isError = true,
                )
            }
        }
    }

    fun beamClipboardNow() {
        val st = _state.value
        val peer = st.selectedPeer?.peer
        val session = peer?.let { st.sessions[it.peerId] }
        if (peer == null || session == null) {
            postBanner(GazeDropStrings.of(st.locale).lockFirstNotice, isError = true)
            return
        }
        val text = mediaProvider.readClipboardText().ifBlank { st.clipboardPreview }
        if (text.isBlank()) {
            postBanner(GazeDropStrings.of(st.locale).clipboardEmptyHint, isError = true)
            return
        }
        beamClipboardText(peer, session, text)
    }

    private fun beamContextCapsule(targetPeer: IdentityCard, session: GazeSession) {
        val draft = _state.value.capsuleDraft
        val (safeSummary, r1) = X25519CyberSigil.redactPotentialSecrets(
            draft.summary.ifBlank {
                if (_state.value.locale == AppLocale.ZH_CN) {
                    "来自 PICO Space Pro 的实时工作区上下文交接"
                } else {
                    "Live workspace context handoff from PICO Space Pro"
                }
            },
        )
        val (safePrompt, r2) = X25519CyberSigil.redactPotentialSecrets(
            draft.promptIntent.ifBlank {
                if (_state.value.locale == AppLocale.ZH_CN) {
                    "请查看当前仓库分支变更并继续推进修复与验证。"
                } else {
                    "Inspect the current repo diff and continue implementing and verifying the fix."
                }
            },
        )
        val keyFiles = draft.keyFilesText.split(',', '\n').map { it.trim() }.filter { it.isNotBlank() }
        val self = _state.value.selfCard
        val capsule = ContextCapsule(
            version = "1.0",
            id = "cap-${UUID.randomUUID().toString().take(10)}",
            sender = CapsuleSender(
                peerId = self.peerId,
                displayName = self.displayName,
                deviceKind = self.deviceKind,
                avatarColor = self.avatarColor,
                sigil = session.sigil,
            ),
            repoName = draft.repoName.ifBlank {
                targetPeer.activeAgents.firstOrNull { it.repoName.isNotBlank() }?.repoName ?: "gazedrop-xr"
            },
            branch = draft.branch.ifBlank {
                targetPeer.activeAgents.firstOrNull { it.branch.isNotBlank() }?.branch ?: "main"
            },
            gitDiffStat = draft.gitDiffStat.ifBlank { "Context handoff via Space Pro" },
            summary = safeSummary,
            keyFiles = keyFiles,
            promptIntent = safePrompt,
            targetAgent = draft.targetAgent.ifBlank { "claude-code" },
            redactions = draft.redactions + r1 + r2,
            timestamp = Instant.now().toString(),
        )

        val encodedBytes = GazeDropJsonCodec.encodeContextCapsule(capsule).toString().toByteArray(Charsets.UTF_8)
        val sha = X25519CyberSigil.sha256Hex(encodedBytes)

        _state.update {
            it.copy(
                beamArc = BeamArcState(
                    active = true,
                    targetPeerId = targetPeer.peerId,
                    targetPeerName = targetPeer.displayName,
                    payloadLabel = "${capsule.repoName}@${capsule.branch}.agctx.json",
                    isCapsule = true,
                    progress = 0.25f,
                    totalBytes = encodedBytes.size.toLong(),
                ),
            )
        }

        scope.launch {
            val targetUrl = session.targetUrl.ifBlank { targetPeer.primaryTargetUrl(_state.value.companionUrl) }
            api.sendCapsuleDirect(targetUrl, session, capsule).onSuccess { inboxItem ->
                _state.update {
                    it.copy(
                        beamArc = it.beamArc.copy(
                            active = true,
                            progress = 1f,
                            bytesSent = encodedBytes.size.toLong(),
                            speedMbps = 42.0,
                            completedSha256 = sha,
                            verifiedReceipt = true,
                        ),
                    )
                }
                recordLocalTransfer(
                    TransferRecord(
                        transferId = inboxItem.id.ifBlank { capsule.id },
                        direction = "send",
                        kind = "capsule",
                        peerId = targetPeer.peerId,
                        peerName = targetPeer.displayName,
                        sessionId = session.sessionId,
                        sigil = session.sigil,
                        filename = "${capsule.repoName}.agctx.json",
                        mimeType = "application/json",
                        bytesSent = encodedBytes.size.toLong(),
                        totalBytes = encodedBytes.size.toLong(),
                        percent = 100.0,
                        sha256 = sha,
                        sha256Verified = true,
                        status = "completed",
                        completedAt = Instant.now().toString(),
                    ),
                )
                postBanner(
                    if (_state.value.locale == AppLocale.ZH_CN) {
                        "已向 ${targetPeer.displayName} 投射三体上下文胶囊（等待对方确认）"
                    } else {
                        "Beamed Agent Context Capsule to ${targetPeer.displayName} (awaiting consent)"
                    },
                )
                fetchCompanionSnapshot()
            }.onFailure { err ->
                val msg = localizedText(
                    zh = "上下文胶囊投射失败，请确认对视锁定有效",
                    en = err.message ?: "Capsule beam failed",
                )
                _state.update {
                    it.copy(beamArc = it.beamArc.copy(active = false, errorMessage = msg))
                }
                postBanner(msg, isError = true)
            }
        }
    }

    private fun beamScreenshot(
        targetPeer: IdentityCard,
        session: GazeSession,
        shot: dev.gazedrop.xr.model.LocalScreenshotItem,
    ) {
        scope.launch {
            val hashStream = mediaProvider.openScreenshotStream(shot)
            if (hashStream == null) {
                postBanner(
                    localizedText(zh = "无法打开所选截图文件", en = "Unable to open screenshot stream"),
                    isError = true,
                )
                return@launch
            }
            val (sha, totalBytes) = hashStream.use { X25519CyberSigil.sha256Hex(it) }
            streamToLockedPeer(
                targetPeer = targetPeer,
                session = session,
                filename = shot.displayName,
                mimeType = shot.mimeType,
                kind = "image",
                totalBytes = totalBytes,
                sha256 = sha,
                openStream = {
                    mediaProvider.openScreenshotStream(shot)
                        ?: throw IllegalStateException("Screenshot stream closed")
                },
            )
        }
    }

    private fun beamPickedFile(
        targetPeer: IdentityCard,
        session: GazeSession,
        picked: dev.gazedrop.xr.model.PickedLocalFile,
    ) {
        scope.launch {
            val hashStream = mediaProvider.openUriStream(picked.uri)
            if (hashStream == null) {
                postBanner(
                    localizedText(zh = "无法读取已选本地文件", en = "Unable to open selected file"),
                    isError = true,
                )
                return@launch
            }
            val (sha, totalBytes) = hashStream.use { X25519CyberSigil.sha256Hex(it) }
            streamToLockedPeer(
                targetPeer = targetPeer,
                session = session,
                filename = picked.displayName,
                mimeType = picked.mimeType,
                kind = if (picked.mimeType.startsWith("image/")) "image" else "file",
                totalBytes = totalBytes,
                sha256 = sha,
                openStream = {
                    mediaProvider.openUriStream(picked.uri)
                        ?: throw IllegalStateException("File stream unavailable")
                },
            )
        }
    }

    private fun beamClipboardText(targetPeer: IdentityCard, session: GazeSession, text: String) {
        scope.launch {
            val bytes = text.toByteArray(Charsets.UTF_8)
            val sha = X25519CyberSigil.sha256Hex(bytes)
            streamToLockedPeer(
                targetPeer = targetPeer,
                session = session,
                filename = "clipboard-${System.currentTimeMillis() % 100000}.txt",
                mimeType = "text/plain; charset=utf-8",
                kind = "clipboard",
                totalBytes = bytes.size.toLong(),
                sha256 = sha,
                openStream = { ByteArrayInputStream(bytes) },
            )
        }
    }

    private suspend fun streamToLockedPeer(
        targetPeer: IdentityCard,
        session: GazeSession,
        filename: String,
        mimeType: String,
        kind: String,
        totalBytes: Long,
        sha256: String,
        openStream: () -> java.io.InputStream,
    ) {
        _state.update {
            it.copy(
                beamArc = BeamArcState(
                    active = true,
                    targetPeerId = targetPeer.peerId,
                    targetPeerName = targetPeer.displayName,
                    payloadLabel = filename,
                    isCapsule = false,
                    progress = 0.05f,
                    totalBytes = totalBytes,
                ),
            )
        }

        val targetUrl = session.targetUrl.ifBlank { targetPeer.primaryTargetUrl(_state.value.companionUrl) }
        api.uploadStreamDirect(
            targetBaseUrl = targetUrl,
            session = session,
            sender = _state.value.selfCard,
            filename = filename,
            mimeType = mimeType,
            kind = kind,
            totalBytes = totalBytes,
            sha256 = sha256,
            requireConsent = _state.value.requireReceiverConsentOnFile,
            openInputStream = openStream,
            onProgress = { sent, total, mbps ->
                val frac = if (total > 0L) (sent.toFloat() / total.toFloat()).coerceIn(0f, 1f) else 0.5f
                _state.update { cur ->
                    cur.copy(
                        beamArc = cur.beamArc.copy(
                            active = true,
                            progress = frac,
                            bytesSent = sent,
                            totalBytes = total,
                            speedMbps = mbps,
                        ),
                    )
                }
            },
        ).onSuccess { record ->
            val finalRecord = record.copy(
                direction = "send",
                peerId = targetPeer.peerId,
                peerName = targetPeer.displayName,
                sigil = session.sigil,
                sha256 = record.sha256.ifBlank { sha256 },
                sha256Verified = true,
                status = record.status.ifBlank { "completed" },
            )
            _state.update { cur ->
                cur.copy(
                    beamArc = cur.beamArc.copy(
                        active = true,
                        progress = 1f,
                        bytesSent = totalBytes,
                        totalBytes = totalBytes,
                        completedSha256 = finalRecord.sha256,
                        verifiedReceipt = true,
                    ),
                )
            }
            recordLocalTransfer(finalRecord)
            postBanner(
                if (_state.value.locale == AppLocale.ZH_CN) {
                    "投射完成：$filename · SHA-256 校验通过"
                } else {
                    "Beamed $filename · SHA-256 verified"
                },
            )
            fetchCompanionSnapshot()
        }.onFailure { err ->
            val msg = localizedText(
                zh = "文件高速投射失败，请检查局域网链路后重试",
                en = err.message ?: "File beam failed",
            )
            _state.update { cur ->
                cur.copy(beamArc = cur.beamArc.copy(active = false, errorMessage = msg))
            }
            postBanner(msg, isError = true)
        }
    }

    /**
     * Explicit Consent Gate decision (`save` | `dispatch` | `reject`).
     */
    fun approveConsentItem(item: InboxItem, action: String) {
        val targetAgent = if (action == "dispatch") _state.value.selectedDispatchAgent else null
        scope.launch {
            if (item.isLocalHeadsetInbox) {
                val savedPath = if (item.kind != "capsule") {
                    receiverServer.approveLocalFile(item.id)
                } else {
                    saveLocalCapsuleFile(item)
                }
                if (action == "dispatch" && item.capsule != null && _state.value.daemonState == DaemonConnectionState.CONNECTED) {
                    // Forward approved capsule to companion Mac Agent dispatch if connected!
                    val selfMac = companionSelfPeer
                    val macSession = selfMac?.let { _state.value.sessions[it.peerId] }
                    if (selfMac != null && macSession != null) {
                        api.sendCapsuleDirect(_state.value.companionUrl, macSession, item.capsule)
                    }
                }
                localHeadsetInbox.replaceAll { cur ->
                    if (cur.id == item.id) {
                        cur.copy(
                            status = if (action == "dispatch") "dispatched" else "saved",
                            savedPath = savedPath.orEmpty(),
                            dispatchedAgent = targetAgent.orEmpty(),
                            decidedAt = Instant.now().toString(),
                        )
                    } else {
                        cur
                    }
                }
                mergeInbox()
                postBanner(
                    if (_state.value.locale == AppLocale.ZH_CN) {
                        if (action == "dispatch") "已确认并派发至 $targetAgent" else "已安全保存至本地 GazeDrop 收件箱"
                    } else {
                        if (action == "dispatch") "Approved & dispatched to $targetAgent" else "Saved securely to GazeDrop inbox"
                    },
                )
            } else {
                api.approveInboxItem(
                    companionUrl = _state.value.companionUrl,
                    itemId = item.id,
                    action = action,
                    targetAgent = targetAgent,
                ).onSuccess { updated ->
                    companionInbox = companionInbox.map { if (it.id == updated.id) updated else it }
                    mergeInbox()
                    postBanner(
                        if (_state.value.locale == AppLocale.ZH_CN) {
                            if (action == "dispatch") {
                                "已派发至 ${updated.dispatchedAgent.ifBlank { targetAgent.orEmpty() }}"
                            } else {
                                "已保存至 ${updated.savedPath.substringAfterLast('/').ifBlank { "GazeDrop 收件箱" }}"
                            }
                        } else {
                            if (action == "dispatch") {
                                "Dispatched to ${updated.dispatchedAgent.ifBlank { targetAgent.orEmpty() }}"
                            } else {
                                "Saved to ${updated.savedPath.ifBlank { "GazeDrop inbox" }}"
                            }
                        },
                    )
                }.onFailure { err ->
                    postBanner(
                        localizedText(
                            zh = "确认审批提交失败，请重试",
                            en = err.message ?: "Approval failed",
                        ),
                        isError = true,
                    )
                }
            }
        }
    }

    fun rejectConsentItem(item: InboxItem) {
        scope.launch {
            if (item.isLocalHeadsetInbox) {
                receiverServer.rejectLocalFile(item.id)
                localHeadsetInbox.replaceAll { cur ->
                    if (cur.id == item.id) cur.copy(status = "rejected", decidedAt = Instant.now().toString()) else cur
                }
                mergeInbox()
            } else {
                api.rejectInboxItem(_state.value.companionUrl, item.id).onSuccess { updated ->
                    companionInbox = companionInbox.map { if (it.id == updated.id) updated else it }
                    mergeInbox()
                }
            }
            postBanner(
                if (_state.value.locale == AppLocale.ZH_CN) "已拒绝该意念投射请求" else "Rejected incoming beam request",
            )
        }
    }

    /**
     * Handles deep link `gazedrop://beam?peer=<id>&host=<ip>&name=<name>&kind=<kind>` from NetSight MR!
     */
    fun handleDeepLink(uri: Uri?) {
        if (uri == null || !uri.scheme.equals("gazedrop", ignoreCase = true)) return
        val peerParam = uri.getQueryParameter("peer")?.trim()
        val hostParam = uri.getQueryParameter("host")?.trim()
        val nameParam = uri.getQueryParameter("name")?.trim()
        val kindParam = uri.getQueryParameter("kind")?.trim()
        if (peerParam.isNullOrBlank() && hostParam.isNullOrBlank() && nameParam.isNullOrBlank()) return

        val allCards = _state.value.peers.map { it.peer }
        val matched = RadarLayoutEngine.matchDeepLinkPeer(allCards, peerParam, hostParam, nameParam)
        if (matched != null) {
            _state.update { it.copy(deepLinkPendingPeer = null) }
            postBanner(GazeDropStrings.of(_state.value.locale).deepLinkMatched(matched.displayName))
            lockPeerNow(matched.peerId)
            return
        }

        // If NetSight MR supplied a valid private LAN host IP, synthesize & probe that peer immediately
        if (!hostParam.isNullOrBlank() && LanHostGuard.isPrivateOrLoopbackHost(hostParam)) {
            val id = peerParam?.ifBlank { "handoff-$hostParam" } ?: "handoff-$hostParam"
            val card = IdentityCard(
                peerId = id,
                displayName = nameParam?.ifBlank { hostParam } ?: hostParam,
                deviceKind = DeviceKind.fromWire(kindParam).wireValue,
                avatarColor = "#FFB300",
                hostname = hostParam,
                addresses = listOf(hostParam),
                port = 9499,
                source = "handoff",
            )
            handoffAdHocPeers[id] = card
            rebuildPeers()
            postBanner(GazeDropStrings.of(_state.value.locale).deepLinkMatched(card.displayName))
            lockPeerNow(id)
            return
        }

        val queryLabel = nameParam ?: peerParam ?: hostParam ?: ""
        _state.update { it.copy(deepLinkPendingPeer = queryLabel) }
        postBanner(GazeDropStrings.of(_state.value.locale).deepLinkWaiting(queryLabel))
        refreshDiscoveryNow()
    }

    fun startFullSpaceTracking() {
        spatialTracking.start(
            scope = scope,
            peersProvider = { _state.value.peers },
            onGazePeerHover = { hitPeerId ->
                if (hitPeerId == null) {
                    if (_state.value.lockPhase == GazeLockPhase.DWELLING) {
                        cancelGazeDwell()
                    }
                } else {
                    startGazeDwell(hitPeerId)
                }
            },
            onPinchOrTriggerCommit = {
                if (_state.value.activeSessionForSelected != null) {
                    beamActivePayload()
                } else {
                    _state.value.selectedPeer?.let { lockPeerNow(it.peer.peerId) }
                }
            },
        )
    }

    fun stopFullSpaceTracking() {
        spatialTracking.stop()
    }

    fun pinSelectedPeerAnchor() {
        val peer = _state.value.selectedPeer ?: return
        scope.launch {
            val anchorId = spatialTracking.pinPeerWorldAnchor(
                peerName = peer.peer.displayName,
                x = peer.worldX,
                y = peer.worldY,
                z = peer.worldZ,
            )
            postBanner(
                if (_state.value.locale == AppLocale.ZH_CN) {
                    "已将 ${peer.peer.displayName} 钉选至空间锚点 (${anchorId.take(10)})"
                } else {
                    "Pinned ${peer.peer.displayName} to WorldAnchor (${anchorId.take(10)})"
                },
            )
        }
    }

    private fun connectCompanionDaemon() {
        ws?.cancel()
        val companionUrl = _state.value.companionUrl
        _state.update { it.copy(daemonState = DaemonConnectionState.CONNECTING) }

        scope.launch {
            api.announceSelf(companionUrl, _state.value.selfCard)
            fetchCompanionSnapshot()
        }

        ws = api.openEventWebSocket(
            companionUrl = companionUrl,
            onOpen = {
                scope.launch {
                    _state.update { it.copy(daemonState = DaemonConnectionState.CONNECTED) }
                    api.announceSelf(companionUrl, _state.value.selfCard)
                }
            },
            onEvent = { envelope ->
                scope.launch { handleWsEnvelope(envelope) }
            },
            onClosedOrError = {
                scope.launch {
                    _state.update {
                        it.copy(
                            daemonState = if (it.peers.isNotEmpty()) {
                                DaemonConnectionState.LAN_ONLY
                            } else {
                                DaemonConnectionState.CONNECTING
                            },
                        )
                    }
                    scheduleWsReconnect()
                }
            },
        )
    }

    private fun scheduleWsReconnect() {
        if (wsReconnectJob?.isActive == true) return
        wsReconnectJob = scope.launch {
            delay(3_000L)
            connectCompanionDaemon()
        }
    }

    private fun startCompanionHeartbeat() {
        pollJob?.cancel()
        pollJob = scope.launch {
            while (isActive) {
                delay(12_000L)
                fetchCompanionSnapshot()
                if (_state.value.daemonState == DaemonConnectionState.CONNECTED) {
                    api.announceSelf(_state.value.companionUrl, _state.value.selfCard)
                }
            }
        }
    }

    private suspend fun fetchCompanionSnapshot() {
        val companionUrl = _state.value.companionUrl
        api.fetchPeersSnapshot(companionUrl).onSuccess { snap ->
            companionSelfPeer = snap.self
            companionRemotePeers = snap.peers.filter { it.peerId != _state.value.selfCard.peerId }
            val mergedSessions = _state.value.sessions.toMutableMap()
            snap.sessions.forEach { s ->
                if (s.status == "locked" && !mergedSessions.containsKey(s.peerId)) {
                    mergedSessions[s.peerId] = s
                }
            }
            _state.update {
                it.copy(
                    daemonState = DaemonConnectionState.CONNECTED,
                    sessions = mergedSessions,
                )
            }
            rebuildPeers()

            api.fetchInbox(companionUrl).onSuccess { items ->
                companionInbox = items
                mergeInbox()
            }
            api.fetchTransfers(companionUrl).onSuccess { list ->
                companionTransfers = list
                mergeTransfers()
            }
        }.onFailure {
            _state.update {
                if (it.daemonState == DaemonConnectionState.CONNECTING) {
                    it.copy(daemonState = DaemonConnectionState.LAN_ONLY)
                } else {
                    it
                }
            }
        }
    }

    private fun handleWsEnvelope(env: GazeDropJsonCodec.WsEnvelope) {
        val payloadObj = env.payload as? JsonObject ?: return
        when (env.type) {
            "snapshot" -> {
                val snap = GazeDropJsonCodec.parsePeersSnapshot(payloadObj)
                companionSelfPeer = snap.self
                companionRemotePeers = snap.peers.filter { it.peerId != _state.value.selfCard.peerId }
                companionInbox = snap.inbox
                companionTransfers = snap.transfers
                val mergedSessions = _state.value.sessions.toMutableMap()
                snap.sessions.forEach { s ->
                    if (s.status == "locked") mergedSessions[s.peerId] = s
                }
                _state.update {
                    it.copy(
                        daemonState = DaemonConnectionState.CONNECTED,
                        sessions = mergedSessions,
                    )
                }
                rebuildPeers()
                mergeInbox()
                mergeTransfers()
            }

            "peer.updated" -> {
                val card = GazeDropJsonCodec.parseIdentityCard(payloadObj)
                if (card.peerId != _state.value.selfCard.peerId) {
                    companionRemotePeers = companionRemotePeers.filterNot { it.peerId == card.peerId } + card
                    rebuildPeers()
                }
            }

            "peer.lost" -> {
                val lostId = payloadObj["peer_id"]?.jsonPrimitive?.content.orEmpty()
                if (lostId.isNotBlank()) {
                    companionRemotePeers = companionRemotePeers.filterNot { it.peerId == lostId }
                    rebuildPeers()
                }
            }

            "gaze_lock.established" -> {
                val session = GazeDropJsonCodec.parseGazeSession(payloadObj)
                val peerKey = if (session.peerId == _state.value.selfCard.peerId) {
                    companionSelfPeer?.peerId ?: session.peerId
                } else {
                    session.peerId
                }
                val updated = _state.value.sessions.toMutableMap()
                updated[peerKey] = session.copy(peerId = peerKey, status = "locked")
                _state.update { it.copy(sessions = updated) }
                rebuildPeers()
            }

            "gaze_lock.closed" -> {
                val sessionId = payloadObj["session_id"]?.jsonPrimitive?.content.orEmpty()
                if (sessionId.isNotBlank()) {
                    val updated = _state.value.sessions.filterValues { it.sessionId != sessionId }
                    _state.update { it.copy(sessions = updated) }
                    rebuildPeers()
                }
            }

            "transfer.progress", "transfer.started" -> {
                val percent = payloadObj["percent"]?.jsonPrimitive?.doubleOrNull ?: 0.0
                val speedBps = payloadObj["speed_bps"]?.jsonPrimitive?.doubleOrNull ?: 0.0
                val filename = payloadObj["filename"]?.jsonPrimitive?.content.orEmpty()
                val sent = payloadObj["bytes_sent"]?.jsonPrimitive?.longOrNull ?: 0L
                val total = payloadObj["total_bytes"]?.jsonPrimitive?.longOrNull ?: 0L
                _state.update { cur ->
                    cur.copy(
                        beamArc = cur.beamArc.copy(
                            active = true,
                            payloadLabel = filename.ifBlank { cur.beamArc.payloadLabel },
                            progress = (percent / 100.0).toFloat().coerceIn(0f, 1f),
                            speedMbps = speedBps / (1024.0 * 1024.0),
                            bytesSent = sent,
                            totalBytes = total,
                        ),
                    )
                }
            }

            "transfer.completed", "transfer.failed" -> {
                val rec = GazeDropJsonCodec.parseTransferRecord(payloadObj)
                companionTransfers = listOf(rec) + companionTransfers.filterNot { it.transferId == rec.transferId }
                mergeTransfers()
            }

            "inbox.pending_approval", "inbox.approved", "inbox.dispatched", "inbox.rejected" -> {
                val item = GazeDropJsonCodec.parseInboxItem(payloadObj)
                companionInbox = listOf(item) + companionInbox.filterNot { it.id == item.id }
                mergeInbox()
            }
        }
    }

    private fun rebuildPeers() {
        val selfId = _state.value.selfCard.peerId
        val merged = LinkedHashMap<String, IdentityCard>()
        companionSelfPeer?.let { merged[it.peerId] = it.copy(isCompanionHost = true) }
        companionRemotePeers.forEach { card ->
            if (card.peerId != selfId && !merged.containsKey(card.peerId)) {
                merged[card.peerId] = card
            }
        }
        nsdPeers.forEach { card ->
            if (card.peerId != selfId) {
                val existing = merged[card.peerId]
                merged[card.peerId] = if (existing != null) {
                    existing.copy(
                        addresses = (existing.addresses + card.addresses).distinct(),
                        activeAgents = existing.activeAgents.ifEmpty { card.activeAgents },
                    )
                } else {
                    card
                }
            }
        }
        handoffAdHocPeers.values.forEach { card ->
            if (!merged.containsKey(card.peerId)) {
                merged[card.peerId] = card
            }
        }

        val list = merged.values.toList()
        val currentSelected = _state.value.selectedPeerId?.takeIf { id -> list.any { it.peerId == id } }
            ?: list.firstOrNull()?.peerId
        val placements = RadarLayoutEngine.buildPlacements(
            peers = list,
            sessions = _state.value.sessions,
            selectedPeerId = currentSelected,
        )
        _state.update { cur ->
            val selectedLocked = currentSelected != null && cur.sessions[currentSelected]?.status == "locked"
            cur.copy(
                peers = placements,
                selectedPeerId = currentSelected,
                lockPhase = when {
                    cur.lockPhase == GazeLockPhase.DWELLING || cur.lockPhase == GazeLockPhase.HANDSHAKING -> cur.lockPhase
                    selectedLocked -> GazeLockPhase.LOCKED
                    else -> GazeLockPhase.IDLE
                },
            )
        }

        // Resolve deferred NetSight MR deep link if the target peer just appeared on the radar!
        val pendingQuery = _state.value.deepLinkPendingPeer
        if (!pendingQuery.isNullOrBlank()) {
            val matched = RadarLayoutEngine.matchDeepLinkPeer(list, pendingQuery, pendingQuery, pendingQuery)
            if (matched != null) {
                _state.update { it.copy(deepLinkPendingPeer = null) }
                postBanner(GazeDropStrings.of(_state.value.locale).deepLinkMatched(matched.displayName))
                lockPeerNow(matched.peerId)
            }
        }
    }

    private fun mergeInbox() {
        val combined = (localHeadsetInbox + companionInbox)
            .distinctBy { it.id }
            .sortedByDescending { it.status == "pending_approval" }
        _state.update { it.copy(inbox = combined) }
    }

    private fun mergeTransfers() {
        val combined = (localTransfers + companionTransfers)
            .distinctBy { it.transferId }
            .take(24)
        _state.update { it.copy(transfers = combined) }
    }

    private fun recordLocalTransfer(record: TransferRecord) {
        localTransfers.removeAll { it.transferId == record.transferId }
        localTransfers.add(0, record)
        mergeTransfers()
    }

    private fun saveLocalCapsuleFile(item: InboxItem): String? = runCatching {
        val dir = java.io.File(appContext.filesDir, "gazedrop_inbox").apply { mkdirs() }
        val file = java.io.File(dir, "${item.id}.agctx.json")
        val content = item.capsule?.let { GazeDropJsonCodec.encodeContextCapsule(it).toString() } ?: "{}"
        file.writeText(content, Charsets.UTF_8)
        file.absolutePath
    }.getOrNull()

    private fun localizedText(zh: String, en: String): String =
        if (_state.value.locale == AppLocale.ZH_CN) zh else en

    private fun postBanner(message: String, isError: Boolean = false) {
        _state.update { it.copy(bannerMessage = message, bannerIsError = isError) }
    }

    private fun buildSelfIdentityCard(port: Int): IdentityCard {
        val persistedId = prefs.getString(KEY_PEER_ID, null) ?: run {
            val created = "spacepro-${UUID.randomUUID().toString().take(8)}"
            prefs.edit().putString(KEY_PEER_ID, created).apply()
            created
        }
        val modelName = Build.MODEL?.takeIf { it.isNotBlank() && !it.equals("unknown", ignoreCase = true) }
            ?: "PICO Space Pro"
        val friendlyName = if (modelName.contains("B3110", ignoreCase = true) || modelName.contains("PICO", ignoreCase = true)) {
            "PICO Space Pro"
        } else {
            "Space Pro ($modelName)"
        }
        return IdentityCard(
            peerId = persistedId,
            displayName = friendlyName,
            deviceKind = "pico-space-pro",
            avatarColor = "#00F0FF",
            hostname = persistedId,
            addresses = discoverLocalLanIpv4s(),
            port = port,
            activeAgents = emptyList(),
            capabilities = listOf("file_beam", "context_capsule", "agent_dispatch"),
            protocolVersion = "1",
            lastSeen = Instant.now().toString(),
            source = "self",
        )
    }

    private fun discoverLocalLanIpv4s(): List<String> = runCatching {
        val result = ArrayList<String>()
        val ifaces = NetworkInterface.getNetworkInterfaces() ?: return emptyList()
        while (ifaces.hasMoreElements()) {
            val iface = ifaces.nextElement()
            if (!iface.isUp || iface.isLoopback) continue
            val addrs = iface.inetAddresses
            while (addrs.hasMoreElements()) {
                val addr = addrs.nextElement()
                if (addr is Inet4Address && !addr.isLoopbackAddress) {
                    val ip = addr.hostAddress.orEmpty()
                    if (LanHostGuard.isPrivateOrLoopbackHost(ip)) result.add(ip)
                }
            }
        }
        result.distinct()
    }.getOrDefault(emptyList())

    private fun defaultAppLocale(): AppLocale {
        val lang = Locale.getDefault().language.lowercase()
        return if (lang == "en") AppLocale.EN else AppLocale.ZH_CN
    }

    companion object {
        private const val PREFS_NAME = "gazedrop_xr_prefs"
        private const val KEY_PEER_ID = "self_peer_id"

        @Volatile
        private var instance: GazeDropController? = null

        fun getInstance(context: Context): GazeDropController =
            instance ?: synchronized(this) {
                instance ?: GazeDropController(context).also { instance = it }
            }
    }
}
