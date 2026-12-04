package dev.gazedrop.xr.state

import android.content.Context
import android.net.Uri
import android.os.Build
import dev.gazedrop.xr.crypto.FileSizeLimitExceeded
import dev.gazedrop.xr.crypto.SharedPreferencesTrustPersistence
import dev.gazedrop.xr.crypto.TrustStore
import dev.gazedrop.xr.crypto.TrustedPeer
import dev.gazedrop.xr.crypto.X25519CyberSigil
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.model.DaemonConnectionState
import dev.gazedrop.xr.model.DeliveryFailure
import dev.gazedrop.xr.model.DeliveryPhase
import dev.gazedrop.xr.model.ContextCapsule
import dev.gazedrop.xr.model.EXCERPT_LIMIT
import dev.gazedrop.xr.model.ExcerptDraft
import dev.gazedrop.xr.model.ExcerptPreview
import dev.gazedrop.xr.model.GazeDropUiState
import dev.gazedrop.xr.model.GazeLockPhase
import dev.gazedrop.xr.model.GazeSession
import dev.gazedrop.xr.model.IdentityCard
import dev.gazedrop.xr.model.InboxItem
import dev.gazedrop.xr.model.OutgoingDelivery
import dev.gazedrop.xr.model.ReceiptEnd
import dev.gazedrop.xr.model.RadarPeerPlacement
import dev.gazedrop.xr.model.TransferRecord
import dev.gazedrop.xr.model.excerptRecipient
import dev.gazedrop.xr.model.withSharedExcerpt
import dev.gazedrop.xr.network.ExcerptUnsupportedException
import dev.gazedrop.xr.network.FileTransferWire
import dev.gazedrop.xr.network.GazeDropApiClient
import dev.gazedrop.xr.network.GazeDropJsonCodec
import dev.gazedrop.xr.network.LanHostGuard
import dev.gazedrop.xr.network.LocalPeerReceiverServer
import dev.gazedrop.xr.network.NsdPeerDiscovery
import dev.gazedrop.xr.network.ReceiptAccessEnded
import dev.gazedrop.xr.platform.ActivityBridge
import dev.gazedrop.xr.platform.LocalMediaProvider
import java.io.File
import java.io.IOException
import java.net.Inet4Address
import java.net.NetworkInterface
import java.time.Duration
import java.time.Instant
import java.util.UUID
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.sin
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.Call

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
                isSelected = card.peerId == selectedPeerId,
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

class GazeDropController private constructor(context: Context) {
    private val appContext = context.applicationContext
    private val prefs = appContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
    // T14: persistent pinning trust store; T15's device list collects trustedPeers to render
    // offline remembered rows and its forget menu calls forgetTrustedPeer/forgetLocalTunnel.
    private val trustStore = TrustStore(SharedPreferencesTrustPersistence(prefs))
    private val _trustedPeers = MutableStateFlow(trustStore.peers())
    val trustedPeers: StateFlow<List<TrustedPeer>> = _trustedPeers.asStateFlow()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val api = GazeDropApiClient()
    private val media = LocalMediaProvider(appContext)
    private val _state = MutableStateFlow(
        GazeDropUiState(
            locale = if (prefs.getString("locale", null) == AppLocale.EN.code) AppLocale.EN else AppLocale.ZH_CN,
            selfCard = buildSelfIdentityCard(9498),
            savedTunnelPeerId = prefs.getString("tunnel_peer_id", null),
        ),
    )
    val state: StateFlow<GazeDropUiState> = _state.asStateFlow()
    private var nearby = emptyList<IdentityCard>()
    private var companionPeers = emptyList<IdentityCard>()
    private var savedTunnel = localTunnelPeer(prefs.getString("tunnel_peer_id", null), "127.0.0.1",
        prefs.getInt("tunnel_port", 0), prefs.getString("tunnel_name", null))?.copy(source = "saved_tunnel")
    private var invitedPeer: IdentityCard? = null
    private var discoveryJob: Job? = null
    private var pairingJob: Job? = null
    private var fileSelectionJob: Job? = null
    // T37/M3: the in-flight outgoing upload (file or reviewed excerpt) and its live HTTP call.
    private var transferJob: Job? = null
    private var activeUploadCall: Call? = null
    private val receiptWakeups = mutableMapOf<String, Channel<Unit>>()
    private val receiptSlots = Semaphore(3)
    private var selecting = false
    private var started = false

    private val receiver = LocalPeerReceiverServer(
        context = appContext,
        selfProvider = { state.value.selfCard },
        onSessionEstablished = { session ->
            scope.launch {
                // Inbound tokens belong to the receiver and cannot authorize an outbound send.
                _state.update {
                    it.copy(incomingSessions = listOf(session) + it.incomingSessions.filterNot { prior ->
                        prior.peerId == session.peerId || !prior.isCurrent()
                    })
                }
            }
        },
        onIncomingConsentItem = { item ->
            scope.launch {
                if (item.isLocalHeadsetInbox) {
                    _state.update { it.copy(inbox = listOf(item) + it.inbox.pruneExcerptRows(Instant.now()).filterNot { prev -> prev.id == item.id }) }
                    item.transfer?.let(::recordTransfer)
                }
            }
        },
        onIncomingProgress = { id, progress ->
            _state.update { cur ->
                val items = cur.incomingProgress.toMutableList()
                val index = items.indexOfFirst { it.transferId == id }
                when {
                    progress == null -> if (index >= 0) items.removeAt(index)
                    index >= 0 -> items[index] = progress
                    else -> items.add(progress)
                }
                cur.copy(incomingProgress = items)
            }
        },
    )
    private val discovery = NsdPeerDiscovery(appContext, onPeersChanged = { devices ->
        scope.launch { nearby = devices; updatePeers() }
    }, onScanningChanged = { active -> scope.launch { _state.update { it.copy(nsdScanning = active) } } })

    fun startIfNeeded() {
        if (started) return
        started = true
        val port = receiver.start(scope)
        val identity = buildSelfIdentityCard(port ?: 9498)
        _state.update { it.copy(selfCard = identity, localReceiverPort = port) }
        updatePeers()
        discovery.start(identity, port)
        scope.launch {
            while (isActive) {
                refreshCompanion()
                delay(8_000)
            }
        }
    }

    fun toggleLocale() {
        val next = if (state.value.locale == AppLocale.ZH_CN) AppLocale.EN else AppLocale.ZH_CN
        prefs.edit().putString("locale", next.code).apply()
        _state.update { it.copy(locale = next, bannerMessage = null, bannerIsError = false) }
    }

    fun refreshDiscoveryNow() {
        if (!state.value.nsdScanning) discovery.start(state.value.selfCard, state.value.localReceiverPort)
        refreshCompanion()
    }

    private fun refreshCompanion() {
        if (discoveryJob?.isActive == true) return
        discoveryJob = scope.launch {
            val url = state.value.companionUrl
            val cur = state.value
            companionPeers = api.discoverCompanion(url, cur.selfCard.takeIf { cur.localReceiverPort != null })
            val host = companionPeers.firstOrNull { it.isCompanionHost }
            _state.update { cur ->
                cur.copy(daemonState = if (host == null) DaemonConnectionState.LAN_ONLY else DaemonConnectionState.CONNECTED,
                    incomingSessions = cur.incomingSessions.filter { it.isCurrent() }, inbox = cur.inbox.pruneExcerptRows(Instant.now()))
            }
            updatePeers()
        }
    }

    private fun updatePeers() {
        val cur = state.value
        val list = (listOfNotNull(invitedPeer, savedTunnel) + companionPeers + nearby).distinctBy { it.peerId }.filter { it.peerId.isNotBlank() && it.peerId != cur.selfCard.peerId }
        val id = cur.selectedPeerId?.takeIf { selected -> list.any { it.peerId == selected } }
            ?: list.firstOrNull()?.peerId?.takeIf { cur.systemShareRevision == 0L }
        val sessions = cur.sessions.filter { (peer, session) -> list.any { it.peerId == peer } && session.isCurrent() }
        val placements = RadarLayoutEngine.buildPlacements(list, sessions, id)
        _state.update { it.copy(peers = placements, selectedPeerId = id, sessions = sessions,
            confirmedSessionId = it.confirmedSessionId?.takeIf { code -> sessions[id]?.sessionId == code }).withRetryAvailability() }
        val query = state.value.deepLinkPendingPeer ?: return
        val match = RadarLayoutEngine.matchDeepLinkPeer(list, query, query, query) ?: return
        _state.update { it.copy(deepLinkPendingPeer = null) }
        selectPeer(match.peerId)
    }

    fun selectPeer(peerId: String) {
        if (state.value.selectedPeerId == peerId || state.value.isUploading) return
        pairingJob?.cancel()
        _state.update { cur -> cur.clearOutgoingFocus().copy(selectedPeerId = peerId, confirmedSessionId = null,
            lockPhase = GazeLockPhase.IDLE, bannerMessage = null, bannerIsError = false,
            peers = cur.peers.map { it.copy(isSelected = it.peer.peerId == peerId) }) }
    }

    fun lockPeerNow(peerId: String) {
        if (pairingJob?.isActive == true || state.value.isUploading) return
        val peer = state.value.peers.firstOrNull { it.peer.peerId == peerId }?.peer ?: return
        val url = peer.primaryTargetUrl(state.value.companionUrl)
        _state.update { it.copy(lockPhase = GazeLockPhase.HANDSHAKING, confirmedSessionId = null,
            bannerMessage = null, bannerIsError = false).withRetryAvailability() }
        pairingJob = scope.launch {
            val result = api.performDirectX25519Handshake(url, state.value.selfCard, expectedPeerId = peerId)
            if (!isActive || state.value.selectedPeerId != peerId) return@launch
            val session = result.getOrNull()
            if (session == null || session.peerId != peerId || session.sigil.isBlank() ||
                session.sessionToken.isBlank() || !session.isCurrent()) {
                _state.update { it.copy(lockPhase = GazeLockPhase.ERROR) }
                errorMessage("配对失败。请确认对方已打开 GazeDrop，再试一次。", "Pairing failed. Check that the other device has GazeDrop open and try again.")
            } else {
                _state.update { it.copy(sessions = it.sessions + (peerId to session),
                    lockPhase = GazeLockPhase.LOCKED) }
                updatePeers()
            }
        }
    }

    fun confirmPairing(sessionId: String) {
        val session = state.value.activeSessionForSelected ?: return
        if (session.sessionId == sessionId && session.isCurrent())
            _state.update { it.copy(confirmedSessionId = sessionId).withRetryAvailability() }
    }

    fun rememberLocalTunnel() {
        val cur = state.value
        val peer = cur.selectedPeer?.peer ?: return
        val session = cur.activeSessionForSelected ?: return
        if (peer.source != "local_invitation" || session.sessionId != cur.confirmedSessionId ||
            session.peerId != peer.peerId || !session.isCurrent()) return
        // Save only the loopback destination. The next launch performs a new verified handshake.
        val saved = peer.copy(source = "saved_tunnel", displayName = session.peerName)
        savedTunnel = saved
        invitedPeer = null
        prefs.edit().putString("tunnel_peer_id", peer.peerId).putInt("tunnel_port", peer.port)
            .putString("tunnel_name", session.peerName).apply()
        // T14: pin the remembered peer so it survives restart and T15 can render an offline row.
        trustStore.pinIdentity(saved.peerId, saved.displayName, saved.deviceKind)
        _trustedPeers.value = trustStore.peers()
        _state.update { it.copy(savedTunnelPeerId = peer.peerId) }
        updatePeers()
    }

    /** T14/T15 seam: pin any selected peer after the four-symbol confirmation (TOFU). */
    fun rememberTrustedPeer(peer: IdentityCard): TrustedPeer {
        val pinned = trustStore.pinIdentity(peer.peerId, peer.displayName, peer.deviceKind)
        _trustedPeers.value = trustStore.peers()
        return pinned
    }

    /** T14/T15 seam: forget a pinned peer (device menu "Forget this connection"). */
    fun forgetTrustedPeer(peerId: String) {
        if (trustStore.revoke(peerId)) _trustedPeers.value = trustStore.peers()
    }

    fun forgetLocalTunnel() {
        val peer = savedTunnel ?: return
        if (state.value.isUploading || state.value.selectedPeerId != peer.peerId) return
        releaseLockForSelected()
        savedTunnel = null
        if (invitedPeer?.peerId == peer.peerId) invitedPeer = null
        prefs.edit().remove("tunnel_peer_id").remove("tunnel_port").remove("tunnel_name").apply()
        trustStore.revoke(peer.peerId)
        _trustedPeers.value = trustStore.peers()
        _state.update { it.copy(savedTunnelPeerId = null) }
        updatePeers()
    }

    fun releaseLockForSelected() {
        val cur = state.value
        if (cur.isUploading) return
        val peer = cur.selectedPeerId ?: return
        pairingJob?.cancel()
        _state.update { it.copy(sessions = it.sessions - peer, confirmedSessionId = null,
            lockPhase = GazeLockPhase.IDLE) }
        updatePeers()
    }

    fun requestPickLocalFile() {
        if (selecting || state.value.isUploading) return
        val revision = state.value.systemShareRevision
        selecting = ActivityBridge.requestFilePick { uri ->
            selecting = false
            if (uri != null && state.value.systemShareRevision == revision) loadSelectedFile(uri)
        }
        if (!selecting) errorMessage("系统文件选择器不可用，请重新打开主窗口。", "File picker unavailable. Reopen the main window.")
    }

    fun prepareSharedFile(uri: Uri?) {
        if (state.value.isUploading) {
            errorMessage("正在发送文件。请等发送结束后再分享。", "A file is being sent. Share again after it finishes.")
            return
        }
        if (uri == null) reportInvalidShare() else loadSelectedFile(uri, systemShare = true)
    }

    /** T22: an unusable system share (non-file/unsupported/oversized) only prompts; the ready draft stays. */
    fun reportInvalidShare() = errorMessage("请分享一份可读取的文件，或最多 4 KB 的纯文本。",
        "Share one readable file or up to 4 KB of plain text.")

    private fun loadSelectedFile(uri: Uri, systemShare: Boolean = false) {
        if (state.value.isUploading) return
        fileSelectionJob?.cancel()
        fileSelectionJob = scope.launch {
            val picked = withContext(Dispatchers.IO) {
                runCatching { media.describePickedUri(uri)?.takeIf { media.openUriStream(uri)?.use { true } == true } }.getOrNull()
            }
            if (picked == null) {
                // T22: an unreadable share/pick only shows the notice; the existing draft,
                // selected peer and confirmed pairing are preserved (see SystemShareEntryPolicy).
                errorMessage("无法读取所选文件，请重新选择。", "Could not read this file. Choose another file.")
            } else {
                if (systemShare) pairingJob?.cancel()
                _state.update { current ->
                    if (systemShare) SystemShareEntryPolicy.acceptedSystemFile(current, picked)
                    else SystemShareEntryPolicy.acceptedPickedFile(current, picked)
                }
            }
        }
    }

    fun setExcerptMode(excerpt: Boolean) {
        if (state.value.isUploading) return
        fileSelectionJob?.cancel()
        _state.update { it.clearOutgoingFocus().copy(composingExcerpt = excerpt, bannerMessage = null, bannerIsError = false) }
    }

    fun editExcerpt(text: String) {
        if (!state.value.composingExcerpt || state.value.isUploading) return
        if (text.length > EXCERPT_LIMIT || text.toByteArray(Charsets.UTF_8).size > EXCERPT_LIMIT) {
            errorMessage("摘录最多为 4 KB，请缩短文字。", "Shorten the excerpt to 4 KB or less.")
            return
        }
        fileSelectionJob?.cancel()
        _state.update { it.copy(excerptDraft = ExcerptDraft(text), bannerMessage = null, bannerIsError = false) }
    }

    fun previewExcerpt() {
        val cur = state.value
        if (!cur.composingExcerpt || cur.isUploading) return
        val reviewed = cur.excerptDraft.reviewed()
        if (reviewed == null) reportInvalidShare()
        else _state.update { it.copy(excerptDraft = reviewed, bannerMessage = null, bannerIsError = false) }
    }

    fun prepareSharedExcerpt(text: String) {
        if (state.value.isUploading) {
            errorMessage("当前正在发送，请稍后再分享。", "Wait for the current send to finish.")
            return
        }
        val shared = state.value.withSharedExcerpt(text)
        if (shared == null) {
            reportInvalidShare()
            return
        }
        pairingJob?.cancel()
        fileSelectionJob?.cancel()
        _state.update { it.beginSystemShare().copy(composingExcerpt = true, excerptDraft = shared.excerptDraft) }
    }

    fun sendExcerpt(preview: ExcerptPreview, peerId: String, sessionId: String) {
        val cur = state.value
        if (selecting || fileSelectionJob?.isActive == true) return
        val session = cur.excerptRecipient(preview, peerId, sessionId, Instant.now())
        if (session == null) {
            if (cur.currentOutgoing == null && !cur.isUploading) {
                if (cur.activeSessionForSelected?.isCurrent() == false) releaseLockForSelected()
                errorMessage("请重新核对接收设备与摘录预览。", "Check the recipient and review the excerpt again.")
            }
            return
        }
        val id = UUID.randomUUID().toString()
        val title = if (cur.locale == AppLocale.ZH_CN) "文字摘录" else "Text excerpt"
        val outgoing = OutgoingDelivery(attemptId = id, filename = title, mimeType = "text/plain", peerId = peerId,
            peerName = session.peerName, sessionId = sessionId, startedAt = Instant.now().toString(),
            isExcerpt = true, phase = DeliveryPhase.TRANSFERRING)
        val capsule = ContextCapsule(id = id, summary = preview.text)
        _state.update { it.startOutgoing(outgoing) }
        val job = scope.launch {
            try {
                val item = api.sendCapsuleDirect(session.targetUrl, session, capsule).getOrThrow()
                val sent = outgoing.afterExcerptUpload(item, id)
                _state.update { state ->
                    val updated = state.updateOutgoing(id) { sent }
                    if (sent.phase == DeliveryPhase.FAILED) updated else updated.copy(excerptDraft = ExcerptDraft())
                }
                if (sent.awaitsDecision) observeDecision(id, session, item.id, capsuleId = id)
            } catch (e: CancellationException) {
                _state.update { it.updateOutgoing(id) { current -> current.cancelledByUser() } }
                throw e
            } catch (e: Exception) {
                val cancelled = !currentCoroutineContext().isActive
                val failure = when {
                    cancelled -> DeliveryFailure.CANCELLED
                    e is ExcerptUnsupportedException -> DeliveryFailure.EXCERPT_UNSUPPORTED
                    !session.isCurrent() -> DeliveryFailure.PAIRING_EXPIRED
                    else -> DeliveryFailure.DELIVERY_UNCONFIRMED
                }
                _state.update { it.updateOutgoing(id) { current ->
                    current.copy(phase = DeliveryPhase.FAILED, failure = failure)
                }.withRetryAvailability() }
            }
        }
        registerTransferJob(job)
    }

    fun beamActivePayload() {
        val cur = state.value
        val file = cur.pickedFile ?: return
        val peer = cur.selectedPeer?.peer ?: return
        val session = cur.activeSessionForSelected ?: return
        if (cur.composingExcerpt || cur.isUploading || selecting || fileSelectionJob?.isActive == true ||
            session.peerId != peer.peerId || cur.confirmedSessionId != session.sessionId) return
        if (!session.isCurrent()) {
            releaseLockForSelected()
            errorMessage("配对已过期，请重新配对。", "This pairing has expired. Pair again.")
            return
        }

        val attemptId = UUID.randomUUID().toString()
        val delivery = OutgoingDelivery(
            attemptId = attemptId, filename = file.displayName, mimeType = file.mimeType,
            peerId = peer.peerId, peerName = session.peerName.ifBlank { peer.displayName },
            sessionId = session.sessionId, startedAt = Instant.now().toString(),
        )
        _state.update { it.startOutgoing(delivery) }
        val job = scope.launch {
            try {
                val (sha, size) = withContext(Dispatchers.IO) {
                    if (file.sizeBytes > FileTransferWire.maxFileBytes) throw FileSizeLimitExceeded()
                    val jobContext = currentCoroutineContext()
                    media.openUriStream(file.uri)?.use { input ->
                        X25519CyberSigil.sha256Hex(input, FileTransferWire.maxFileBytes) { jobContext.ensureActive() }
                    } ?: throw IOException("unreadable")
                }
                if (!session.isCurrent()) throw ReceiptAccessEnded()
                _state.update { it.updateOutgoing(attemptId) { current ->
                    current.copy(phase = DeliveryPhase.TRANSFERRING, bytesSent = 0, totalBytes = size)
                } }
                val receipt = api.uploadStreamDirect(
                    targetBaseUrl = session.targetUrl,
                    session = session,
                    sender = cur.selfCard,
                    filename = file.displayName,
                    mimeType = file.mimeType,
                    kind = if (file.mimeType.startsWith("image/")) "image" else "file",
                    totalBytes = size,
                    sha256 = sha,
                    requireConsent = true,
                    openInputStream = { media.openUriStream(file.uri) ?: throw IOException("unreadable") },
                    onProgress = { bytes, total, speed ->
                        _state.update { it.updateOutgoing(attemptId) { current ->
                            val flushed = bytes == total
                            current.copy(phase = if (flushed) DeliveryPhase.VERIFYING else DeliveryPhase.TRANSFERRING,
                                bytesSent = bytes, totalBytes = total, speedBytesPerSecond = speed.takeIf { !flushed && it > 0 })
                        } }
                    },
                    onCallReady = { call -> activeUploadCall = call },
                ).getOrThrow()
                _state.update { it.updateOutgoing(attemptId) { current -> current.afterUpload(receipt) }.copy(pickedFile = null) }
                if (receipt.status == "pending_approval") observeDecision(attemptId, session, receipt.transferId)
            } catch (e: CancellationException) {
                _state.update { it.updateOutgoing(attemptId) { current -> current.cancelledByUser() }.withRetryAvailability() }
                throw e
            } catch (e: Exception) {
                val cancelled = !currentCoroutineContext().isActive
                _state.update { it.updateOutgoing(attemptId) { current ->
                    val failure = when {
                        cancelled -> DeliveryFailure.CANCELLED
                        e is FileSizeLimitExceeded -> DeliveryFailure.FILE_TOO_LARGE
                        e is ReceiptAccessEnded -> DeliveryFailure.PAIRING_EXPIRED
                        current.phase == DeliveryPhase.PREPARING -> DeliveryFailure.FILE_UNREADABLE
                        else -> DeliveryFailure.DELIVERY_UNCONFIRMED
                    }
                    current.copy(phase = DeliveryPhase.FAILED, speedBytesPerSecond = null, failure = failure)
                }.withRetryAvailability() }
            }
        }
        registerTransferJob(job)
    }

    fun returnToFileDraft() {
        _state.update { cur ->
            if (cur.isUploading) cur else cur.clearOutgoingFocus().copy(bannerMessage = null, bannerIsError = false)
        }
    }

    fun retryOutgoing(attemptId: String) {
        val cur = state.value.withRetryAvailability()
        val current = cur.currentOutgoing ?: return
        if (current.attemptId == attemptId && current.canRetry) beamActivePayload()
        else _state.update { it.withRetryAvailability() }
    }

    /**
     * T37/M3: stop the active outgoing upload. The OkHttp call is cancelled first so the socket
     * and the streaming body abort immediately (blocking IO is not cooperative with coroutine
     * cancellation); the upload job is then cancelled and the delivery is parked in a retryable
     * CANCELLED state. The HUD stop action (T38/A) calls this.
     */
    fun cancelActiveTransfer() {
        activeUploadCall?.cancel()
        val job = transferJob ?: return
        if (job.isActive) job.cancel(CancellationException("user cancelled transfer"))
    }

    private fun registerTransferJob(job: Job) {
        transferJob = job
        job.invokeOnCompletion {
            if (transferJob === job) transferJob = null
            activeUploadCall = null
        }
    }

    fun checkReceipt(attemptId: String) {
        if (state.value.outgoingDeliveries.any { it.attemptId == attemptId && it.canCheckReceipt }) {
            receiptWakeups[attemptId]?.trySend(Unit)
        }
    }

    private fun observeDecision(attemptId: String, session: GazeSession, transferId: String, capsuleId: String? = null) {
        val wakeup = Channel<Unit>(Channel.CONFLATED)
        receiptWakeups[attemptId] = wakeup
        scope.launch {
            val expiresAt = Instant.parse(session.expiresAt)
            var interval = 2_000L
            try {
                while (session.isCurrent()) {
                    val remaining = Duration.between(Instant.now(), expiresAt)
                    val wait = minOf(Duration.ofMillis(interval), remaining).toMillis().coerceAtLeast(1)
                    withTimeoutOrNull(wait) { wakeup.receive() }
                    if (!session.isCurrent()) break
                    val result = receiptSlots.withPermit {
                        if (!session.isCurrent()) return@withPermit null
                        _state.update { it.updateOutgoing(attemptId) { item ->
                            if (item.canCheckReceipt) item.copy(isCheckingReceipt = true) else item
                        } }
                        if (capsuleId == null) {
                            api.fetchTransferReceipt(session.targetUrl, session, transferId).map { receipt ->
                                { current: OutgoingDelivery -> current.afterReceipt(receipt) }
                            }
                        } else {
                            api.fetchCapsuleReceipt(session.targetUrl, session, transferId, capsuleId).map { receipt ->
                                { current: OutgoingDelivery -> current.afterExcerptReceipt(receipt, capsuleId) }
                            }
                        }
                    } ?: break
                    _state.update { it.updateOutgoing(attemptId) { item ->
                        item.finishReceiptCheck(session.isCurrent(), result.exceptionOrNull() is ReceiptAccessEnded, result.getOrNull())
                    } }
                    if (state.value.outgoingDeliveries.none { it.attemptId == attemptId && it.awaitsDecision }) return@launch
                    interval = (interval * 2).coerceAtMost(20_000L)
                }
                // The loop also ends when the original pairing expires before a request starts.
                _state.update { it.updateOutgoing(attemptId) { item -> item.stopChecking(ReceiptEnd.PAIRING_EXPIRED) } }
            } finally {
                receiptWakeups.remove(attemptId)
                wakeup.close()
            }
        }
    }

    fun approveConsentItem(item: InboxItem) = decide(item, save = true)
    fun rejectConsentItem(item: InboxItem) = decide(item, save = false)

    internal suspend fun savedExcerpts(before: SavedExcerptEntry?) = withContext(Dispatchers.IO) {
        savedExcerptPage(appContext.filesDir, before)
    }

    internal suspend fun savedExcerptText(id: String) = withContext(Dispatchers.IO) {
        readAcceptedExcerpt(appContext.filesDir, id)
    }

    private fun decide(request: InboxItem, save: Boolean) {
        val cur = state.value
        val item = cur.inbox.firstOrNull { it.id == request.id && it.sessionId == request.sessionId &&
            it.kind == request.kind && it.capsuleId == request.capsuleId && it.status == "pending_approval" } ?: return
        if (!item.isLocalHeadsetInbox || item.id in cur.pendingDecisions) return
        _state.update { it.copy(pendingDecisions = it.pendingDecisions + item.id, bannerMessage = null, bannerIsError = false) }
        scope.launch {
            try {
                val path = withContext(Dispatchers.IO) {
                    when {
                        item.kind == "text_excerpt" -> {
                            var savedPath = ""
                            val recorded = receiver.recordExcerptDecision(item.id, item.capsuleId, save) {
                                if (save) {
                                    val text = item.capsule?.summary ?: throw IOException("No excerpt")
                                    savedPath = writeAcceptedExcerpt(appContext.filesDir, item.id, text)
                                }
                            }
                            savedPath.takeIf { recorded }
                        }
                        !save -> { receiver.rejectLocalFile(item.id); "" }
                        item.transfer != null -> receiver.approveLocalFile(item.id) ?: throw IOException("write_failed")
                        item.capsule != null -> {
                            val dir = File(appContext.filesDir, "gazedrop_inbox").apply { mkdirs() }
                            val local = File(dir, "${item.id}.agctx.json")
                            local.writeText(GazeDropJsonCodec.encodeContextCapsule(item.capsule).toString())
                            local.absolutePath
                        }
                        else -> throw IOException("no_payload")
                    }
                }
                if (path == null) {
                    _state.update { it.copy(inbox = it.inbox.filterNot { row -> row.id == item.id && row.status == "pending_approval" }) }
                    errorMessage("此摘录请求已失效。", "This excerpt request is no longer active.")
                    return@launch
                }
                val status = if (save) "saved" else "rejected"
                _state.update { st -> st.copy(inbox = st.inbox.map {
                    if (it.id == item.id) it.copy(status = status, savedPath = path, decidedAt = Instant.now().toString()) else it
                }) }
                item.transfer?.let { recordTransfer(it.copy(status = status, recipientDecision = status)) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                errorMessage("文件处理失败，请检查剩余空间后重试。", "Could not finish. Check available storage and try again.")
            } finally {
                _state.update { it.copy(pendingDecisions = it.pendingDecisions - item.id) }
            }
        }
    }

    private fun recordTransfer(record: TransferRecord) {
        _state.update { cur ->
            val updated = cur.transfers.toMutableList()
            val index = updated.indexOfFirst {
                it.transferId == record.transferId && it.direction == record.direction &&
                    it.peerId == record.peerId && it.sessionId == record.sessionId
            }
            if (index == -1) updated.add(0, record) else updated[index] = record
            cur.copy(transfers = updated.take(64))
        }
    }

    fun dismissBanner() { _state.update { it.copy(bannerMessage = null, bannerIsError = false) } }

    fun showStageUnavailable() = errorMessage("空间视图暂时无法打开。", "Space view is unavailable.")

    private fun errorMessage(zh: String, en: String) {
        _state.update { it.copy(bannerMessage = if (it.locale == AppLocale.ZH_CN) zh else en, bannerIsError = true) }
    }

    fun handleDeepLink(uri: Uri?) {
        if (uri?.scheme != "gazedrop" || uri.host != "beam") return
        val peerId = uri.getQueryParameter("peer")
        val host = uri.getQueryParameter("host")
        val label = uri.getQueryParameter("name")
        val invite = localTunnelPeer(peerId, host, uri.getQueryParameter("port")?.toIntOrNull(), label)
        if (invite != null) {
            // Provisioning may offer a second ADB reverse tunnel. No network traffic is initiated
            // until the user selects Pair, where the responder must prove the exact invited ID.
            val known = savedTunnel?.takeIf { it.peerId == invite.peerId && it.port == invite.port }
            if (known == null && state.value.sessions[invite.peerId]?.targetUrl != invite.primaryTargetUrl()) {
                _state.update { cur -> cur.copy(sessions = cur.sessions - invite.peerId,
                    confirmedSessionId = cur.confirmedSessionId?.takeUnless { cur.sessions[invite.peerId]?.sessionId == it }) }
            }
            invitedPeer = invite.takeIf { known == null }
            updatePeers()
            selectPeer(invite.peerId)
            return
        }
        val query = peerId ?: host ?: label
        if (!query.isNullOrBlank()) {
            _state.update { it.copy(deepLinkPendingPeer = query) }
            updatePeers()
        }
    }

    fun handleSpatialBackAction(): Boolean {
        if (!state.value.bannerIsError) return false
        dismissBanner()
        return true
    }

    private fun GazeSession.isCurrent() = status == "locked" &&
        runCatching { Instant.parse(expiresAt).isAfter(Instant.now()) }.getOrDefault(false)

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
            avatarColor = "#205B89",
            hostname = persistedId,
            addresses = discoverLocalLanIpv4s(),
            port = port,
            activeAgents = emptyList(),
            capabilities = listOf("file_beam", "context_capsule", "text_excerpt"),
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

internal fun localTunnelPeer(id: String?, host: String?, port: Int?, name: String?): IdentityCard? {
    if (host != "127.0.0.1" || port == null || port !in 1024..65535 ||
        id == null || !id.matches(Regex("[A-Za-z0-9_.-]{1,80}"))) return null
    return IdentityCard(peerId = id, displayName = name?.take(64)?.takeIf { it.isNotBlank() } ?: id,
        deviceKind = "mac", addresses = listOf("127.0.0.1"), port = port, source = "local_invitation")
}
