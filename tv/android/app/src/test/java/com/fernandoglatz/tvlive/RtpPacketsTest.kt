package com.fernandoglatz.tvlive

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class RtpPacketsTest {
    // rtp(payload, csrc, ext): a 12-byte RTP header (seq 0x1234, timestamp 0x01020304), then payload.
    private fun rtp(vararg payload: Int, csrc: Int = 0, ext: Boolean = false, padding: Int = 0): ByteArray {
        val head = mutableListOf(0x80 or (if (padding > 0) 0x20 else 0) or (if (ext) 0x10 else 0) or csrc, 96, 0x12, 0x34, 1, 2, 3, 4, 0, 0, 0, 1)
        repeat(csrc) { head.addAll(listOf(9, 9, 9, 9)) }
        if (ext) head.addAll(listOf(0xbe, 0xde, 0, 1, 7, 7, 7, 7))
        val pad = if (padding > 0) List(padding - 1) { 0 } + padding else emptyList()
        return (head + payload.toList() + pad).map { it.toByte() }.toByteArray()
    }

    @Test
    fun h264Keyframes() {
        assertTrue("IDR", RtpPackets.isKeyStart("H264", rtp(0x65, 1, 2)))
        assertTrue("SPS", RtpPackets.isKeyStart("H264", rtp(0x67, 1)))
        assertTrue("STAP-A with SPS", RtpPackets.isKeyStart("H264", rtp(0x78, 0, 2, 0x67, 0, 0, 2, 0x68, 0)))
        assertTrue("FU-A start of IDR", RtpPackets.isKeyStart("H264", rtp(0x7c, 0x85, 0)))
        assertFalse("FU-A middle of IDR", RtpPackets.isKeyStart("H264", rtp(0x7c, 0x05, 0)))
        assertFalse("FU-A start of a P slice", RtpPackets.isKeyStart("H264", rtp(0x7c, 0x81, 0)))
        assertFalse("P slice", RtpPackets.isKeyStart("H264", rtp(0x41, 0)))
        assertTrue("after CSRCs and an extension", RtpPackets.isKeyStart("H264", rtp(0x65, csrc = 2, ext = true)))
    }

    @Test
    fun h265Keyframes() {
        assertTrue("IDR_W_RADL (19)", RtpPackets.isKeyStart("H265", rtp(19 shl 1, 1, 0)))
        assertTrue("CRA (21)", RtpPackets.isKeyStart("H265", rtp(21 shl 1, 1, 0)))
        assertTrue("VPS (32)", RtpPackets.isKeyStart("H265", rtp(32 shl 1, 1, 0)))
        assertTrue("FU start of IDR", RtpPackets.isKeyStart("H265", rtp(49 shl 1, 1, 0x80 or 19, 0)))
        assertFalse("FU end of IDR", RtpPackets.isKeyStart("H265", rtp(49 shl 1, 1, 0x40 or 19, 0)))
        assertTrue("AP holding a VPS", RtpPackets.isKeyStart("H265", rtp(48 shl 1, 1, 0, 2, 32 shl 1, 1)))
        assertFalse("TRAIL_R (1)", RtpPackets.isKeyStart("H265", rtp(1 shl 1, 1, 0)))
    }

    @Test
    fun otherCodecsAndBrokenPacketsAreNotKeys() {
        assertFalse(RtpPackets.isKeyStart("MPEG4-GENERIC", rtp(0x65)))
        assertFalse(RtpPackets.isKeyStart("H264", byteArrayOf(0x80.toByte(), 96)))
        assertFalse("only padding", RtpPackets.isKeyStart("H264", rtp(padding = 4)))
    }

    @Test
    fun headerFields() {
        val p = rtp(0x65)
        assertEquals(0x1234, RtpPackets.sequence(p))
        assertEquals(0x01020304L, RtpPackets.timestamp(p))
        val q = p.copyOf()
        RtpPackets.setSequence(q, 0xfffe)
        RtpPackets.setTimestamp(q, 0xfffffff0L)
        assertEquals(0xfffe, RtpPackets.sequence(q))
        assertEquals(0xfffffff0L, RtpPackets.timestamp(q))
    }
}
