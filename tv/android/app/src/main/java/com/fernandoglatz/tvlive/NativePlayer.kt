package com.fernandoglatz.tvlive

import android.content.Context
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Log
import android.view.SurfaceView
import androidx.annotation.OptIn
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DefaultHttpDataSource
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.rtsp.RtspMediaSource
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import okhttp3.OkHttpClient
import org.json.JSONObject
import java.io.File
import java.util.concurrent.TimeUnit

/**
 * The page's native player (nativePlayer.js): ExoPlayer on a SurfaceView under the WebView.
 * Live media comes from go2rtc through tvlive's tunnel (Upstream), kept in a TimeshiftStore
 * and played from the LocalRtspServer: live a reserve behind the newest, rewound from an
 * earlier keyframe; hold and pause stop the picture while the store goes on filling.
 * Files play from their address. Runs on the main thread; events go to emit (JSON).
 */
@OptIn(UnstableApi::class)
class NativePlayer(private val context: Context, private val surface: SurfaceView, private val emit: (String) -> Unit) {
    private val main = Handler(Looper.getMainLooper())
    private val http = OkHttpClient.Builder().connectTimeout(10, TimeUnit.SECONDS).readTimeout(0, TimeUnit.MILLISECONDS)
        .pingInterval(20, TimeUnit.SECONDS).build()
    // One store per live play, in its own folder: the play before's upstream may still add a
    // last packet while it stops, and must not add it to the next channel's.
    private val timeshift = File(context.cacheDir, "timeshift").also { it.deleteRecursively() }
    private var store = newStore(0)

    private fun newStore(n: Int) = TimeshiftStore(File(timeshift, "p$n"), MAX_BACK_MS, MAX_BYTES, MIN_FREE,
        { context.cacheDir.usableSpace }, { SystemClock.elapsedRealtime() })
    private val local = LocalRtspServer()
    private var exo: ExoPlayer? = null

    private var seq = 0
    private var mode: String? = null // "live" | "file" | null
    private var kind = "stream"
    private var upstream: Upstream? = null
    private var startMs = 0L     // the store time the local session started from
    private var firstMs = 0L     // the store time of the first packet of this play
    private var shifted = false  // rewound or held: not at live
    private var held = false
    private var started = false
    private var rebuffers = 0
    private var rewinds = 0
    private var lastFrames = 0
    private var lastFramesAt = 0L
    private var fps: Double? = null
    private var statusCount = 0

    private val tick = object : Runnable {
        override fun run() {
            if (mode != null) {
                pushStatus()
                main.postDelayed(this, 1000)
            }
        }
    }
    private val trace = object : Runnable {
        override fun run() {
            if (mode == "live") {
                event("trace", JSONObject().put("line", "native live: rebuffers=$rebuffers rewinds=$rewinds dropped=${dropped()} kept=${keptS()} s gap=${(upstream?.longestGapMs() ?: 0) / 1000.0} s"))
                rebuffers = 0
                rewinds = 0
                main.postDelayed(this, TRACE_MS)
            }
        }
    }
    // dropped(): video frames the decoder dropped (late) since the last call.
    private var droppedBefore = 0
    private fun dropped(): Int {
        val c = exo?.videoDecoderCounters ?: return 0
        c.ensureUpdated()
        val n = c.droppedBufferCount - droppedBefore
        droppedBefore = c.droppedBufferCount
        return maxOf(0, n)
    }

    private val watchdog = Runnable { if (mode != null && !started) fail("no picture in ${START_MS / 1000} s") }

    private fun player(): ExoPlayer = exo ?: ExoPlayer.Builder(context)
        .setLoadControl(DefaultLoadControl.Builder().setBufferDurationsMs(5000, 30000, 500, 3000).build())
        .setMediaSourceFactory(DefaultMediaSourceFactory(DefaultHttpDataSource.Factory().setAllowCrossProtocolRedirects(true).setUserAgent("tvlive")))
        .build().also { p ->
            p.setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MOVIE).build(), true)
            p.setVideoSurfaceView(surface)
            p.addListener(object : Player.Listener {
                override fun onRenderedFirstFrame() = started()

                override fun onPlaybackStateChanged(state: Int) {
                    when (state) {
                        Player.STATE_READY -> if (mode == "live" && upstream?.hasVideo == false) started()
                        Player.STATE_BUFFERING -> if (started) rebuffers++
                        Player.STATE_ENDED -> if (mode == "file") event("ended") else if (mode == "live") goLive()
                    }
                }

                override fun onPlayerError(error: PlaybackException) = fail(error.errorCodeName + (error.message?.let { ": $it" } ?: ""))
            })
            exo = p
        }

    fun command(c: PlayerCommand) {
        when (c) {
            is PlayerCommand.Live -> playLive(c)
            is PlayerCommand.File -> playFile(c)
            is PlayerCommand.Stop -> stop()
            is PlayerCommand.Seek -> seek(c.seconds)
            is PlayerCommand.Toggle -> exo?.let { it.playWhenReady = !it.playWhenReady; pushStatus() }
            is PlayerCommand.Hold -> hold()
            is PlayerCommand.Resume -> resume()
        }
    }

    private fun reset(newSeq: Int, newMode: String?) {
        main.removeCallbacks(tick)
        main.removeCallbacks(trace)
        main.removeCallbacks(watchdog)
        upstream?.stop()
        upstream = null
        local.stop()
        exo?.stop()
        exo?.clearMediaItems()
        store.close()
        store = newStore(newSeq)
        seq = newSeq
        mode = newMode
        shifted = false
        held = false
        started = false
        rebuffers = 0
        rewinds = 0
        fps = null
        lastFrames = 0
        droppedBefore = 0
    }

    private fun playLive(c: PlayerCommand.Live) {
        val tunnel = TunnelUrl.of(c.url)
        reset(c.seq, "live")
        kind = c.kind
        if (tunnel == null) {
            fail("not a stream address")
            return
        }
        val mySeq = seq
        val up = Upstream(http, tunnel, store, object : Upstream.Listener {
            override fun onStartable() = main.post { if (seq == mySeq && mode == "live") firstStart() }.let { }
            override fun onFailed(message: String) = main.post { if (seq == mySeq) fail(message) }.let { }
        }, { SystemClock.elapsedRealtime() })
        upstream = up
        up.start()
        main.postDelayed(watchdog, START_MS)
        main.postDelayed(tick, 1000)
        main.postDelayed(trace, TRACE_MS)
    }

    private fun firstStart() {
        firstMs = store.oldestMs()
        goLive()
    }

    // reserveMs: how far behind the newest live plays: cameras close to it; channels, sent
    // in bursts, 1.6 × the longest gap of the last two minutes (as msePlayer), at most 15 s.
    private fun reserveMs(): Long = if (kind == "camera") 500 else minOf(15_000L, maxOf(1_000L, (upstream?.longestGapMs() ?: 0) * 16 / 10))

    private fun goLive() {
        val newest = store.newestMs()
        val from = if (upstream?.hasVideo == false) maxOf(store.oldestMs(), newest - reserveMs()) else
            store.keyframeAtOrBefore(newest - reserveMs()) ?: return
        shifted = false
        held = false
        startFrom(from, burstMs = maxOf(0, newest - from))
    }

    private fun startFrom(from: Long, burstMs: Long) {
        startMs = from
        val url = local.open(store, from, burstMs)
        val p = player()
        p.setMediaSource(RtspMediaSource.Factory().setForceUseRtpTcp(true).setTimeoutMs(10_000).createMediaSource(MediaItem.fromUri(Uri.parse(url))))
        p.prepare()
        p.playWhenReady = true
        pushStatus()
    }

    private fun playFile(c: PlayerCommand.File) {
        reset(c.seq, "file")
        val p = player()
        p.setMediaItem(MediaItem.fromUri(c.url), (c.at * 1000).toLong())
        p.prepare()
        p.playWhenReady = true
        main.postDelayed(watchdog, FILE_START_MS)
        main.postDelayed(tick, 1000)
    }

    private fun stop() {
        reset(seq + 1, null)
    }

    // picture: the store time of the picture on screen (live media).
    private fun picture(): Long = startMs + (exo?.currentPosition ?: 0)

    private fun seek(seconds: Double) {
        val p = exo ?: return
        if (mode == "file") {
            val d = p.duration.takeIf { it > 0 } ?: Long.MAX_VALUE
            p.seekTo((p.currentPosition + (seconds * 1000).toLong()).coerceIn(0, maxOf(0, d - 1000)))
            pushStatus()
            return
        }
        if (mode != "live" || !started) return
        val newest = store.newestMs()
        val target = picture() + (seconds * 1000).toLong()
        if (seconds > 0 && target >= newest - reserveMs() - LIVE_GAP_MS) {
            goLive()
            return
        }
        rewinds++
        shifted = true
        held = false
        val from = store.keyframeAtOrBefore(maxOf(target, store.oldestMs())) ?: return
        startFrom(from, BURST_MS)
    }

    private fun hold() {
        if (mode != "live") return
        held = true
        shifted = true
        local.pause()
        exo?.playWhenReady = false
        pushStatus()
    }

    private fun resume() {
        if (mode != "live" || !held) return
        held = false
        local.resume()
        exo?.playWhenReady = true
        pushStatus()
    }

    private fun started() {
        if (started || mode == null) return
        started = true
        main.removeCallbacks(watchdog)
        event("started")
    }

    private fun fail(message: String) {
        if (mode == null) return
        event("error", JSONObject().put("message", message))
        val s = seq
        reset(s, null) // the page decides what next (MSE fallback, a retry)
    }

    private fun keptS(): Long = if (store.hasPackets()) (store.newestMs() - store.oldestMs()) / 1000 else 0

    private fun pushStatus() {
        val p = exo
        val o = JSONObject()
        if (mode == "live") {
            val newest = store.newestMs()
            val behind = if (store.hasPackets()) maxOf(0, (newest - picture() - reserveMs()) / 1000) else 0
            if (shifted && !held && behind <= LIVE_GAP_MS / 1000) shifted = false // caught up
            o.put("live", !shifted).put("behind", if (shifted) behind else 0).put("max", keptS())
                .put("played", maxOf(0.0, (picture() - firstMs) / 1000.0))
        } else if (p != null) {
            o.put("position", p.currentPosition / 1000.0).put("duration", maxOf(0L, p.duration) / 1000.0)
        }
        o.put("paused", p?.playWhenReady == false)
        val st = stats()
        o.put("stats", st)
        if (++statusCount % 10 == 0) { // for adb logcat -s tvlive
            Log.i("tvlive", "$mode fps=${st.opt("fps")} ${st.opt("video")} ${st.opt("width")}x${st.opt("height")} " +
                "dropped=${exo?.videoDecoderCounters?.droppedBufferCount} rebuffers=$rebuffers behind=${o.opt("behind")} kept=${keptS()} s")
        }
        event("status", o)
    }

    private fun stats(): JSONObject {
        val p = exo ?: return JSONObject()
        val v = p.videoFormat
        val a = p.audioFormat
        val counters = p.videoDecoderCounters
        val now = SystemClock.elapsedRealtime()
        if (counters != null) {
            counters.ensureUpdated()
            val frames = counters.renderedOutputBufferCount
            if (lastFramesAt > 0 && now > lastFramesAt && frames >= lastFrames) {
                fps = Math.round((frames - lastFrames) * 10000.0 / (now - lastFramesAt)) / 10.0
            }
            lastFrames = frames
            lastFramesAt = now
        }
        return JSONObject().put("video", codec(v?.sampleMimeType)).put("audio", codec(a?.sampleMimeType))
            .put("width", v?.width?.takeIf { it > 0 }).put("height", v?.height?.takeIf { it > 0 }).put("fps", fps)
            .put("mbps", v?.bitrate?.takeIf { it > 0 }?.let { Math.round(it / 100_000.0) / 10.0 })
    }

    private fun codec(mime: String?): String? = when (mime) {
        null -> null
        "video/avc" -> "H.264"
        "video/hevc" -> "HEVC"
        "video/mpeg2" -> "MPEG-2"
        "audio/mp4a-latm" -> "AAC"
        "audio/ac3" -> "AC-3"
        "audio/eac3" -> "E-AC-3"
        "audio/mpeg" -> "MP3"
        else -> mime.substringAfter('/').uppercase()
    }

    private fun event(type: String, o: JSONObject = JSONObject()) {
        emit(o.put("seq", seq).put("type", type).toString())
    }

    fun onBackground() {
        exo?.playWhenReady = false
        if (mode == "live") hold()
    }

    fun release() {
        reset(seq + 1, null)
        exo?.release()
        exo = null
        local.close()
    }

    companion object {
        private const val MAX_BACK_MS = 300_000L
        private const val MAX_BYTES = 400L shl 20
        private const val MIN_FREE = 1L shl 30
        private const val START_MS = 15_000L
        private const val FILE_START_MS = 30_000L
        private const val TRACE_MS = 60_000L
        private const val LIVE_GAP_MS = 3_000L
        private const val BURST_MS = 1_000L
    }
}
