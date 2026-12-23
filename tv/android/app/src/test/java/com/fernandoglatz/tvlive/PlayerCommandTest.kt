package com.fernandoglatz.tvlive

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class PlayerCommandTest {
    @Test
    fun commandsFromThePage() {
        assertEquals(PlayerCommand.Live(3, "wss://s/api/ws?src=a&token=t", "camera"),
            PlayerCommand.parse("""{"cmd":"live","seq":3,"url":"wss://s/api/ws?src=a&token=t","kind":"camera"}"""))
        assertEquals(PlayerCommand.File(4, "http://f/m.mkv", 61.5), PlayerCommand.parse("""{"cmd":"file","seq":4,"url":"http://f/m.mkv","at":61.5}"""))
        assertEquals(PlayerCommand.Seek(-30.0), PlayerCommand.parse("""{"cmd":"seek","seconds":-30}"""))
        assertEquals(PlayerCommand.Stop, PlayerCommand.parse("""{"cmd":"stop"}"""))
        assertEquals(PlayerCommand.Toggle, PlayerCommand.parse("""{"cmd":"toggle"}"""))
        assertEquals(PlayerCommand.Hold, PlayerCommand.parse("""{"cmd":"hold"}"""))
        assertEquals(PlayerCommand.Hold, PlayerCommand.parse("""{"cmd":"pause"}"""), "a live pause keeps recording: as hold")
        assertEquals(PlayerCommand.Resume, PlayerCommand.parse("""{"cmd":"resume"}"""))
    }

    @Test
    fun nonsenseIsNoCommand() {
        for (s in listOf("", "nonsense", "{}", """{"cmd":"live","seq":1}""", """{"cmd":"explode"}""", "[1]")) {
            assertNull(s, PlayerCommand.parse(s))
        }
    }

    private fun assertEquals(expected: Any, actual: Any?, message: String) = org.junit.Assert.assertEquals(message, expected, actual)
}
