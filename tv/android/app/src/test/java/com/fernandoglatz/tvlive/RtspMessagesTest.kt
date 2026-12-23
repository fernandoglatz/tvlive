package com.fernandoglatz.tvlive

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import java.io.ByteArrayInputStream

class RtspMessagesTest {
    @Test
    fun readsMessagesAndInterleavedFramesInTurn() {
        val bytes = "RTSP/1.0 200 OK\r\nCSeq: 2\r\nContent-Type: application/sdp\r\nContent-Length: 5\r\n\r\nv=0\r\n".toByteArray() +
            byteArrayOf('$'.code.toByte(), 2, 0, 3, 7, 8, 9) +
            "OPTIONS * RTSP/1.0\r\ncseq: 3\r\n\r\n".toByteArray()
        val r = RtspReader(ByteArrayInputStream(bytes))
        val m = r.next() as RtspReader.Message
        assertEquals("RTSP/1.0 200 OK", m.start)
        assertEquals("2", m.header("CSeq"))
        assertEquals(200, m.status)
        assertEquals("v=0\r\n", String(m.body))
        val f = r.next() as RtspReader.Frame
        assertEquals(2, f.channel)
        assertArrayEquals(byteArrayOf(7, 8, 9), f.data)
        val o = r.next() as RtspReader.Message
        assertEquals("OPTIONS", o.method)
        assertEquals("*", o.uri)
        assertEquals("3", o.header("CSEQ"))
        assertNull(r.next())
    }

    @Test
    fun aFrameIsWrittenWithItsHeader() {
        val out = RtspReader.frame(5, byteArrayOf(1, 2))
        assertArrayEquals(byteArrayOf('$'.code.toByte(), 5, 0, 2, 1, 2), out)
    }

    @Test
    fun transportChannels() {
        assertEquals(4 to 5, RtspReader.interleaved("RTP/AVP/TCP;unicast;interleaved=4-5;ssrc=1234"))
        assertNull(RtspReader.interleaved("RTP/AVP;unicast;client_port=5000-5001"))
        assertTrue(RtspReader.Message("PLAY x RTSP/1.0", mapOf(), ByteArray(0)).status == 0)
    }
}
