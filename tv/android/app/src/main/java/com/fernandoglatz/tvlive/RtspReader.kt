package com.fernandoglatz.tvlive

import java.io.ByteArrayOutputStream
import java.io.IOException
import java.io.InputStream

/** Reads RTSP from a stream: messages (requests or responses) and interleaved "$" frames. */
class RtspReader(private val input: InputStream) {
    sealed class Unit

    class Frame(val channel: Int, val data: ByteArray) : Unit()

    class Message(val start: String, private val headers: Map<String, String>, val body: ByteArray) : Unit() {
        fun header(name: String): String? = headers[name.lowercase()]

        /** A response's status code; 0 for a request. */
        val status: Int get() = if (start.startsWith("RTSP/")) start.split(' ').getOrNull(1)?.toIntOrNull() ?: 0 else 0
        val method: String get() = start.substringBefore(' ')
        val uri: String get() = start.split(' ').getOrElse(1) { "" }
    }

    /** The next unit; null at the end of the stream. */
    fun next(): Unit? {
        var b = input.read()
        while (b == '\r'.code || b == '\n'.code) b = input.read()
        if (b < 0) return null
        if (b == '$'.code) {
            val channel = readByte()
            val len = (readByte() shl 8) or readByte()
            return Frame(channel, readFully(len))
        }
        val lines = mutableListOf<String>()
        val line = ByteArrayOutputStream()
        line.write(b)
        var total = 1
        while (true) {
            val c = input.read()
            if (c < 0) throw IOException("rtsp: stream ended inside a message")
            if (++total > MAX_HEADER) throw IOException("rtsp: header block too large")
            if (c == '\n'.code) {
                val s = line.toString(Charsets.UTF_8.name()).trimEnd('\r')
                line.reset()
                if (s.isEmpty()) break
                lines += s
            } else {
                line.write(c)
            }
        }
        val headers = HashMap<String, String>()
        for (h in lines.drop(1)) {
            val i = h.indexOf(':')
            if (i > 0) headers[h.substring(0, i).trim().lowercase()] = h.substring(i + 1).trim()
        }
        val len = headers["content-length"]?.toIntOrNull() ?: 0
        if (len < 0 || len > MAX_BODY) throw IOException("rtsp: bad Content-Length $len")
        return Message(lines.first(), headers, readFully(len))
    }

    private fun readByte(): Int {
        val b = input.read()
        if (b < 0) throw IOException("rtsp: stream ended inside a frame")
        return b
    }

    private fun readFully(n: Int): ByteArray {
        val out = ByteArray(n)
        var off = 0
        while (off < n) {
            val r = input.read(out, off, n - off)
            if (r < 0) throw IOException("rtsp: stream ended early")
            off += r
        }
        return out
    }

    companion object {
        private const val MAX_HEADER = 64 shl 10
        private const val MAX_BODY = 1 shl 20

        /** An interleaved frame: "$", channel, 16-bit length, data. */
        fun frame(channel: Int, data: ByteArray, off: Int = 0, len: Int = data.size): ByteArray {
            val out = ByteArray(4 + len)
            out[0] = '$'.code.toByte()
            out[1] = channel.toByte()
            out[2] = (len shr 8).toByte()
            out[3] = len.toByte()
            System.arraycopy(data, off, out, 4, len)
            return out
        }

        /** The interleaved channels a Transport header names ("interleaved=2-3"), else null. */
        fun interleaved(transport: String): Pair<Int, Int>? {
            val m = Regex("interleaved=(\\d+)(?:-(\\d+))?").find(transport) ?: return null
            val a = m.groupValues[1].toInt()
            return a to (m.groupValues[2].toIntOrNull() ?: (a + 1))
        }
    }
}
