package com.fernandoglatz.tvlive

import android.view.KeyEvent

/**
 * The remote's keys the WebView does not hand on reliably, sent to the page as the codes
 * platform.js names for Android (ANDROID_KEYS). D-pad, OK and digits stay with the WebView.
 */
object RemoteKeys {
    fun pageCode(androidKeyCode: Int): Int? = when (androidKeyCode) {
        KeyEvent.KEYCODE_BACK -> 461
        KeyEvent.KEYCODE_CHANNEL_UP -> 427
        KeyEvent.KEYCODE_CHANNEL_DOWN -> 428
        KeyEvent.KEYCODE_MEDIA_PLAY -> 415
        KeyEvent.KEYCODE_MEDIA_PAUSE -> 19
        KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE -> 10252
        KeyEvent.KEYCODE_MENU, KeyEvent.KEYCODE_GUIDE -> 458
        KeyEvent.KEYCODE_MEDIA_REWIND -> 37
        KeyEvent.KEYCODE_MEDIA_FAST_FORWARD -> 39
        else -> null
    }

    /** JavaScript dispatching a [type] ("keydown"/"keyup") event with [code] where the focus is. */
    fun script(code: Int, type: String): String =
        "(function(){var e=document.createEvent('Event');e.initEvent('$type',true,true);" +
            "Object.defineProperty(e,'keyCode',{value:$code});Object.defineProperty(e,'which',{value:$code});" +
            "(document.activeElement||document).dispatchEvent(e);})();"
}
