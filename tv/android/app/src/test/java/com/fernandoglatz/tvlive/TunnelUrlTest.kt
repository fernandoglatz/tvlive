package com.fernandoglatz.tvlive

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class TunnelUrlTest {
    @Test
    fun theStreamAddressBecomesTheTunnel() {
        assertEquals("wss://tv.example/api/tv/rtsp?src=tvlive_ch_7&token=abc",
            TunnelUrl.of("wss://tv.example/api/ws?src=tvlive_ch_7&token=abc"))
        assertEquals("ws://192.168.1.10:8095/api/tv/rtsp?src=cam01&token=t",
            TunnelUrl.of("ws://192.168.1.10:8095/api/ws?src=cam01&token=t"))
    }

    @Test
    fun otherAddressesAreNotStreams() {
        assertNull(TunnelUrl.of("http://iptv/1.ts"))
        assertNull(TunnelUrl.of("wss://tv.example/other?src=a&token=b"))
        assertNull(TunnelUrl.of("wss://tv.example/api/ws?token=b"))
        assertNull(TunnelUrl.of(""))
    }
}
