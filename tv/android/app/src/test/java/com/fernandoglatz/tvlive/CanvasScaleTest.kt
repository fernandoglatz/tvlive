package com.fernandoglatz.tvlive

import org.junit.Assert.assertEquals
import org.junit.Test

class CanvasScaleTest {
    @Test
    fun theTvCanvasFillsTheScreenWhateverTheDensity() {
        // 2026-12-23, a Google TV stick: 1920×1080 pixels at density 2 showed the page at 2×.
        assertEquals(100, CanvasScale.percent(1920, 1080))
        assertEquals(200, CanvasScale.percent(3840, 2160))
        assertEquals(66, CanvasScale.percent(1280, 720))
    }

    @Test
    fun anOddScreenFitsTheWholeCanvas() {
        assertEquals(66, CanvasScale.percent(1280, 800), "wider than tall by less: the width decides")
        assertEquals(50, CanvasScale.percent(2560, 540), "very wide: the height decides")
    }

    @Test
    fun noSizeYetLeavesTheWebViewsDefault() {
        assertEquals(0, CanvasScale.percent(0, 1080))
        assertEquals(0, CanvasScale.percent(1920, -1))
    }

    private fun assertEquals(expected: Int, actual: Int, message: String) = org.junit.Assert.assertEquals(message, expected, actual)
}
