package com.visor.app

import android.app.Application
import android.content.Context
import android.content.Intent
import android.provider.Settings
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.ViewModelStore
import androidx.lifecycle.ViewModelStoreOwner
import com.visor.app.data.DropInput
import com.visor.app.data.parseDrop
import com.visor.app.v2.engine.VisorV2ViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import java.lang.ref.WeakReference

internal enum class PortalMode { HIDDEN, BAR, DROP, SHELF }

internal fun portalOverlayFlags(): Int =
    android.view.WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or
        android.view.WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL or
        android.view.WindowManager.LayoutParams.FLAG_WATCH_OUTSIDE_TOUCH

internal fun portalMode(landscape: Boolean, live: Boolean, dragging: Boolean, shelf: Boolean) = when {
    landscape || live -> PortalMode.HIDDEN
    dragging -> PortalMode.DROP
    shelf -> PortalMode.SHELF
    else -> PortalMode.BAR
}

internal fun portalDrop(text: List<String>, uris: List<String>): DropInput? =
    parseDrop("android.intent.action.SEND_MULTIPLE", text.joinToString("\n"), null, uris)
        .takeIf { it.streams.isNotEmpty() || !it.text.isNullOrBlank() }

// The Activity and optional foreground service share one event socket and one observer.
internal object EdgePortal : ViewModelStoreOwner {
    override val viewModelStore = ViewModelStore()
    var activity = WeakReference<MainActivity>(null)
    var service = false
    val foreground = MutableStateFlow(false)
    val pulse = MutableStateFlow(0L)
    fun session(app: Application) =
        ViewModelProvider(this, ViewModelProvider.AndroidViewModelFactory.getInstance(app))[VisorV2ViewModel::class.java]

    fun release() {
        if (!service && activity.get() == null) viewModelStore.clear()
    }

    fun prefs(c: Context) = c.getSharedPreferences("visor_v2_ui", Context.MODE_PRIVATE)
    fun set(c: Context, enabled: Boolean): Boolean {
        val start = enabled && Settings.canDrawOverlays(c)
        val intent = Intent(c, EdgePortalService::class.java)
        val active = start && runCatching { c.startForegroundService(intent) != null }.getOrDefault(false)
        prefs(c).edit().putBoolean("portal", active).apply()
        if (!active) c.stopService(intent)
        return active
    }
}
