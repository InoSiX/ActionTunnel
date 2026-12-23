package app.actiontunnel

import java.io.DataInputStream
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.Socket
import kotlin.concurrent.thread

/**
 * The phone's end of the VPN over TCP, for networks that block UDP. WireGuard speaks only UDP, so
 * it sends to 127.0.0.1 here, and each packet goes to the Cluster Master on a TCP connection with
 * its length before it (source/node/vpn_tcp.go). The app stays out of the tunnel, so this
 * connection uses the phone's own network.
 */
class VpnTcpRelay(private val target: String) {
    private val udp = DatagramSocket(InetSocketAddress(InetAddress.getByName("127.0.0.1"), 0))
    val port: Int get() = udp.localPort
    private val lock = Any()
    private var tcp: Socket? = null
    @Volatile private var from: java.net.SocketAddress? = null
    @Volatile private var closed = false

    init {
        thread(isDaemon = true, name = "vpn-tcp-out") {
            val buf = ByteArray(2 + 2048)
            while (!closed) {
                val p = DatagramPacket(buf, 2, buf.size - 2)
                try { udp.receive(p) } catch (_: Exception) { continue }
                from = p.socketAddress
                val c = connection() ?: continue // dropped: WireGuard sends again
                buf[0] = (p.length shr 8).toByte(); buf[1] = p.length.toByte()
                try { c.getOutputStream().write(buf, 0, p.length + 2) } catch (_: Exception) { drop(c) }
            }
        }
    }

    private fun connection(): Socket? {
        synchronized(lock) { tcp?.let { return it } }
        val c = Socket()
        try {
            val host = target.substringBeforeLast(':').trim('[', ']')
            c.connect(InetSocketAddress(host, target.substringAfterLast(':').toInt()), 4000)
            c.tcpNoDelay = true
            c.soTimeout = 180_000
        } catch (_: Exception) { try { c.close() } catch (_: Exception) {}; return null }
        synchronized(lock) {
            if (closed) { c.close(); return null }
            tcp = c
        }
        thread(isDaemon = true, name = "vpn-tcp-in") {
            try {
                val input = DataInputStream(c.getInputStream().buffered())
                val buf = ByteArray(2048)
                while (!closed) {
                    val n = input.readUnsignedShort()
                    if (n == 0 || n > buf.size) break
                    input.readFully(buf, 0, n)
                    from?.let { udp.send(DatagramPacket(buf, n, it)) }
                }
            } catch (_: Exception) {}
            drop(c)
        }
        return c
    }

    private fun drop(c: Socket) {
        try { c.close() } catch (_: Exception) {}
        synchronized(lock) { if (tcp === c) tcp = null }
    }

    fun close() {
        closed = true
        udp.close()
        synchronized(lock) { tcp }?.let { drop(it) }
    }
}
