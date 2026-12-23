package com.fernandoglatz.tvlive

import android.app.Activity
import android.webkit.JavascriptInterface

/** What the page reads from the app, as window.TvLiveAndroid (platform.js, src/config.js). */
class Bridge(private val activity: Activity, private val server: String, private val version: String) {
    @JavascriptInterface
    fun server(): String = server

    @JavascriptInterface
    fun version(): String = version

    @JavascriptInterface
    fun device(): String = DeviceInfo.json(activity)

    @JavascriptInterface
    fun exit() {
        activity.runOnUiThread { activity.finish() }
    }
}
