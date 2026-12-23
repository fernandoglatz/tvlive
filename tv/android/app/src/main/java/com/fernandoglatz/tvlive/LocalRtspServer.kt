package com.fernandoglatz.tvlive

import java.io.IOException
import java.io.OutputStream
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.security.SecureRandom
import kotlin.concurrent.thread

/**
 * The RTSP server ExoPlayer plays from, on 127.0.0.1: it serves what the TimeshiftStore
 * kept from a start point (live: a reserve before the newest; rewind: an earlier keyframe),
 * paced by each packet's media time (its RTP timestamp from the track's first packet), the
 * first burstMs at once so the player starts at once. One session at a time: open() ends
 * the one before. pause() stops the pacing (the store goes on filling); resume() goes on.
 */
class LocalRtspServer(
    private val clock: () -> Long = { System.nanoTime() / 1_000_000 },
    private val sleep: (Long) -> Unit = { Thread.sleep(it) },
) {
    // id: random, so no other app on the device can guess a session's address.
    private class Session(val id: String, val store: TimeshiftStore, val startMs: Long, val burstMs: Long) {
        val channels = HashMap<Int, Int>() // recorded channel → the player's
        @Volatile var running = true
        @Volatile var socket: Socket? = null
    }

    private val server = ServerSocket(0, 4, InetAddress.getByName("127.0.0.1"))
    val port: Int get() = server.localPort

    @Volatile private var current: Session? = null
    private val random = SecureRandom()
    private val lock = Object()
    @Volatile private var paused = false
    private var pausedTotal = 0L
    private var pausedAt = 0L
    private var t0 = 0L
    @Volatile private var served = 0L

    init {
        thread(name = "tvlive-rtsp-accept", isDaemon = true) {
            while (!server.isClosed) {
                val s = try { server.accept() } catch (e: IOException) { break }
                thread(name = "tvlive-rtsp-conn", isDaemon = true) { handle(s) }
            }
        }
    }

    /** A session over store from startMs (an arrival time); its address for the player. */
    fun open(store: TimeshiftStore, startMs: Long, burstMs: Long): String {
        synchronized(lock) {
            end(current)
            val s = Session(ByteArray(16).also { random.nextBytes(it) }.joinToString("") { "%02x".format(it) }, store, startMs, burstMs)
            current = s
            paused = false
            pausedTotal = 0
            served = startMs
            return "rtsp://127.0.0.1:$port/s${s.id}"
        }
    }

    fun pause() = synchronized(lock) {
        if (!paused) {
            paused = true
            pausedAt = clock()
        }
    }

    fun resume() = synchronized(lock) {
        if (paused) {
            pausedTotal += clock() - pausedAt
            paused = false
        }
    }

    /** The media time (an arrival time in the store's clock) of the last packet served. */
    fun servedMs(): Long = served

    fun stop() = synchronized(lock) {
        end(current)
        current = null
    }

    fun close() {
        stop()
        try { server.close() } catch (e: IOException) { }
    }

    private fun end(s: Session?) {
        s ?: return
        s.running = false
        try { s.socket?.close() } catch (e: IOException) { }
    }

    private fun elapsed(): Long = synchronized(lock) {
        clock() - t0 - pausedTotal - (if (paused) clock() - pausedAt else 0)
    }

    private fun handle(socket: Socket) {
        socket.tcpNoDelay = true
        val out = socket.getOutputStream()
        val reader = RtspReader(socket.getInputStream())
        var session: Session? = null
        try {
            while (true) {
                val u = reader.next() ?: break
                if (u !is RtspReader.Message) continue // the player's RTCP reports
                val cseq = u.header("CSeq") ?: "0"
                val s = current
                val id = Regex("/s([0-9a-f]{32})").find(u.uri)?.groupValues?.get(1)
                if (u.method != "OPTIONS" && (s == null || id != s.id || !s.running)) {
                    reply(out, "404 Not Found", cseq)
                    continue
                }
                val base = "rtsp://127.0.0.1:$port/s${s?.id}"
                when (u.method) {
                    "OPTIONS" -> reply(out, "200 OK", cseq, "Public: OPTIONS, DESCRIBE, SETUP, PLAY, PAUSE, TEARDOWN, GET_PARAMETER")
                    "DESCRIBE" -> {
                        val sdp = s!!.store.sdp()?.toByteArray() ?: ByteArray(0)
                        reply(out, "200 OK", cseq, "Content-Base: $base/", "Content-Type: application/sdp", body = sdp)
                    }
                    "SETUP" -> {
                        val control = u.uri.substringAfterLast('/')
                        val recorded = s!!.store.controls().entries.firstOrNull { it.value == control }?.key
                        val chans = RtspReader.interleaved(u.header("Transport") ?: "")
                        if (recorded == null || chans == null) {
                            reply(out, "461 Unsupported Transport", cseq)
                        } else {
                            s.channels[recorded] = chans.first
                            reply(out, "200 OK", cseq, "Transport: RTP/AVP/TCP;unicast;interleaved=${chans.first}-${chans.second}",
                                "Session: tvlive;timeout=60")
                        }
                    }
                    "PLAY" -> {
                        if (session === s) { // a PLAY after PAUSE
                            resume()
                            reply(out, "200 OK", cseq, "Session: tvlive")
                            continue
                        }
                        session = s
                        s!!.socket = socket
                        reply(out, "200 OK", cseq, "Session: tvlive", "Range: npt=0.000-", "RTP-Info: ${rtpInfo(s, base)}")
                        synchronized(lock) { t0 = clock() }
                        thread(name = "tvlive-rtsp-play", isDaemon = true) { stream(s, out) }
                    }
                    "PAUSE" -> {
                        pause()
                        reply(out, "200 OK", cseq, "Session: tvlive")
                    }
                    "TEARDOWN" -> {
                        reply(out, "200 OK", cseq)
                        end(s)
                        break
                    }
                    else -> reply(out, "200 OK", cseq, "Session: tvlive") // GET_PARAMETER keep-alives
                }
            }
        } catch (e: IOException) {
            // the player went away
        } finally {
            session?.running = false
            try { socket.close() } catch (e: IOException) { }
        }
    }

    // rtpInfo: where each set-up track starts (its first packet at or after the start).
    private fun rtpInfo(s: Session, base: String): String {
        val controls = s.store.controls()
        val firsts = HashMap<Int, ByteArray>()
        val r = s.store.reader(s.startMs)
        var n = 0
        while (firsts.size < s.channels.size && n++ < 10_000) {
            val p = r.next() ?: break
            if (p.channel in s.channels && p.channel !in firsts) firsts[p.channel] = p.data
        }
        return s.channels.keys.sorted().joinToString(",") { ch ->
            val p = firsts[ch]
            "url=$base/${controls[ch]}" + if (p != null) ";seq=${RtpPackets.sequence(p)};rtptime=${RtpPackets.timestamp(p)}" else ""
        }
    }

    private fun stream(s: Session, out: OutputStream) {
        val rates = HashMap<Int, Int>()
        val tracks = Sdp.tracks(s.store.sdp() ?: "")
        for ((ch, control) in s.store.controls()) rates[ch] = tracks.firstOrNull { it.control == control }?.clockRate ?: 90000
        val anchors = HashMap<Int, Pair<Long, Long>>() // channel → (first RTP timestamp, its arrival)
        val reader = s.store.reader(s.startMs)
        try {
            while (s.running) {
                val p = reader.next()
                if (p == null) {
                    sleep(5)
                    continue
                }
                val to = s.channels[p.channel] ?: continue
                val ts = RtpPackets.timestamp(p.data)
                val a = anchors.getOrPut(p.channel) { ts to p.arrivalMs }
                val delta = ((ts - a.first) and 0xffffffffL).let { if (it >= 0x80000000L) it - 0x100000000L else it }
                val media = a.second + delta * 1000 / (rates[p.channel] ?: 90000)
                val due = media - s.startMs - s.burstMs
                while (s.running) {
                    val left = due - elapsed()
                    if (left <= 0 && !paused) break
                    sleep(if (paused) 10 else minOf(left, 10))
                }
                if (!s.running) break
                synchronized(out) { out.write(RtspReader.frame(to, p.data)) }
                served = media
            }
        } catch (e: IOException) {
            s.running = false
        }
    }

    private fun reply(out: OutputStream, status: String, cseq: String, vararg headers: String, body: ByteArray = ByteArray(0)) {
        val text = StringBuilder("RTSP/1.0 $status\r\nCSeq: $cseq\r\n")
        for (h in headers) text.append(h).append("\r\n")
        if (body.isNotEmpty()) text.append("Content-Length: ${body.size}\r\n")
        text.append("\r\n")
        synchronized(out) {
            out.write(text.toString().toByteArray())
            out.write(body)
            out.flush()
        }
    }
}
