package com.fernandoglatz.tvlive

import java.io.File
import java.io.RandomAccessFile

/**
 * The live stream's last minutes on disk, to rewind into: every RTP packet as it arrived
 * (interleaved channel, bytes, arrival time, keyframe flag), in segment files of about
 * SEGMENT_MS that start on a keyframe (audio-only streams: every 3 × SEGMENT_MS). The oldest
 * segments go when the newest packet is more than maxAgeMs past them, when they hold more
 * than maxBytes, or when the disk has less than minFreeBytes left (the newest segment
 * always stays). Thread-safe: the upstream appends while the local server reads.
 */
class TimeshiftStore(
    private val dir: File,
    private val maxAgeMs: Long,
    private val maxBytes: Long,
    private val minFreeBytes: Long,
    private val freeBytes: () -> Long,
    private val clock: () -> Long,
) {
    class Packet(val channel: Int, val data: ByteArray, val arrivalMs: Long, val keyframe: Boolean)

    private class Entry(val arrivalMs: Long, val channel: Int, val offset: Long, val length: Int, val keyframe: Boolean)

    private class Segment(val id: Long, val file: RandomAccessFile, val path: File, val startMs: Long) {
        val entries = ArrayList<Entry>()
        var bytes = 0L
        var hasKey = false
    }

    private val segments = ArrayDeque<Segment>()
    private var nextId = 0L
    private var total = 0L
    private var sdp: String? = null
    private var controls: Map<Int, String> = emptyMap()

    init {
        dir.mkdirs()
        dir.listFiles()?.forEach { it.delete() }
    }

    @Synchronized
    fun setSession(sdp: String, controls: Map<Int, String>) {
        this.sdp = sdp
        this.controls = controls
    }

    @Synchronized
    fun sdp(): String? = sdp

    /** Interleaved channel → the track's control ("trackID=0"). */
    @Synchronized
    fun controls(): Map<Int, String> = controls

    @Synchronized
    fun append(channel: Int, data: ByteArray, keyframe: Boolean) {
        val now = clock()
        val cur = segments.lastOrNull()
        val age = if (cur == null) 0 else now - cur.startMs
        val seg = if (cur == null || (keyframe && age >= SEGMENT_MS) || (!cur.hasKey && age >= 3 * SEGMENT_MS)) newSegment(now) else cur
        val offset = seg.file.length()
        seg.file.seek(offset)
        seg.file.write(data)
        seg.entries += Entry(now, channel, offset, data.size, keyframe)
        seg.bytes += data.size
        seg.hasKey = seg.hasKey || keyframe
        total += data.size
        trim(now)
    }

    private fun newSegment(now: Long): Segment {
        val path = File(dir, "seg-${nextId}")
        val s = Segment(nextId++, RandomAccessFile(path, "rw"), path, now)
        segments.addLast(s)
        return s
    }

    private fun trim(now: Long) {
        while (segments.size > 1) {
            val second = segments.elementAt(1)
            val old = now - second.startMs >= maxAgeMs
            if (!old && total <= maxBytes && freeBytes() >= minFreeBytes) break
            drop(segments.removeFirst())
        }
    }

    private fun drop(s: Segment) {
        total -= s.bytes
        try { s.file.close() } catch (e: Exception) { }
        s.path.delete()
    }

    @Synchronized
    fun hasPackets(): Boolean = segments.any { it.entries.isNotEmpty() }

    @Synchronized
    fun oldestMs(): Long = segments.firstOrNull { it.entries.isNotEmpty() }?.entries?.first()?.arrivalMs ?: 0

    @Synchronized
    fun newestMs(): Long = segments.lastOrNull { it.entries.isNotEmpty() }?.entries?.last()?.arrivalMs ?: 0

    @Synchronized
    fun bytes(): Long = total

    /** The arrival time of the latest keyframe at or before ms (the oldest one when ms is earlier); null with none. */
    @Synchronized
    fun keyframeAtOrBefore(ms: Long): Long? {
        var first: Long? = null
        var best: Long? = null
        for (s in segments) for (e in s.entries) {
            if (!e.keyframe) continue
            if (first == null) first = e.arrivalMs
            if (e.arrivalMs <= ms) best = e.arrivalMs else return best ?: first
        }
        return best ?: first
    }

    /** A reader from the first packet that arrived at or after fromMs; it follows later appends. */
    @Synchronized
    fun reader(fromMs: Long): Reader {
        for (s in segments) {
            val i = s.entries.indexOfFirst { it.arrivalMs >= fromMs }
            if (i >= 0) return Reader(s.id, i)
        }
        return Reader(segments.lastOrNull()?.id ?: nextId, segments.lastOrNull()?.entries?.size ?: 0)
    }

    inner class Reader internal constructor(private var segId: Long, private var index: Int) {
        /** The next packet; null when none has arrived yet. */
        fun next(): Packet? = synchronized(this@TimeshiftStore) {
            while (true) {
                val first = segments.firstOrNull() ?: return null
                if (segId < first.id) { // trimmed under the reader: on from the oldest kept
                    segId = first.id
                    index = 0
                }
                val s = segments.firstOrNull { it.id == segId } ?: return null
                if (index < s.entries.size) {
                    val e = s.entries[index++]
                    val data = ByteArray(e.length)
                    s.file.seek(e.offset)
                    s.file.readFully(data)
                    return Packet(e.channel, data, e.arrivalMs, e.keyframe)
                }
                val after = segments.firstOrNull { it.id > segId } ?: return null
                segId = after.id
                index = 0
            }
            @Suppress("UNREACHABLE_CODE")
            null
        }
    }

    @Synchronized
    fun clear() {
        while (segments.isNotEmpty()) drop(segments.removeFirst())
        total = 0
        sdp = null
        controls = emptyMap()
        dir.listFiles()?.forEach { it.delete() }
    }

    /** Clears it and removes its folder (a store no longer used). */
    @Synchronized
    fun close() {
        clear()
        dir.delete()
    }

    companion object {
        const val SEGMENT_MS = 5000L
    }
}
