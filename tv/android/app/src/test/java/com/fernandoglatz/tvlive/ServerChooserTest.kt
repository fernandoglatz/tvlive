package com.fernandoglatz.tvlive

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import java.net.ServerSocket
import kotlin.concurrent.thread

class ServerChooserTest {
    @Test
    fun parseTrimsAndDropsEmpty() {
        assertEquals(listOf("http://a:1", "https://b"), ServerChooser.parse(" http://a:1/ ,, https://b ,"))
        assertEquals(emptyList<String>(), ServerChooser.parse(""))
    }

    @Test
    fun firstHealthyWins() {
        val asked = mutableListOf<String>()
        val chosen = ServerChooser.choose(listOf("http://lan", "http://other", "https://public")) { asked += it; it == "http://other" }
        assertEquals("http://other", chosen)
        assertEquals(listOf("http://lan", "http://other"), asked)
    }

    @Test
    fun fallsBackToLast() {
        val asked = mutableListOf<String>()
        val chosen = ServerChooser.choose(listOf("http://lan", "https://public")) { asked += it; false }
        assertEquals("https://public", chosen)
        assertEquals("the last address is never probed", listOf("http://lan"), asked)
    }

    @Test
    fun singleNotProbed() {
        assertEquals("https://public", ServerChooser.choose(listOf("https://public")) { error("probed") })
        assertEquals("", ServerChooser.choose(emptyList()) { error("probed") })
    }

    // A tiny HTTP server: answers each path with a canned raw response.
    private fun serve(answers: Map<String, String>): ServerSocket {
        val socket = ServerSocket(0)
        thread(isDaemon = true) {
            while (!socket.isClosed) {
                val client = try { socket.accept() } catch (e: Exception) { break }
                client.use {
                    val path = it.getInputStream().bufferedReader().readLine().orEmpty().split(" ").getOrElse(1) { "" }
                    it.getOutputStream().write((answers[path] ?: "HTTP/1.1 404 Not Found\r\nContent-Length: 0\r\n\r\n").toByteArray())
                }
            }
        }
        return socket
    }

    private fun response(status: String, body: String, extra: String = "") =
        "HTTP/1.1 $status\r\n${extra}Content-Length: ${body.length}\r\nConnection: close\r\n\r\n$body"

    @Test
    fun wrongAnswerRefused() {
        val http = serve(mapOf(
            "/good/healthz" to response("200 OK", "ok\n"),
            "/locked/healthz" to response("401 Unauthorized", "ok"),
            "/other/healthz" to response("200 OK", "nope"),
            "/moved/healthz" to response("302 Found", "", "Location: /good/healthz\r\n"),
        ))
        http.use {
            val base = "http://127.0.0.1:${it.localPort}"
            assertTrue(ServerChooser.httpHealthy("$base/good"))
            assertFalse("401", ServerChooser.httpHealthy("$base/locked"))
            assertFalse("another answer", ServerChooser.httpHealthy("$base/other"))
            assertFalse("a redirect is not followed", ServerChooser.httpHealthy("$base/moved"))
        }
    }

    @Test
    fun unreachableRefusedInTime() {
        val port = ServerSocket(0).use { it.localPort } // closed again: nothing listens
        val started = System.nanoTime()
        assertFalse(ServerChooser.httpHealthy("http://127.0.0.1:$port"))
        // An address that never answers (a LAN host away from home) gives up within the timeout.
        assertFalse(ServerChooser.httpHealthy("http://10.255.255.1:8095", timeoutMs = 300))
        assertTrue("gave up in time", (System.nanoTime() - started) / 1_000_000 < 2_000)
    }
}
