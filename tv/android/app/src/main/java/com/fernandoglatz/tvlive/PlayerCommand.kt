package com.fernandoglatz.tvlive

import org.json.JSONObject

/** A command from the page's nativePlayer.js (TvLiveAndroid.player(json)). */
sealed class PlayerCommand {
    data class Live(val seq: Int, val url: String, val kind: String) : PlayerCommand()
    data class File(val seq: Int, val url: String, val at: Double) : PlayerCommand()
    data class Seek(val seconds: Double) : PlayerCommand()
    object Stop : PlayerCommand()
    object Toggle : PlayerCommand()
    object Hold : PlayerCommand()
    object Resume : PlayerCommand()

    companion object {
        fun parse(json: String): PlayerCommand? = try {
            val o = JSONObject(json)
            when (o.optString("cmd")) {
                "live" -> if (o.has("seq") && o.optString("url").isNotEmpty()) Live(o.getInt("seq"), o.getString("url"), o.optString("kind", "stream")) else null
                "file" -> if (o.has("seq") && o.optString("url").isNotEmpty()) File(o.getInt("seq"), o.getString("url"), o.optDouble("at", 0.0)) else null
                "seek" -> if (o.has("seconds")) Seek(o.getDouble("seconds")) else null
                "stop" -> Stop
                "toggle" -> Toggle
                "hold", "pause" -> Hold // a live pause keeps recording: the same as hold
                "resume" -> Resume
                else -> null
            }
        } catch (e: Exception) {
            null
        }
    }
}
