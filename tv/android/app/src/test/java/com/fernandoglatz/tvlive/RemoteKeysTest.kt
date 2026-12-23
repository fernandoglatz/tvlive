package com.fernandoglatz.tvlive

import android.view.KeyEvent
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteKeysTest {
    @Test
    fun injectedKeysUseThePagesCodes() {
        val expected = mapOf(
            KeyEvent.KEYCODE_BACK to 461,
            KeyEvent.KEYCODE_CHANNEL_UP to 427,
            KeyEvent.KEYCODE_CHANNEL_DOWN to 428,
            KeyEvent.KEYCODE_MEDIA_PLAY to 415,
            KeyEvent.KEYCODE_MEDIA_PAUSE to 19,
            KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE to 10252,
            KeyEvent.KEYCODE_MENU to 458,
            KeyEvent.KEYCODE_GUIDE to 458,
            KeyEvent.KEYCODE_MEDIA_REWIND to 37,
            KeyEvent.KEYCODE_MEDIA_FAST_FORWARD to 39,
        )
        for ((key, code) in expected) {
            assertEquals("key $key", code, RemoteKeys.pageCode(key))
        }
    }

    @Test
    fun theWebViewKeepsTheRest() {
        for (key in listOf(KeyEvent.KEYCODE_DPAD_UP, KeyEvent.KEYCODE_DPAD_CENTER, KeyEvent.KEYCODE_ENTER, KeyEvent.KEYCODE_5, KeyEvent.KEYCODE_HOME)) {
            assertNull("key $key", RemoteKeys.pageCode(key))
        }
    }

    @Test
    fun scriptDispatchesTheKeyOnTheFocusedElement() {
        val js = RemoteKeys.script(461, "keydown")
        assertTrue(js, js.contains("'keydown'"))
        assertTrue(js, js.contains("461"))
        assertTrue(js, js.contains("document.activeElement"))
        assertTrue(RemoteKeys.script(19, "keyup").contains("'keyup'"))
    }
}
