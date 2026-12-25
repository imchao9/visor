package com.visor.app.data

import android.content.Context
import android.os.Build
import com.google.gson.Gson
import java.io.File
import java.io.PrintWriter
import java.io.StringWriter
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale

data class DiagEvent(
    val ts_ms: Long,
    val ts: String,
    val cat: String,
    val msg: String,
    val fields: Map<String, Any?>? = null
)

data class PendingCrashRecord(
    val crashed_at: Long = 0L,
    val app_version: String = "",
    val device: String = "",
    val thread: String = "",
    val stacktrace: String = "",
    val events: List<DiagEvent> = emptyList()
)

/**
 * Lightweight zero-overhead in-memory client blackbox (300-event ring buffer) + global crash interceptor.
 * Never records secrets, API keys, or raw typed text contents.
 */
object DiagLogger {
    private const val MAX_EVENTS = 300
    private const val CRASH_FILE = "visor_last_crash.json"

    private val lock = Any()
    private val buffer = ArrayDeque<DiagEvent>(MAX_EVENTS + 4)
    private val gson = Gson()
    private val fmt = SimpleDateFormat("HH:mm:ss.SSS", Locale.US)

    @Volatile
    private var crashHandlerInstalled = false

    fun deviceSummary(): String =
        "${Build.MANUFACTURER} ${Build.MODEL} / Android ${Build.VERSION.RELEASE} (SDK ${Build.VERSION.SDK_INT})"

    fun log(cat: String, msg: String, fields: Map<String, Any?>? = null) {
        val now = System.currentTimeMillis()
        synchronized(lock) {
            val tsStr = fmt.format(Date(now))
            if (buffer.size >= MAX_EVENTS) {
                buffer.removeFirst()
            }
            buffer.addLast(DiagEvent(ts_ms = now, ts = tsStr, cat = cat, msg = msg, fields = fields))
        }
    }

    fun snapshot(): List<DiagEvent> = synchronized(lock) { buffer.toList() }

    fun count(): Int = synchronized(lock) { buffer.size }

    fun installCrashHandler(context: Context, appVersion: String) {
        if (crashHandlerInstalled) return
        crashHandlerInstalled = true
        val appCtx = context.applicationContext
        val prev = Thread.getDefaultUncaughtExceptionHandler()
        Thread.setDefaultUncaughtExceptionHandler { thread, throwable ->
            runCatching {
                val sw = StringWriter()
                throwable.printStackTrace(PrintWriter(sw))
                val rec = PendingCrashRecord(
                    crashed_at = System.currentTimeMillis(),
                    app_version = appVersion,
                    device = deviceSummary(),
                    thread = thread.name,
                    stacktrace = sw.toString().take(8000),
                    events = snapshot().takeLast(120)
                )
                File(appCtx.filesDir, CRASH_FILE).writeText(gson.toJson(rec), Charsets.UTF_8)
            }
            prev?.uncaughtException(thread, throwable)
        }
    }

    fun readPendingCrash(context: Context): PendingCrashRecord? {
        val f = File(context.applicationContext.filesDir, CRASH_FILE)
        if (!f.exists()) return null
        return runCatching {
            gson.fromJson(f.readText(Charsets.UTF_8), PendingCrashRecord::class.java)
        }.getOrNull()
    }

    fun clearPendingCrash(context: Context) {
        runCatching { File(context.applicationContext.filesDir, CRASH_FILE).delete() }
    }
}
