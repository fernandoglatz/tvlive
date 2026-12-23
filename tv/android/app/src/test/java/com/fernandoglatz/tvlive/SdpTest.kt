package com.fernandoglatz.tvlive

import org.junit.Assert.assertEquals
import org.junit.Test

class SdpTest {
    private val go2rtc = """v=0
o=- 1 1 IN IP4 0.0.0.0
s=go2rtc/1.9.15
c=IN IP4 0.0.0.0
t=0 0
m=video 0 RTP/AVP 96
a=rtpmap:96 H265/90000
a=fmtp:96 profile-id=1;sprop-sps=QgEB
a=recvonly
a=control:trackID=0
m=audio 0 RTP/AVP 97
a=rtpmap:97 MPEG4-GENERIC/8000
a=fmtp:97 streamtype=5;config=1588
a=recvonly
a=control:trackID=1
""".replace("\n", "\r\n")

    @Test
    fun tracksFromGo2rtc() {
        val tracks = Sdp.tracks(go2rtc)
        assertEquals(listOf(Sdp.Track("video", "trackID=0", "H265", 90000), Sdp.Track("audio", "trackID=1", "MPEG4-GENERIC", 8000)), tracks)
    }

    @Test
    fun aTrackWithoutControlOrRtpmapIsStillCounted() {
        val tracks = Sdp.tracks("v=0\nm=video 0 RTP/AVP 26\nm=audio 0 RTP/AVP 0\na=rtpmap:0 PCMU/8000\n")
        assertEquals(listOf(Sdp.Track("video", "trackID=0", "", 90000), Sdp.Track("audio", "trackID=1", "PCMU", 8000)), tracks)
    }
}
