package com.visor.app.data

import android.content.Context
import com.google.gson.Gson

class PrefsStore(context: Context) {
    private val prefs = context.getSharedPreferences("visor_prefs", Context.MODE_PRIVATE)
    private val gson = Gson()

    var serverUrl: String
        get() = prefs.getString(KEY_SERVER_URL, DEFAULT_SERVER_URL) ?: DEFAULT_SERVER_URL
        set(value) {
            prefs.edit().putString(KEY_SERVER_URL, value.trim().trimEnd('/')).apply()
        }

    var apiKey: String
        get() = prefs.getString(KEY_API_KEY, "") ?: ""
        set(value) {
            prefs.edit().putString(KEY_API_KEY, value.trim()).apply()
        }

    var socks5Proxy: String
        get() = prefs.getString(KEY_SOCKS5_PROXY, "") ?: ""
        set(value) {
            prefs.edit().putString(KEY_SOCKS5_PROXY, value.trim()).apply()
        }

    var shakeToReport: Boolean
        get() = prefs.getBoolean(KEY_SHAKE_REPORT, true)
        set(value) {
            prefs.edit().putBoolean(KEY_SHAKE_REPORT, value).apply()
        }

    var clipboardAutoSync: Boolean
        get() = prefs.getBoolean(KEY_CLIPBOARD_AUTO_SYNC, true)
        set(value) {
            prefs.edit().putBoolean(KEY_CLIPBOARD_AUTO_SYNC, value).apply()
        }

    var dispatchGroupBy: String
        get() = prefs.getString(KEY_DISPATCH_GROUP_BY, "status") ?: "status"
        set(value) {
            prefs.edit().putString(KEY_DISPATCH_GROUP_BY, value).apply()
        }

    var dispatchSortBy: String
        get() = prefs.getString(KEY_DISPATCH_SORT_BY, "default") ?: "default"
        set(value) {
            prefs.edit().putString(KEY_DISPATCH_SORT_BY, value).apply()
        }

    // "auto" (follow phone sensor) | "portrait" (one-hand split workspace) | "landscape" (UU fullscreen)
    var remoteOrientationMode: String
        get() = prefs.getString(KEY_REMOTE_ORIENTATION, "auto") ?: "auto"
        set(value) {
            prefs.edit().putString(KEY_REMOTE_ORIENTATION, value).apply()
        }

    var remoteGestureConfig: RemoteGestureConfig
        get() {
            val raw = prefs.getString(KEY_REMOTE_GESTURES, null) ?: return RemoteGestureConfig()
            return runCatching { gson.fromJson(raw, RemoteGestureConfig::class.java) ?: RemoteGestureConfig() }
                .getOrDefault(RemoteGestureConfig())
        }
        set(value) {
            prefs.edit().putString(KEY_REMOTE_GESTURES, gson.toJson(value)).apply()
        }

    var pinnedTodoIds: List<String>
        get() {
            val raw = prefs.getString(KEY_PINNED_TODOS, null) ?: return emptyList()
            return runCatching {
                gson.fromJson(raw, Array<String>::class.java)?.toList().orEmpty()
            }.getOrDefault(emptyList())
        }
        set(value) {
            prefs.edit().putString(KEY_PINNED_TODOS, gson.toJson(value.distinct())).apply()
        }

    companion object {
        private const val KEY_SERVER_URL = "server_url"
        private const val KEY_API_KEY = "api_key"
        private const val KEY_SOCKS5_PROXY = "socks5_proxy"
        private const val KEY_SHAKE_REPORT = "shake_to_report"
        private const val KEY_CLIPBOARD_AUTO_SYNC = "clipboard_auto_sync"
        private const val KEY_DISPATCH_GROUP_BY = "dispatch_group_by"
        private const val KEY_DISPATCH_SORT_BY = "dispatch_sort_by"
        private const val KEY_REMOTE_ORIENTATION = "remote_orientation_mode"
        private const val KEY_REMOTE_GESTURES = "remote_gesture_config_v1"
        private const val KEY_PINNED_TODOS = "pinned_todo_ids_v1"
        val DEFAULT_SERVER_URL = com.visor.app.BuildConfig.DEFAULT_SERVER_URL
    }
}
