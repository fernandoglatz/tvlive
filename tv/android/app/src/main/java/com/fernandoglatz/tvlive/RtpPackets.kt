package com.fernandoglatz.tvlive

/** RTP packet fields, and whether a video packet starts a picture a decoder can start on. */
object RtpPackets {
    fun sequence(p: ByteArray): Int = (u(p, 2) shl 8) or u(p, 3)

    fun timestamp(p: ByteArray): Long = (u(p, 4).toLong() shl 24) or (u(p, 5).toLong() shl 16) or (u(p, 6).toLong() shl 8) or u(p, 7).toLong()

    fun setSequence(p: ByteArray, seq: Int) {
        p[2] = (seq shr 8).toByte()
        p[3] = seq.toByte()
    }

    fun setTimestamp(p: ByteArray, ts: Long) {
        p[4] = (ts shr 24).toByte()
        p[5] = (ts shr 16).toByte()
        p[6] = (ts shr 8).toByte()
        p[7] = ts.toByte()
    }

    /** Where the payload starts and ends (after CSRCs and the extension, before padding); null when broken. */
    private fun payload(p: ByteArray): IntRange? {
        if (p.size < 12 || (u(p, 0) shr 6) != 2) return null
        var off = 12 + 4 * (u(p, 0) and 0x0f)
        if (u(p, 0) and 0x10 != 0) {
            if (p.size < off + 4) return null
            off += 4 + 4 * ((u(p, off + 2) shl 8) or u(p, off + 3))
        }
        var end = p.size
        if (u(p, 0) and 0x20 != 0 && end > off) end -= u(p, end - 1)
        return if (off < end) off until end else null
    }

    /**
     * A video packet that starts a keyframe, or carries the parameter sets before one:
     * H.264 IDR (5), SPS (7), a STAP-A holding them, an FU-A start of an IDR; H.265 IRAP
     * pictures (16–21), VPS/SPS/PPS (32–34), an AP holding them, an FU start of an IRAP.
     */
    fun isKeyStart(codec: String, p: ByteArray): Boolean {
        val r = payload(p) ?: return false
        val o = r.first
        return when (codec.uppercase()) {
            "H264" -> h264Key(p, o, r.last + 1)
            "H265", "HEVC" -> h265Key(p, o, r.last + 1)
            else -> false
        }
    }

    private fun h264Key(p: ByteArray, o: Int, end: Int): Boolean {
        val type = u(p, o) and 0x1f
        return when (type) {
            5, 7 -> true
            24 -> { // STAP-A: 2-byte sizes, then NAL units
                var i = o + 1
                while (i + 2 < end) {
                    val size = (u(p, i) shl 8) or u(p, i + 1)
                    val t = u(p, i + 2) and 0x1f
                    if (t == 5 || t == 7) return true
                    i += 2 + size
                }
                false
            }
            28 -> o + 1 < end && u(p, o + 1) and 0x80 != 0 && (u(p, o + 1) and 0x1f) == 5
            else -> false
        }
    }

    private fun h265Key(p: ByteArray, o: Int, end: Int): Boolean {
        if (o + 1 >= end) return false
        val type = (u(p, o) shr 1) and 0x3f
        fun key(t: Int) = t in 16..21 || t in 32..34
        return when (type) {
            48 -> { // AP: 2-byte sizes, then NAL units
                var i = o + 2
                while (i + 2 < end) {
                    val size = (u(p, i) shl 8) or u(p, i + 1)
                    if (key((u(p, i + 2) shr 1) and 0x3f)) return true
                    i += 2 + size
                }
                false
            }
            49 -> o + 2 < end && u(p, o + 2) and 0x80 != 0 && (u(p, o + 2) and 0x3f) in 16..21
            else -> key(type)
        }
    }

    private fun u(p: ByteArray, i: Int) = p[i].toInt() and 0xff
}
