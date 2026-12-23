package com.fernandoglatz.tvlive


/** The RTSP tunnel address for a stream's MSE address (".../api/ws?src=…&token=…"). */
object TunnelUrl {
    private val shape = Regex("^(wss?://[^/?#]+)/api/ws\\?(.*)$")

    fun of(mse: String): String? {
        val m = shape.find(mse) ?: return null
        val query = m.groupValues[2]
        val names = query.split('&').map { it.substringBefore('=') }
        if ("src" !in names || "token" !in names) return null
        return m.groupValues[1] + "/api/tv/rtsp?" + query
    }

}
