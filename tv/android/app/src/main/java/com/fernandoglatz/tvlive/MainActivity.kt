package com.fernandoglatz.tvlive

import android.annotation.SuppressLint
import android.app.Activity
import android.graphics.Bitmap
import android.graphics.Color
import android.os.Bundle
import android.view.KeyEvent
import android.view.SurfaceView
import android.view.View
import android.view.WindowManager
import android.webkit.WebChromeClient
import android.webkit.WebSettings
import android.webkit.WebView
import android.webkit.WebViewClient
import android.widget.FrameLayout
import org.json.JSONObject
import kotlin.concurrent.thread

/**
 * The whole app: a full-screen WebView running the TV shell (assets/www/index.html, the
 * same loader as the Samsung and LG builds). Before the page loads, the server address is
 * chosen (ServerChooser); the remote keys the WebView keeps to itself are sent to the page.
 */
class MainActivity : Activity() {
    private lateinit var web: WebView
    private lateinit var native: NativePlayer

    @SuppressLint("SetJavaScriptEnabled")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        web = WebView(this).apply {
            // Clear: the native player's video layer (under it) shows through the page.
            setBackgroundColor(Color.TRANSPARENT)
            isFocusable = true
            isFocusableInTouchMode = true
            settings.javaScriptEnabled = true
            settings.domStorageEnabled = true
            settings.mediaPlaybackRequiresUserGesture = false
            settings.mixedContentMode = WebSettings.MIXED_CONTENT_ALWAYS_ALLOW
            // The interface is a 1920×1080 canvas: fit it to the screen's pixels, not to the
            // density's CSS pixels; no page zoom, no system font scaling.
            settings.setSupportZoom(false)
            settings.textZoom = 100
            val screen = resources.displayMetrics
            setInitialScale(CanvasScale.percent(maxOf(screen.widthPixels, screen.heightPixels), minOf(screen.widthPixels, screen.heightPixels)))
            settings.allowFileAccess = true
            // The page is a local file calling the server, which sends no CORS headers (the
            // Tizen and webOS apps do the same from their local origin).
            @Suppress("DEPRECATION")
            settings.allowUniversalAccessFromFileURLs = true
            @Suppress("DEPRECATION")
            settings.allowFileAccessFromFileURLs = true
            webViewClient = WebViewClient()
            webChromeClient = object : WebChromeClient() {
                // Without it the WebView draws a grey play button over a loading <video>.
                override fun getDefaultVideoPoster(): Bitmap = Bitmap.createBitmap(1, 1, Bitmap.Config.ARGB_8888)
            }
        }
        // The native player's SurfaceView under the page: a hardware video layer, not a
        // texture the WebView redraws (4K through the WebView missed 84% of its frames).
        val video = SurfaceView(this)
        setContentView(FrameLayout(this).apply {
            setBackgroundColor(Color.BLACK)
            addView(video, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
            addView(web, FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT))
        })
        native = NativePlayer(this, video) { json ->
            web.evaluateJavascript("window.TvLiveNative && TvLiveNative.event(" + JSONObject.quote(json) + ")", null)
        }
        hideSystemBars()

        val servers = ServerChooser.parse(BuildConfig.TVLIVE_SERVERS)
        thread(name = "tvlive-server") {
            val server = ServerChooser.choose(servers) { ServerChooser.httpHealthy(it) }
            runOnUiThread {
                if (isFinishing) return@runOnUiThread
                web.addJavascriptInterface(Bridge(this, server, BuildConfig.VERSION_NAME, native), "TvLiveAndroid")
                web.loadUrl("file:///android_asset/www/index.html")
                web.requestFocus()
            }
        }
    }

    override fun dispatchKeyEvent(event: KeyEvent): Boolean {
        val code = RemoteKeys.pageCode(event.keyCode) ?: return super.dispatchKeyEvent(event)
        when (event.action) {
            KeyEvent.ACTION_DOWN -> web.evaluateJavascript(RemoteKeys.script(code, "keydown"), null)
            KeyEvent.ACTION_UP -> web.evaluateJavascript(RemoteKeys.script(code, "keyup"), null)
        }
        return true // Back never closes the app by itself: the page decides (platform exit)
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (hasFocus) hideSystemBars()
    }

    override fun onResume() {
        super.onResume()
        web.onResume()
    }

    override fun onPause() {
        native.onBackground()
        web.onPause()
        super.onPause()
    }

    override fun onDestroy() {
        native.release()
        web.destroy()
        super.onDestroy()
    }

    @Suppress("DEPRECATION")
    private fun hideSystemBars() {
        window.decorView.systemUiVisibility = View.SYSTEM_UI_FLAG_FULLSCREEN or
            View.SYSTEM_UI_FLAG_HIDE_NAVIGATION or View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY or
            View.SYSTEM_UI_FLAG_LAYOUT_STABLE or View.SYSTEM_UI_FLAG_LAYOUT_FULLSCREEN or
            View.SYSTEM_UI_FLAG_LAYOUT_HIDE_NAVIGATION
    }
}
