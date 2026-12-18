package com.nodo.tv.data

import android.app.UiModeManager
import android.content.Context
import android.content.pm.PackageManager
import android.content.res.Configuration
import android.os.Build
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File
import java.net.DatagramPacket
import java.net.Inet4Address
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.MulticastSocket
import java.net.NetworkInterface
import java.net.SocketTimeoutException
import java.net.URI

object DeviceInfo {
    /** The kind the panel shows: android_tv, fire_tv or android_movil. */
    fun kind(context: Context): String {
        val pm = context.packageManager
        if (Build.MANUFACTURER.equals("Amazon", true) || pm.hasSystemFeature("amazon.hardware.fire_tv")) return "fire_tv"
        val ui = context.getSystemService(Context.UI_MODE_SERVICE) as? UiModeManager
        if (ui?.currentModeType == Configuration.UI_MODE_TYPE_TELEVISION || pm.hasSystemFeature(PackageManager.FEATURE_LEANBACK)) {
            return "android_tv"
        }
        return "android_movil"
    }

    fun isTv(context: Context) = kind(context) != "android_movil"

    fun model(): String = "${Build.MANUFACTURER} ${Build.MODEL}".trim().take(80)

    /**
     * The real MAC of the box, when the system lets an app read it (boxes on Android 9 and older, or operator boxes
     * that grant it). Android 10 and later hide it: then the app registers with its install id.
     */
    fun mac(): String {
        for (name in listOf("eth0", "wlan0")) {
            val fromSys = runCatching { File("/sys/class/net/$name/address").readText().trim() }.getOrNull()
            if (validMac(fromSys)) return fromSys!!.uppercase()
            val fromIf = runCatching {
                NetworkInterface.getByName(name)?.hardwareAddress?.joinToString(":") { "%02X".format(it) }
            }.getOrNull()
            if (validMac(fromIf)) return fromIf!!
        }
        return ""
    }

    private fun validMac(m: String?) =
        m != null && Regex("^([0-9A-Fa-f]{2}:){5}[0-9A-Fa-f]{2}$").matches(m) && m != "02:00:00:00:00:00" && m != "00:00:00:00:00:00"

    /** The IPv4 addresses of the device, Ethernet first. */
    fun addresses(): List<Inet4Address> = runCatching {
        NetworkInterface.getNetworkInterfaces().toList()
            .filter { it.isUp && !it.isLoopback }
            .sortedBy { if (it.name.startsWith("eth")) 0 else 1 }
            .flatMap { i -> i.inetAddresses.toList().filterIsInstance<Inet4Address>() }
    }.getOrDefault(emptyList())

    fun onEthernet(): Boolean = runCatching {
        NetworkInterface.getNetworkInterfaces().toList().any { it.isUp && it.name.startsWith("eth") && it.inetAddresses.hasMoreElements() }
    }.getOrDefault(false)

    /** Whether one of the device's addresses is inside one of [networks] ("10.20.0.0/16"). */
    fun inNetworks(networks: List<String>, addrs: List<Inet4Address> = addresses()): Boolean =
        networks.any { n -> addrs.any { a -> inCidr(a.address, n) } }

    fun inCidr(ip: ByteArray, cidr: String): Boolean {
        val parts = cidr.trim().split('/')
        val net = runCatching { InetAddress.getByName(parts[0]).address }.getOrNull() ?: return false
        if (net.size != 4 || ip.size != 4) return false
        val bits = parts.getOrNull(1)?.toIntOrNull()?.coerceIn(0, 32) ?: 32
        val mask = if (bits == 0) 0 else (-1 shl (32 - bits))
        fun asInt(b: ByteArray) = (b[0].toInt() and 255 shl 24) or (b[1].toInt() and 255 shl 16) or (b[2].toInt() and 255 shl 8) or (b[3].toInt() and 255)
        return (asInt(ip) and mask) == (asInt(net) and mask)
    }

    /** "udp://@239.1.1.1:1234" -> group and port. */
    fun group(url: String): Pair<String, Int>? = runCatching {
        val u = URI(url.replace("://@", "://"))
        if (u.host == null || u.port <= 0) null else u.host to u.port
    }.getOrNull()

    /** Joins the operator's test group for a moment: true if any packet arrives. */
    suspend fun probeMulticast(url: String, timeoutMs: Int = 1500): Boolean = withContext(Dispatchers.IO) {
        val (host, port) = group(url) ?: return@withContext false
        runCatching {
            MulticastSocket(null as InetSocketAddress?).use { s ->
                s.reuseAddress = true
                s.bind(InetSocketAddress(port))
                s.soTimeout = timeoutMs
                val g = InetAddress.getByName(host)
                @Suppress("DEPRECATION") s.joinGroup(g)
                try {
                    s.receive(DatagramPacket(ByteArray(2048), 2048))
                    true
                } catch (_: SocketTimeoutException) {
                    false
                } finally {
                    @Suppress("DEPRECATION") runCatching { s.leaveGroup(g) }
                }
            }
        }.getOrDefault(false)
    }
}
