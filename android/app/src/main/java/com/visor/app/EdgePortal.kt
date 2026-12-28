package com.visor.app

import android.app.Application
import android.content.Context
import android.content.Intent
import android.provider.Settings
import android.view.WindowManager
import androidx.lifecycle.ViewModelProvider
import androidx.lifecycle.ViewModelStore
import androidx.lifecycle.ViewModelStoreOwner
import com.visor.app.data.DropInput
import com.visor.app.data.parseDrop
import com.visor.app.v2.engine.VisorV2ViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import java.lang.ref.WeakReference

internal enum class PortalMode { HIDDEN, BAR, DROP, SHELF, TOAST }

/**
 * Overlay window flags for EdgePortalService.
 * Strictly NEVER sets the secure-surface overlay flag so system-wide
 * screenshots remain functional across all apps while the portal is active.
 */
internal fun portalOverlayFlags(focusable: Boolean = false): Int {
    val flags = WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL or
        WindowManager.LayoutParams.FLAG_WATCH_OUTSIDE_TOUCH
    // Temporary clipboard focus must never make the overlay the IME target.
    return flags or if (focusable) WindowManager.LayoutParams.FLAG_ALT_FOCUSABLE_IM
        else WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE
}

internal fun portalMode(landscape: Boolean, foregroundLive: Boolean, dragging: Boolean, shelf: Boolean, toast: Boolean = false) = when {
    landscape || foregroundLive -> PortalMode.HIDDEN
    dragging -> PortalMode.DROP
    shelf -> PortalMode.SHELF
    toast -> PortalMode.TOAST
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
