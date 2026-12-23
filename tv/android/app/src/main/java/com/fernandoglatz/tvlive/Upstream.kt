package com.fernandoglatz.tvlive

import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import okio.ByteString.Companion.toByteString
import java.io.IOException
import java.io.InputStream
import java.util.concurrent.LinkedBlockingQueue
import kotlin.concurrent.thread

/**
 * The app's RTSP client of one go2rtc stream, through tvlive's tunnel (/api/tv/rtsp, a
 * WebSocket): DESCRIBE, SETUP every track over TCP (track i on channels 2i and 2i+1),
 * PLAY, a keep-alive every 25 s, and every RTP packet into the store (keyframes marked on
 * the video track). The listener hears the first packet to start from and failures.
 */
class Upstream(
    private val client: OkHttpClient,
    private val tunnel: String,
    private val store: TimeshiftStore,
    private val listener: Listener,
    private val clock: () -> Long,
) {
    interface Listener {
        /** The first point playback can start from arrived (a keyframe; any packet for audio only). */
        fun onStartable()
        fun onFailed(message: String)
    }

    @Volatile private var stopped = false
    private var ws: WebSocket? = null
    private val pipe = Pipe()
    @Volatile var hasVideo = false
        private set
    private val gaps = ArrayDeque<Pair<Long, Long>>() // (arrival, gap before it) of gaps over 300 ms
    private var last = 0L

    fun start() {
        ws = client.newWebSocket(Request.Builder().url(tunnel).build(), object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) {
                thread(name = "tvlive-upstream", isDaemon = true) { session() }
            }

            override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                pipe.put(bytes.toByteArray())
            }

            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                pipe.close()
                fail(if (response != null) "tunnel refused (${response.code})" else "tunnel: ${t.message}")
            }

            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                pipe.close()
            }
        })
    }

    fun stop() {
        stopped = true
        ws?.close(1000, null)
        pipe.close()
    }

    /** The longest gap between packets in the last two minutes (go2rtc sends channels in bursts). */
    @Synchronized
    fun longestGapMs(): Long = gaps.maxOfOrNull { it.second } ?: 0

    private fun fail(message: String) {
        if (!stopped) {
            stopped = true
            listener.onFailed(message)
        }
    }

    private var cseq = 0

    private fun send(text: String) {
        ws?.send(text.toByteArray().toByteString())
    }

    private fun ask(reader: RtspReader, method: String, uri: String, vararg headers: String): RtspReader.Message {
        val n = ++cseq
        send("$method $uri RTSP/1.0\r\nCSeq: $n\r\nUser-Agent: tvlive\r\n" + headers.joinToString("") { "$it\r\n" } + "\r\n")
        while (true) {
            val u = reader.next() ?: throw IOException("the tunnel closed during $method")
            if (u is RtspReader.Message && u.header("CSeq") == n.toString()) {
                if (u.status != 200) throw IOException("$method answered ${u.start}")
                return u
            }
        }
    }

    private fun session() {
        val reader = RtspReader(pipe)
        val base = "rtsp://tvlive/stream" // the tunnel pins every request to the authorized stream
        try {
            val sdp = String(ask(reader, "DESCRIBE", base, "Accept: application/sdp").body)
            val tracks = Sdp.tracks(sdp)
            if (tracks.isEmpty()) throw IOException("the stream has no tracks")
            var sessionId: String? = null
            val controls = HashMap<Int, String>()
            for ((i, t) in tracks.withIndex()) {
                val headers = mutableListOf("Transport: RTP/AVP/TCP;unicast;interleaved=${2 * i}-${2 * i + 1}")
                sessionId?.let { headers += "Session: $it" }
                val r = ask(reader, "SETUP", "$base/${t.control}", *headers.toTypedArray())
                sessionId = sessionId ?: r.header("Session")?.substringBefore(';')
                controls[2 * i] = t.control
            }
            val video = tracks.indexOfFirst { it.media == "video" && (it.codec == "H264" || it.codec == "H265") }
            hasVideo = video >= 0
            val videoCh = 2 * video
            val codec = if (video >= 0) tracks[video].codec else ""
            store.setSession(sdp, controls)
            ask(reader, "PLAY", base, "Session: $sessionId", "Range: npt=0.000-")
            thread(name = "tvlive-keepalive", isDaemon = true) {
                while (!stopped) {
                    try { Thread.sleep(25_000) } catch (e: InterruptedException) { break }
                    if (!stopped) send("GET_PARAMETER $base RTSP/1.0\r\nCSeq: ${++cseq}\r\nSession: $sessionId\r\n\r\n")
                }
            }
            var startable = false
            var firstAt = 0L
            while (!stopped) {
                val u = reader.next() ?: break
                if (u !is RtspReader.Frame || u.channel % 2 != 0) continue // answers to keep-alives, RTCP
                val key = u.channel == videoCh && RtpPackets.isKeyStart(codec, u.data)
                store.append(u.channel, u.data, key)
                noteArrival()
                if (!startable) {
                    if (firstAt == 0L) firstAt = clock()
                    if (key || (!hasVideo && clock() - firstAt >= 300)) {
                        startable = true
                        listener.onStartable()
                    }
                }
            }
            fail("the stream ended")
        } catch (e: IOException) {
            fail(e.message ?: "upstream failed")
        }
    }

    @Synchronized
    private fun noteArrival() {
        val now = clock()
        if (last > 0 && now - last > 300) gaps.addLast(now to now - last)
        last = now
        while (gaps.isNotEmpty() && now - gaps.first().first > 120_000) gaps.removeFirst()
    }

    /** The WebSocket's messages as one stream of bytes. */
    private class Pipe : InputStream() {
        private val queue = LinkedBlockingQueue<ByteArray>()
        private var cur: ByteArray? = null
        private var pos = 0
        @Volatile private var closed = false

        fun put(b: ByteArray) {
            if (!closed) queue.put(b)
        }


        override fun close() {
            closed = true
            queue.offer(ByteArray(0)) // wakes a reader
        }

        override fun read(): Int {
            val one = ByteArray(1)
            return if (read(one, 0, 1) < 0) -1 else one[0].toInt() and 0xff
        }

        override fun read(b: ByteArray, off: Int, len: Int): Int {
            while (cur == null || pos >= cur!!.size) {
                if (closed && queue.isEmpty()) return -1
                val next = queue.take()
                if (next.isEmpty()) {
                    if (closed) return -1
                    continue
                }
                cur = next
                pos = 0
            }
            val n = minOf(len, cur!!.size - pos)
            System.arraycopy(cur!!, pos, b, off, n)
            pos += n
            return n
        }
    }
}
