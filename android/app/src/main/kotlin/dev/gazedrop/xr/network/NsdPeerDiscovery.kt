package dev.gazedrop.xr.network

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.net.wifi.WifiManager
import android.os.Build
import dev.gazedrop.xr.model.ActiveAgentInfo
import dev.gazedrop.xr.model.IdentityCard
import java.time.Instant
import java.util.concurrent.ConcurrentHashMap

/**
 * Real Android NsdManager LAN peer browser + advertiser for `_gazedrop._tcp.`.
 * Parses exact TXT keys matching `gazedropd`: `v`, `id`, `name`, `kind`, `color`, `caps`, `agents`.
 */
class NsdPeerDiscovery(
    context: Context,
    private val onPeersChanged: (List<IdentityCard>) -> Unit,
    private val onScanningChanged: (Boolean) -> Unit,
) {
    private val appContext = context.applicationContext
    private val nsdManager = appContext.getSystemService(Context.NSD_SERVICE) as? NsdManager
    private val wifiManager = appContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager

    private val discoveredByServiceName = ConcurrentHashMap<String, IdentityCard>()
    private var multicastLock: WifiManager.MulticastLock? = null
    private var discoveryListener: NsdManager.DiscoveryListener? = null
    private var registrationListener: NsdManager.RegistrationListener? = null
    private var registeredServiceName: String? = null
    private var localPeerId: String = ""

    fun start(selfCard: IdentityCard, advertisePort: Int?) {
        stop()
        localPeerId = selfCard.peerId
        val manager = nsdManager ?: return

        runCatching {
            multicastLock = wifiManager?.createMulticastLock("gazedrop-nsd-lock")?.apply {
                setReferenceCounted(false)
                acquire()
            }
        }

        if (advertisePort != null && advertisePort in 1024..65535) {
            registerSelfService(manager, selfCard, advertisePort)
        }

        val listener = object : NsdManager.DiscoveryListener {
            override fun onDiscoveryStarted(regType: String) {
                onScanningChanged(true)
            }

            override fun onServiceFound(serviceInfo: NsdServiceInfo) {
                if (!serviceInfo.serviceType.contains("_gazedrop")) return
                if (serviceInfo.serviceName == registeredServiceName) return
                resolveService(manager, serviceInfo)
            }

            override fun onServiceLost(serviceInfo: NsdServiceInfo) {
                if (discoveredByServiceName.remove(serviceInfo.serviceName) != null) {
                    emitPeers()
                }
            }

            override fun onDiscoveryStopped(serviceType: String) {
                onScanningChanged(false)
            }

            override fun onStartDiscoveryFailed(serviceType: String, errorCode: Int) {
                onScanningChanged(false)
            }

            override fun onStopDiscoveryFailed(serviceType: String, errorCode: Int) {
                onScanningChanged(false)
            }
        }
        discoveryListener = listener
        runCatching {
            manager.discoverServices(SERVICE_TYPE, NsdManager.PROTOCOL_DNS_SD, listener)
        }.onFailure {
            onScanningChanged(false)
        }
    }

    private fun registerSelfService(manager: NsdManager, selfCard: IdentityCard, port: Int) {
        val serviceInfo = NsdServiceInfo().apply {
            serviceName = "GazeDrop-${selfCard.peerId.take(8)}"
            serviceType = SERVICE_TYPE
            setPort(port)
            setAttribute("v", "1")
            setAttribute("id", selfCard.peerId)
            setAttribute("name", selfCard.displayName)
            setAttribute("kind", selfCard.deviceKind)
            setAttribute("color", selfCard.avatarColor)
            setAttribute("caps", selfCard.capabilities.joinToString(","))
            if (selfCard.activeAgents.isNotEmpty()) {
                setAttribute("agents", selfCard.activeAgents.joinToString(",") { it.name })
            }
        }
        val listener = object : NsdManager.RegistrationListener {
            override fun onServiceRegistered(info: NsdServiceInfo) {
                registeredServiceName = info.serviceName
            }

            override fun onRegistrationFailed(serviceInfo: NsdServiceInfo, errorCode: Int) = Unit
            override fun onServiceUnregistered(arg0: NsdServiceInfo) {
                registeredServiceName = null
            }

            override fun onUnregistrationFailed(serviceInfo: NsdServiceInfo, errorCode: Int) = Unit
        }
        registrationListener = listener
        runCatching {
            manager.registerService(serviceInfo, NsdManager.PROTOCOL_DNS_SD, listener)
        }
    }

    @Suppress("DEPRECATION")
    private fun resolveService(manager: NsdManager, serviceInfo: NsdServiceInfo) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
            runCatching {
                manager.registerServiceInfoCallback(
                    serviceInfo,
                    { r -> r.run() },
                    object : NsdManager.ServiceInfoCallback {
                        override fun onServiceInfoCallbackRegistrationFailed(errorCode: Int) = Unit
                        override fun onServiceUpdated(updated: NsdServiceInfo) {
                            handleResolved(updated)
                            runCatching { manager.unregisterServiceInfoCallback(this) }
                        }

                        override fun onServiceLost() = Unit
                        override fun onServiceInfoCallbackUnregistered() = Unit
                    },
                )
            }
        } else {
            runCatching {
                manager.resolveService(
                    serviceInfo,
                    object : NsdManager.ResolveListener {
                        override fun onResolveFailed(info: NsdServiceInfo, errorCode: Int) = Unit
                        override fun onServiceResolved(info: NsdServiceInfo) {
                            handleResolved(info)
                        }
                    },
                )
            }
        }
    }

    @Suppress("DEPRECATION")
    private fun handleResolved(info: NsdServiceInfo) {
        val attrs = info.attributes.mapValues { (_, bytes) ->
            bytes?.toString(Charsets.UTF_8)?.trim().orEmpty()
        }
        val peerId = attrs["id"].orEmpty().ifBlank { info.serviceName }
        if (peerId == localPeerId) return

        val addresses = buildList {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
                info.hostAddresses.forEach { addr ->
                    addr.hostAddress?.substringBefore('%')?.let { add(it) }
                }
            } else {
                info.host?.hostAddress?.substringBefore('%')?.let { add(it) }
            }
        }.filter { LanHostGuard.isPrivateOrLoopbackHost(it) }.distinct()

        if (addresses.isEmpty()) return

        val agents = attrs["agents"].orEmpty()
            .split(',')
            .map { it.trim() }
            .filter { it.isNotBlank() }
            .map { raw ->
                ActiveAgentInfo(
                    name = raw.lowercase(),
                    displayName = prettyAgentName(raw),
                    status = "active",
                )
            }

        val caps = attrs["caps"].orEmpty()
            .split(',')
            .map { it.trim() }
            .filter { it.isNotBlank() }
            .ifEmpty { listOf("file_beam", "context_capsule", "agent_dispatch") }

        val card = IdentityCard(
            peerId = peerId,
            displayName = attrs["name"].orEmpty().ifBlank { info.serviceName },
            deviceKind = attrs["kind"].orEmpty().ifBlank { "mac" },
            avatarColor = attrs["color"].orEmpty().ifBlank { "#00F0FF" },
            hostname = info.serviceName,
            addresses = addresses,
            port = info.port.takeIf { it in 1..65535 } ?: 9499,
            activeAgents = agents,
            capabilities = caps,
            protocolVersion = attrs["v"].orEmpty().ifBlank { "1" },
            lastSeen = Instant.now().toString(),
            source = "mdns",
        )
        discoveredByServiceName[info.serviceName] = card
        emitPeers()
    }

    private fun emitPeers() {
        onPeersChanged(discoveredByServiceName.values.toList())
    }

    fun stop() {
        val manager = nsdManager
        discoveryListener?.let { listener ->
            runCatching { manager?.stopServiceDiscovery(listener) }
        }
        discoveryListener = null
        registrationListener?.let { listener ->
            runCatching { manager?.unregisterService(listener) }
        }
        registrationListener = null
        registeredServiceName = null
        discoveredByServiceName.clear()
        runCatching {
            if (multicastLock?.isHeld == true) multicastLock?.release()
        }
        multicastLock = null
        onScanningChanged(false)
    }

    companion object {
        const val SERVICE_TYPE = "_gazedrop._tcp."

        fun prettyAgentName(raw: String): String = when (raw.trim().lowercase()) {
            "claude", "claude-code", "claudecode" -> "Claude Code"
            "codex" -> "Codex"
            "antigravity", "agy" -> "Antigravity"
            "openlark", "open-lark", "olk" -> "OpenLark"
            "persona" -> "Persona"
            "buffin" -> "Buffin"
            else -> raw.trim()
        }
    }
}
