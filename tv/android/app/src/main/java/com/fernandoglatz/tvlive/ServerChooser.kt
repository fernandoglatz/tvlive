package com.fernandoglatz.tvlive

import java.net.HttpURLConnection
import java.net.URL

/**
 * Which of the build's server addresses to use: the first that answers as tvlive, tried in
 * order (the home network's address first), else the last one, used without asking (the
 * public host keeps /healthz behind its login; only /api/tv/ and /api/ws are open there).
 */
object ServerChooser {
    const val TIMEOUT_MS = 1500

    /** The comma-separated addresses, trimmed, without a trailing slash or empty entries. */
    fun parse(list: String): List<String> =
        list.split(',').map { it.trim().trimEnd('/') }.filter { it.isNotEmpty() }

    /** The first address [healthy] accepts, all but the last asked in order; else the last. */
    fun choose(servers: List<String>, healthy: (String) -> Boolean): String {
        if (servers.isEmpty()) return ""
        return servers.dropLast(1).firstOrNull(healthy) ?: servers.last()
    }

    /** tvlive answers at [base]: GET /healthz gives 200 and "ok" within [timeoutMs]. */
    fun httpHealthy(base: String, timeoutMs: Int = TIMEOUT_MS): Boolean {
        var conn: HttpURLConnection? = null
        return try {
            conn = (URL("$base/healthz").openConnection() as HttpURLConnection).apply {
                connectTimeout = timeoutMs
                readTimeout = timeoutMs
                instanceFollowRedirects = false
                useCaches = false
            }
            conn.responseCode == 200 && conn.inputStream.bufferedReader().use { it.readText(); }.trim() == "ok"
        } catch (e: Exception) {
            false
        } finally {
            conn?.disconnect()
        }
    }
}
