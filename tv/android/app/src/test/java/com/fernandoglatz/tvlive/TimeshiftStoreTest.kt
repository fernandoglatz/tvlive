package com.fernandoglatz.tvlive

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

class TimeshiftStoreTest {
    @get:Rule
    val tmp = TemporaryFolder()

    private var now = 1_000_000L
    private var free = 10L shl 30

    private fun store(maxAgeMs: Long = 300_000, maxBytes: Long = 400L shl 20, minFree: Long = 1L shl 30) =
        TimeshiftStore(tmp.newFolder(), maxAgeMs, maxBytes, minFree, { free }, { now })

    private fun packet(n: Int, size: Int = 100) = ByteArray(size) { n.toByte() }

    @Test
    fun keepsPacketsInOrderAndReadsThemBack() {
        val s = store()
        s.append(0, packet(1), true); now += 40
        s.append(2, packet(2), false); now += 40
        s.append(0, packet(3), false)
        assertEquals(1_000_000L, s.oldestMs())
        assertEquals(1_000_080L, s.newestMs())
        val r = s.reader(s.keyframeAtOrBefore(1_000_050)!!)
        val got = generateSequence { r.next() }.toList()
        assertEquals(listOf(0, 2, 0), got.map { it.channel })
        assertEquals(listOf(1, 2, 3), got.map { it.data[0].toInt() })
        assertEquals(listOf(1_000_000L, 1_000_040L, 1_000_080L), got.map { it.arrivalMs })
        assertTrue(got[0].keyframe)
    }

    @Test
    fun aReaderFollowsPacketsAppendedLater() {
        val s = store()
        s.append(0, packet(1), true)
        val r = s.reader(s.oldestMs())
        assertEquals(1, r.next()!!.data[0].toInt())
        assertNull(r.next())
        now += 10
        s.append(0, packet(2), false)
        assertEquals(2, r.next()!!.data[0].toInt())
    }

    @Test
    fun trimsByAge() {
        val s = store(maxAgeMs = 10_000)
        for (i in 0 until 30) {
            s.append(0, packet(i), i % 5 == 0); now += 1000
        }
        assertTrue(s.newestMs() - s.oldestMs() <= 10_000 + TimeshiftStore.SEGMENT_MS)
        assertTrue("the oldest kept packet starts on a keyframe", s.reader(s.oldestMs()).next()!!.keyframe)
    }

    @Test
    fun trimsBySizeAndBySpaceLeft() {
        val s = store(maxBytes = 20_000)
        for (i in 0 until 100) {
            s.append(0, packet(i, 1000), i % 10 == 0); now += 200
        }
        assertTrue("bytes ${s.bytes()}", s.bytes() <= 20_000 + 1000 * (TimeshiftStore.SEGMENT_MS / 200 + 1))
        val low = store()
        free = (1L shl 30) - 1 // below the floor: keep only the newest segment
        for (i in 0 until 50) {
            low.append(0, packet(i, 1000), i % 10 == 0); now += 500
        }
        assertTrue(low.newestMs() - low.oldestMs() <= 2 * TimeshiftStore.SEGMENT_MS)
    }

    @Test
    fun keyframeLookupClampsToTheOldestAndIgnoresLateOnes() {
        val s = store()
        s.append(0, packet(1), false); now += 100
        s.append(0, packet(2), true); now += 100
        s.append(0, packet(3), false); now += 100
        s.append(0, packet(4), true)
        assertEquals(1_000_100L, s.keyframeAtOrBefore(1_000_250))
        assertEquals(1_000_100L, s.keyframeAtOrBefore(0), "before everything: the oldest keyframe")
        assertEquals(1_000_300L, s.keyframeAtOrBefore(Long.MAX_VALUE))
        val empty = store()
        assertNull(empty.keyframeAtOrBefore(5))
        assertFalse(empty.hasPackets())
    }

    @Test
    fun clearForgetsEverythingAndItsFiles() {
        val dir = tmp.newFolder()
        val s = TimeshiftStore(dir, 300_000, 400L shl 20, 1L shl 30, { free }, { now })
        s.setSession("v=0\r\n", mapOf(0 to "trackID=0"))
        s.append(0, packet(1), true)
        s.clear()
        assertFalse(s.hasPackets())
        assertNull(s.sdp())
        assertEquals(0, dir.listFiles()!!.size)
    }

    private fun assertEquals(expected: Long, actual: Long?, message: String) = org.junit.Assert.assertEquals(message, expected, actual)
}

class TimeshiftStoreCloseTest {
    @get:Rule
    val tmp = TemporaryFolder()

    @Test
    fun closeRemovesItsFolderAndALateAppendFailsInsteadOfWritingThere() {
        val dir = java.io.File(tmp.root, "p1")
        val s = TimeshiftStore(dir, 300_000, 400L shl 20, 0, { Long.MAX_VALUE }, { 0L })
        s.append(0, ByteArray(10), true)
        s.close()
        assertFalse(dir.exists())
        val late = runCatching { s.append(0, ByteArray(10), true) } // the stopped upstream's last packet
        assertTrue("fails (no folder) or leaves no file", late.isFailure || !dir.exists() || dir.listFiles().isNullOrEmpty())
    }
}
