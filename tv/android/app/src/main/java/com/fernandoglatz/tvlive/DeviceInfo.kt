package com.fernandoglatz.tvlive

import android.content.Context
import android.net.ConnectivityManager
import android.os.Build
import android.view.WindowManager
import org.json.JSONObject
import java.net.Inet4Address
import java.net.NetworkInterface
import java.util.Locale

/** What the TV tells the server about itself (the TVs page's details dialog). */
object DeviceInfo {
    fun json(context: Context): String {
        val d = JSONObject()
        fun put(key: String, value: String?) {
            if (!value.isNullOrBlank()) d.put(key, value)
        }
        val amazon = Build.MANUFACTURER.equals("Amazon", ignoreCase = true)
        put("model", listOf(Build.MANUFACTURER.replaceFirstChar { it.titlecase(Locale.ROOT) }, Build.MODEL).joinToString(" ").trim())
        put("firmware", Build.DISPLAY)
        put("platform", if (amazon) "Fire OS (Android ${Build.VERSION.RELEASE})" else "Android ${Build.VERSION.RELEASE}")
        put("panel", panel(context))
        put("network", network(context))
        put("ip", ipv4())
        put("language", Locale.getDefault().toLanguageTag())
        return d.toString()
    }

    private fun panel(context: Context): String? = try {
        @Suppress("DEPRECATION")
        val display = (context.getSystemService(Context.WINDOW_SERVICE) as WindowManager).defaultDisplay
        val width = if (Build.VERSION.SDK_INT >= 23) {
            display.supportedModes.maxOf { maxOf(it.physicalWidth, it.physicalHeight) }
        } else {
            val size = android.graphics.Point()
            display.getRealSize(size)
            maxOf(size.x, size.y)
        }
        if (width >= 3840) "4K" else if (width >= 1920) "Full HD" else "HD"
    } catch (e: Exception) {
        null
    }

    @Suppress("DEPRECATION")
    private fun network(context: Context): String? = try {
        val cm = context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
        when (cm.activeNetworkInfo?.type) {
            ConnectivityManager.TYPE_ETHERNET -> "Ethernet"
            ConnectivityManager.TYPE_WIFI -> "Wi-Fi"
            null -> null
            else -> cm.activeNetworkInfo?.typeName
        }
    } catch (e: Exception) {
        null
    }

    private fun ipv4(): String? = try {
        NetworkInterface.getNetworkInterfaces().toList()
            .filter { it.isUp && !it.isLoopback && !it.isVirtual }
            .flatMap { it.inetAddresses.toList() }
            .firstOrNull { it is Inet4Address && !it.isLoopbackAddress }?.hostAddress
    } catch (e: Exception) {
        null
    }
}
