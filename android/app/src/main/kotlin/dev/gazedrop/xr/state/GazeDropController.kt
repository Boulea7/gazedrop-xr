package dev.gazedrop.xr.state

import android.content.Context
import android.net.Uri
import android.os.Build
import dev.gazedrop.xr.crypto.X25519CyberSigil
import dev.gazedrop.xr.model.AppLocale
import dev.gazedrop.xr.model.BeamArcState
import dev.gazedrop.xr.model.DaemonConnectionState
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
import java.io.File
import java.io.IOException
import java.net.Inet4Address
import java.net.NetworkInterface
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
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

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
                    _state.update { it.copy(inbox = listOf(item) + it.inbox.filterNot { prev -> prev.id == item.id }) }
                    item.transfer?.let(::recordTransfer)
                }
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
                    incomingSessions = cur.incomingSessions.filter { it.isCurrent() })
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
            confirmedSessionId = it.confirmedSessionId?.takeIf { code -> sessions[id]?.sessionId == code }) }
        val query = state.value.deepLinkPendingPeer ?: return
        val match = RadarLayoutEngine.matchDeepLinkPeer(list, query, query, query) ?: return
        _state.update { it.copy(deepLinkPendingPeer = null) }
        selectPeer(match.peerId)
    }

    fun selectPeer(peerId: String) {
        if (state.value.selectedPeerId == peerId || state.value.beamArc.active) return
        pairingJob?.cancel()
        _state.update { cur -> cur.copy(selectedPeerId = peerId, confirmedSessionId = null,
            lockPhase = GazeLockPhase.IDLE, bannerMessage = null, bannerIsError = false,
            peers = cur.peers.map { it.copy(isSelected = it.peer.peerId == peerId) }) }
    }

    fun lockPeerNow(peerId: String) {
        if (pairingJob?.isActive == true) return
        val peer = state.value.peers.firstOrNull { it.peer.peerId == peerId }?.peer ?: return
        val url = peer.primaryTargetUrl(state.value.companionUrl)
        _state.update { it.copy(lockPhase = GazeLockPhase.HANDSHAKING, confirmedSessionId = null,
            bannerMessage = null, bannerIsError = false) }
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
            _state.update { it.copy(confirmedSessionId = sessionId) }
    }

    fun rememberLocalTunnel() {
        val cur = state.value
        val peer = cur.selectedPeer?.peer ?: return
        val session = cur.activeSessionForSelected ?: return
        if (peer.source != "local_invitation" || session.sessionId != cur.confirmedSessionId ||
            session.peerId != peer.peerId || !session.isCurrent()) return
        // Save only the loopback destination. The next launch performs a new verified handshake.
        savedTunnel = peer.copy(source = "saved_tunnel", displayName = session.peerName)
        invitedPeer = null
        prefs.edit().putString("tunnel_peer_id", peer.peerId).putInt("tunnel_port", peer.port)
            .putString("tunnel_name", session.peerName).apply()
        _state.update { it.copy(savedTunnelPeerId = peer.peerId) }
        updatePeers()
    }

    fun forgetLocalTunnel() {
        val peer = savedTunnel ?: return
        if (state.value.selectedPeerId != peer.peerId) return
        releaseLockForSelected()
        savedTunnel = null
        if (invitedPeer?.peerId == peer.peerId) invitedPeer = null
        prefs.edit().remove("tunnel_peer_id").remove("tunnel_port").remove("tunnel_name").apply()
        _state.update { it.copy(savedTunnelPeerId = null) }
        updatePeers()
    }

    fun releaseLockForSelected() {
        val cur = state.value
        val peer = cur.selectedPeerId ?: return
        pairingJob?.cancel()
        _state.update { it.copy(sessions = it.sessions - peer, confirmedSessionId = null,
            lockPhase = GazeLockPhase.IDLE) }
        updatePeers()
    }

    fun requestPickLocalFile() {
        if (selecting || state.value.beamArc.active) return
        val revision = state.value.systemShareRevision
        selecting = ActivityBridge.requestFilePick { uri ->
            selecting = false
            if (uri != null && state.value.systemShareRevision == revision) loadSelectedFile(uri)
        }
        if (!selecting) errorMessage("系统文件选择器不可用，请重新打开主窗口。", "File picker unavailable. Reopen the main window.")
    }

    fun prepareSharedFile(uri: Uri?) {
        if (state.value.beamArc.active) {
            errorMessage("正在发送文件。请等发送结束后再分享。", "A file is being sent. Share again after it finishes.")
            return
        }
        pairingJob?.cancel()
        fileSelectionJob?.cancel()
        _state.update { it.beginSystemShare() }
        if (uri == null) {
            errorMessage("请从系统分享一份可读取的文件，或点选文件。", "Share one readable file, or choose a file here.")
            return
        }
        loadSelectedFile(uri)
    }

    private fun loadSelectedFile(uri: Uri) {
        if (state.value.beamArc.active) return
        fileSelectionJob?.cancel()
        _state.update { it.copy(pickedFile = null) }
        fileSelectionJob = scope.launch {
            val picked = withContext(Dispatchers.IO) { media.describePickedUri(uri) }
            if (picked == null) {
                errorMessage("无法读取所选文件，请重新选择。", "Could not read this file. Choose another file.")
            } else {
                _state.update { it.copy(pickedFile = picked, beamArc = BeamArcState(), bannerMessage = null, bannerIsError = false) }
            }
        }
    }

    fun beamActivePayload() {
        val cur = state.value
        val file = cur.pickedFile ?: return
        val peer = cur.selectedPeer?.peer ?: return
        val session = cur.activeSessionForSelected ?: return
        if (cur.beamArc.active || cur.confirmedSessionId != session.sessionId) return
        if (!session.isCurrent()) {
            releaseLockForSelected()
            errorMessage("配对已过期，请重新配对。", "This pairing has expired. Pair again.")
            return
        }

        _state.update { it.copy(beamArc = BeamArcState(active = true, targetPeerId = peer.peerId,
            targetPeerName = peer.displayName, payloadLabel = file.displayName), bannerMessage = null, bannerIsError = false) }
        scope.launch {
            try {
                val (sha, size) = withContext(Dispatchers.IO) {
                    media.openUriStream(file.uri)?.use { X25519CyberSigil.sha256Hex(it) } ?: throw IOException("unreadable")
                }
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
                    onProgress = { bytes, total, _ ->
                        _state.update { it.copy(beamArc = it.beamArc.copy(bytesSent = bytes, totalBytes = total,
                            progress = if (total == 0L) 0f else (bytes.toFloat() / total).coerceIn(0f, 1f))) }
                    },
                ).getOrThrow()
                val sent = receipt.copy(direction = "send", peerName = peer.displayName, peerId = peer.peerId,
                    filename = file.displayName, totalBytes = size, sessionId = session.sessionId)
                recordTransfer(sent)
                _state.update { it.copy(pickedFile = null, beamArc = it.beamArc.copy(active = false,
                    verifiedReceipt = true, receiptId = sent.transferId, completedSha256 = sha, bytesSent = size, progress = 1f)) }
                if (sent.status == "pending_approval") observeDecision(session, sent)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                _state.update { it.copy(beamArc = it.beamArc.copy(active = false)) }
                errorMessage("传输未能确认。请检查对方的收件箱和网络，然后重试。", "Delivery could not be confirmed. Check the receiver’s inbox and network before retrying.")
            }
        }
    }

    private suspend fun observeDecision(session: GazeSession, sent: TransferRecord) {
        var interval = 2_000L
        while (session.isCurrent()) {
            delay(interval)
            val receipt = api.fetchTransferReceipt(session.targetUrl, session, sent.transferId).getOrNull()
            if (receipt != null && receipt.transferId == sent.transferId &&
                receipt.sha256.equals(sent.sha256, ignoreCase = true) && receipt.status in setOf("completed", "rejected", "saved")) {
                recordTransfer(sent.copy(status = receipt.status))
                return
            }
            interval = (interval * 2).coerceAtMost(20_000L)
        }
    }

    fun approveConsentItem(item: InboxItem) = decide(item, save = true)
    fun rejectConsentItem(item: InboxItem) = decide(item, save = false)

    private fun decide(item: InboxItem, save: Boolean) {
        val cur = state.value
        if (!item.isLocalHeadsetInbox || item.id in cur.pendingDecisions ||
            cur.inbox.none { it.id == item.id && it.status == "pending_approval" }) return
        _state.update { it.copy(pendingDecisions = it.pendingDecisions + item.id, bannerMessage = null, bannerIsError = false) }
        scope.launch {
            try {
                val path = withContext(Dispatchers.IO) {
                    when {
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
                val status = if (save) "saved" else "rejected"
                _state.update { st -> st.copy(inbox = st.inbox.map {
                    if (it.id == item.id) it.copy(status = status, savedPath = path, decidedAt = Instant.now().toString()) else it
                }) }
                item.transfer?.let { recordTransfer(it.copy(status = status)) }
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
            val index = updated.indexOfFirst { it.transferId == record.transferId && it.direction == record.direction }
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
            capabilities = listOf("file_beam", "context_capsule"),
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
