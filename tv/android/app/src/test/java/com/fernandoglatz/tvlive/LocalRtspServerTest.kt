package com.fernandoglatz.tvlive

import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import java.net.Socket
import java.util.concurrent.atomic.AtomicLong

class LocalRtspServerTest {
    @get:Rule
    val tmp = TemporaryFolder()

    private val now = AtomicLong(1_000_000)
    private val sdp = "v=0\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\na=control:trackID=0\r\nm=audio 0 RTP/AVP 97\r\na=rtpmap:97 MPEG4-GENERIC/8000\r\na=control:trackID=1\r\n"
    private lateinit var server: LocalRtspServer

    // rtp(seq, ts, nal): an RTP packet with one NAL header byte.
    private fun rtp(seq: Int, ts: Long, nal: Int) = ByteArray(14).also {
        it[0] = 0x80.toByte(); it[1] = 96
        RtpPackets.setSequence(it, seq); RtpPackets.setTimestamp(it, ts)
        it[12] = nal.toByte()
    }

    // A store holding: video packets every 100 ms (keyframes at 0 and 1000 ms), audio every 100 ms.
    private fun store(): TimeshiftStore {
        val s = TimeshiftStore(tmp.newFolder(), 300_000, 400L shl 20, 0, { Long.MAX_VALUE }, { now.get() })
        s.setSession(sdp, mapOf(0 to "trackID=0", 2 to "trackID=1"))
        for (i in 0 until 20) {
            val key = i % 10 == 0
            s.append(0, rtp(100 + i, 9000L * i, if (key) 0x65 else 0x41), key)
            s.append(2, rtp(500 + i, 800L * i, 0), false)
            now.addAndGet(100)
        }
        return s
    }

    @After
    fun close() {
        if (::server.isInitialized) server.close()
    }

    private class Client(port: Int) {
        val socket = Socket("127.0.0.1", port).also { it.soTimeout = 5000 }
        val reader = RtspReader(socket.getInputStream())
        var cseq = 0
        fun ask(method: String, uri: String, vararg headers: String): RtspReader.Message {
            val text = "$method $uri RTSP/1.0\r\nCSeq: ${++cseq}\r\n" + headers.joinToString("") { "$it\r\n" } + "\r\n"
            socket.getOutputStream().write(text.toByteArray())
            while (true) {
                val u = reader.next()
                if (u is RtspReader.Message) return u
            }
        }
        fun frame(): RtspReader.Frame {
            while (true) {
                val u = reader.next()
                if (u is RtspReader.Frame) return u
            }
        }
    }

    private fun play(startMs: Long, burstMs: Long = 0): Client {
        server = LocalRtspServer()
        val url = server.open(store(), startMs, burstMs)
        val c = Client(server.port)
        val d = c.ask("DESCRIBE", url, "Accept: application/sdp")
        assertEquals(200, d.status)
        assertEquals(sdp, String(d.body))
        assertEquals("$url/", d.header("Content-Base"))
        val s0 = c.ask("SETUP", "$url/trackID=0", "Transport: RTP/AVP/TCP;unicast;interleaved=6-7")
        assertEquals("RTP/AVP/TCP;unicast;interleaved=6-7", s0.header("Transport"))
        val session = s0.header("Session")!!.substringBefore(';')
        c.ask("SETUP", "$url/trackID=1", "Transport: RTP/AVP/TCP;unicast;interleaved=8-9", "Session: $session")
        val p = c.ask("PLAY", url, "Session: $session", "Range: npt=0.000-")
        assertEquals(200, p.status)
        return c
    }

    @Test
    fun servesFromTheKeyframeOnTheChannelsThePlayerChose() {
        val c = play(startMs = 1_001_000)
        val first = c.frame()
        assertEquals(6, first.channel)
        assertEquals(0x65, first.data[12].toInt() and 0xff)
        assertEquals(110, RtpPackets.sequence(first.data))
        val second = c.frame()
        assertEquals(8, second.channel)
    }

    @Test
    fun playAnswersWhereEachTrackStarts() {
        server = LocalRtspServer()
        val url = server.open(store(), 1_001_000, 0)
        val c = Client(server.port)
        c.ask("DESCRIBE", url)
        val sess = c.ask("SETUP", "$url/trackID=0", "Transport: RTP/AVP/TCP;unicast;interleaved=0-1").header("Session")!!.substringBefore(';')
        c.ask("SETUP", "$url/trackID=1", "Transport: RTP/AVP/TCP;unicast;interleaved=2-3", "Session: $sess")
        val info = c.ask("PLAY", url, "Session: $sess").header("RTP-Info")!!
        assertTrue(info, info.contains("url=$url/trackID=0;seq=110;rtptime=90000"))
        assertTrue(info, info.contains("url=$url/trackID=1;seq=510;rtptime=8000"))
    }

    @Test
    fun pacesByMediaTimeAndHoldsWhilePaused() {
        val c = play(startMs = 1_001_000)
        val t0 = System.currentTimeMillis()
        repeat(14) { c.frame() } // seven video + seven audio packets: 0.7 s of media
        val took = System.currentTimeMillis() - t0
        assertTrue("paced: $took ms", took >= 500)
        server.pause()
        Thread.sleep(30) // a packet already due may still go
        val held = server.servedMs()
        Thread.sleep(80)
        assertEquals("nothing is served while paused", held, server.servedMs())
        server.resume()
        c.frame()
    }

    @Test
    fun aBurstIsSentAtOnce() {
        val c = play(startMs = 1_000_000, burstMs = 1000)
        val t0 = System.currentTimeMillis()
        repeat(20) { c.frame() } // the burst: the first second of both tracks
        val took = System.currentTimeMillis() - t0
        assertTrue("sent at once: $took ms", took < 300)
    }

    @Test
    fun aSessionsAddressCannotBeGuessed() {
        server = LocalRtspServer()
        val url = server.open(store(), 1_001_000, 0)
        assertTrue(url, Regex("^rtsp://127\\.0\\.0\\.1:\\d+/s[0-9a-f]{32}$").matches(url))
        val c = Client(server.port)
        assertEquals(404, c.ask("DESCRIBE", "rtsp://127.0.0.1:${server.port}/s1").status)
        assertEquals(200, c.ask("DESCRIBE", url).status)
    }

    @Test
    fun theServedPositionIsTold() {
        val c = play(startMs = 1_001_000)
        repeat(6) { c.frame() }
        val at = server.servedMs()
        assertTrue("served $at", at in 1_001_000..1_001_400)
    }
}
