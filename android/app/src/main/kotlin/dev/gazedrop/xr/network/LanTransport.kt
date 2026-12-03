package dev.gazedrop.xr.network

import java.io.IOException
import java.net.Inet6Address
import java.net.InetAddress
import java.net.Proxy
import java.net.UnknownHostException
import okhttp3.Dns
import okhttp3.HttpUrl
import okhttp3.Interceptor
import okhttp3.OkHttpClient
import okhttp3.Response
import okio.ByteString.Companion.decodeHex
import okio.ByteString.Companion.toByteString

/**
 * Android's cleartext policy matches DNS names, not network prefixes. A reserved host encodes
 * exactly one private IP so the platform exception can remain limited to GazeDrop's transport.
 */
internal class LanTransport(private val localResolver: Dns) : Dns, Interceptor {
    private val suffix = ".peer.gazedrop.invalid"

    fun client(base: OkHttpClient): OkHttpClient = base.newBuilder()
        .proxy(Proxy.NO_PROXY)
        .followRedirects(false)
        .followSslRedirects(false)
        .dns(this)
        .addInterceptor(this)
        .build()

    private fun alias(address: InetAddress): String {
        val scope = (address as? Inet6Address)?.scopeId?.takeIf { it > 0 }
        return address.address.toByteString().hex() + (scope?.let { "-$it" } ?: "") + suffix
    }

    private fun decodeAlias(host: String): InetAddress {
        val label = host.removeSuffix(suffix)
        val hex = label.substringBefore('-')
        if (hex.length !in setOf(8, 32) || hex.any { it !in "0123456789abcdef" }) {
            throw UnknownHostException("Invalid local transport address")
        }
        val bytes = hex.decodeHex().toByteArray()
        if (!LanHostGuard.isPrivateAddress(bytes)) throw UnknownHostException("Non-local transport address")
        if ('-' !in label) return InetAddress.getByAddress(bytes)
        val scope = label.substringAfter('-').toIntOrNull()
        if (bytes.size != 16 || scope == null || scope <= 0) throw UnknownHostException("Invalid IPv6 scope")
        return Inet6Address.getByAddress(null, bytes, scope)
    }

    override fun lookup(hostname: String): List<InetAddress> {
        if (hostname.endsWith(suffix)) return listOf(decodeAlias(hostname))
        val literal = LanHostGuard.privateAddressBytes(hostname)
        if (literal != null) return listOf(InetAddress.getByAddress(literal))
        if (!LanHostGuard.isLocalName(hostname)) throw UnknownHostException("Only local peers are allowed")
        // Validate the actual mDNS answers before connecting, including mixed IPv4/IPv6 responses.
        val addresses = localResolver.lookup(hostname)
        if (addresses.isEmpty() || addresses.any { !LanHostGuard.isPrivateAddress(it.address) }) {
            throw UnknownHostException("Local service did not resolve exclusively to private addresses")
        }
        return addresses
    }

    fun pinPeer(url: HttpUrl): HttpUrl {
        if (url.encodedUsername.isNotEmpty() || url.encodedPassword.isNotEmpty()) {
            throw IOException("Peer URLs cannot include credentials")
        }
        if (url.isHttps || !LanHostGuard.isLocalName(url.host)) return url
        val candidates = lookup(url.host)
        val address = candidates.firstOrNull { it.address.size == 4 } ?: candidates.first()
        // Keep this address through handshake and upload even if the advertised name changes.
        val pinnedHost = if (address is Inet6Address && address.scopeId > 0) alias(address) else address.hostAddress!!
        return url.newBuilder().host(pinnedHost).build()
    }

    override fun intercept(chain: Interceptor.Chain): Response {
        val request = chain.request()
        val target = pinPeer(request.url)
        if (target.isHttps) {
            if (!LanHostGuard.isPrivateOrLoopbackHost(target.host)) throw UnknownHostException("Only local peers are allowed")
            // Keep the original TLS identity; our DNS verifies any .local answers at connect time.
            return chain.proceed(request)
        }
        val address = lookup(target.host).first()
        val transportUrl = target.newBuilder().host(alias(address)).build()
        val routed = request.newBuilder().url(transportUrl).header("Host", target.toUri().rawAuthority).build()
        return chain.proceed(routed)
    }
}
