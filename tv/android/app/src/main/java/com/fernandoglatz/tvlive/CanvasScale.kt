package com.fernandoglatz.tvlive

/**
 * The WebView's scale for the TV interface's fixed 1920×1080 canvas (ui.css): the whole
 * canvas on the screen, one canvas pixel per screen pixel on a Full HD screen whatever the
 * device's density (2026-12-23: a Google TV stick at density 2 showed it at 2×).
 */
object CanvasScale {
    private const val WIDTH = 1920
    private const val HEIGHT = 1080

    /** The scale in percent for a screen of [width]×[height] pixels; 0 (the WebView's own) when unknown. */
    fun percent(width: Int, height: Int): Int {
        if (width <= 0 || height <= 0) return 0
        return minOf(width * 100 / WIDTH, height * 100 / HEIGHT)
    }
}
