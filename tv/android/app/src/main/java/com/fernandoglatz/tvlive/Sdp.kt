package com.fernandoglatz.tvlive

/** The media tracks of a session description, in order. */
object Sdp {
    data class Track(val media: String, val control: String, val codec: String, val clockRate: Int)

    fun tracks(sdp: String): List<Track> {
        val out = mutableListOf<Track>()
        var media: String? = null
        var control: String? = null
        var codec = ""
        var clock = 0
        fun close() {
            val m = media ?: return
            out += Track(m, control ?: "trackID=${out.size}", codec, if (clock > 0) clock else if (m == "video") 90000 else 8000)
        }
        for (raw in sdp.lineSequence()) {
            val line = raw.trim()
            when {
                line.startsWith("m=") -> {
                    close()
                    media = line.substring(2).substringBefore(' ')
                    control = null
                    codec = ""
                    clock = 0
                }
                media != null && line.startsWith("a=control:") -> control = line.substringAfter("a=control:")
                media != null && line.startsWith("a=rtpmap:") -> {
                    val enc = line.substringAfter(' ', "").split('/')
                    codec = enc.getOrElse(0) { "" }.uppercase()
                    clock = enc.getOrNull(1)?.toIntOrNull() ?: 0
                }
            }
        }
        close()
        return out
    }
}
