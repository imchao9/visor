package com.visor.app

import android.app.Activity
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.service.quicksettings.TileService
import android.view.Gravity
import android.view.HapticFeedbackConstants
import android.view.WindowManager
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast
import androidx.core.content.IntentCompat
import com.visor.app.data.*
import kotlinx.coroutines.*
import java.io.File
import java.util.UUID

internal object DropQueue {
    val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    suspend fun deliver(app: Context, input: DropInput, tile: Boolean, prepared: LocalClipboardContent? = null, onReady: (Boolean) -> Unit): String {
        val prefs = PrefsStore(app)
        val api = VisorApi(prefs.serverUrl, prefs.apiKey, prefs.socks5Proxy)
        val selected = app.getSharedPreferences("visor_v2_ui", Context.MODE_PRIVATE).getString("drop_node", null)
        val files = input.streams.map(Uri::parse)
        val content = when {
            tile -> prepared ?: ClipboardSyncHelper.readPhoneClipboard(app)
            files.size == 1 -> {
                val uri = files.single()
                val mime = app.contentResolver.getType(uri).orEmpty()
                if (mime.startsWith("image/") && app.contentResolver.openAssetFileDescriptor(uri, "r")
                        ?.use { it.length in 1L..ClipboardSyncHelper.MAX_IMAGE_BYTES.toLong() } == true)
                    ClipboardSyncHelper.decodeAndCompressImageUri(app, uri, mime) else null
            }
            files.isNotEmpty() -> null
            else -> input.text?.takeIf { it.isNotBlank() }?.let {
                val bytes = it.toByteArray()
                require(bytes.size <= ClipboardSyncHelper.MAX_TEXT_BYTES)
                LocalClipboardContent.Text(it, ClipboardSyncHelper.sha256Hex(bytes))
            }
        }
        if (content != null) {
            onReady(true)
            val id = resolveDropNode(api.listNodes().getOrThrow(), selected).id
            val request = content.request(id, false, false, open = !tile)
            api.pushClipboard(request).getOrThrow()
            ClipboardSyncHelper.markPushed(content.sha256)
            return when {
                tile -> "✓ 已送上 Mac"
                request.openUrl != null -> "⚡ 已请求 Mac 打开网页"
                else -> "⚡ 已投送到 Mac"
            }
        }
        require(files.isNotEmpty())
        val repo = TransferRepository(app, api.rawOkHttpClient())
        val batch = File(app.cacheDir, "attachments/drop-${UUID.randomUUID()}")
        try {
            val staged = files.mapIndexed { index, uri -> repo.stageDrop(uri, File(batch, index.toString())) }
            onReady(false)
            val node = resolveDropNode(api.listNodes().getOrThrow(), selected)
            var failed = 0
            for (uri in staged) {
                if (repo.uploadUriToMac(uri, node, api.currentBaseUrl(), api.currentApiKey(), staged.size).isFailure) failed++
            }
            check(failed == 0)
            return "⚡ 已投送到 Mac"
        } finally {
            batch.deleteRecursively()
        }
    }
}

open class InstantDropActivity : Activity() {
    private var started = false
    private lateinit var label: TextView
    private fun dp(n: Int) = (resources.displayMetrics.density * n).toInt()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (savedInstanceState != null) { finish(); return }
        window.clearFlags(WindowManager.LayoutParams.FLAG_DIM_BEHIND)
        window.addFlags(WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL)
        window.setGravity(Gravity.BOTTOM or Gravity.CENTER_HORIZONTAL)
        window.attributes = window.attributes.apply { y = dp(32) }
        val pill = LinearLayout(this).apply {
            gravity = Gravity.CENTER
            background = GradientDrawable().apply { setColor(Color.rgb(14, 15, 18)); cornerRadius = dp(28).toFloat() }
            setPadding(dp(18), 0, dp(18), 0)
        }
        pill.addView(TextView(this).apply {
            text = "●  "
            setTextColor(Color.rgb(232, 93, 42))
            animate().alpha(.3f).setDuration(180).withEndAction { animate().alpha(1f).start() }.start()
        })
        label = TextView(this).apply { text = "正在投送到 Mac"; setTextColor(Color.WHITE); maxLines = 2 }
        pill.addView(label)
        setContentView(pill)
        window.setLayout(WindowManager.LayoutParams.WRAP_CONTENT, dp(54))
        if (this !is TileDropActivity) dispatch()
    }

    override fun onWindowFocusChanged(focus: Boolean) {
        super.onWindowFocusChanged(focus)
        if (focus && this is TileDropActivity && !isFinishing) dispatch()
    }

    private fun dispatch() {
        if (started) return
        started = true
        val tile = this is TileDropActivity
        val input = runCatching {
            val uris = when (intent.action) {
                Intent.ACTION_SEND_MULTIPLE -> IntentCompat.getParcelableArrayListExtra(intent, Intent.EXTRA_STREAM, Uri::class.java).orEmpty()
                Intent.ACTION_SEND -> listOfNotNull(IntentCompat.getParcelableExtra(intent, Intent.EXTRA_STREAM, Uri::class.java))
                else -> emptyList()
            }.ifEmpty { intent.clipData?.let { clips -> (0 until clips.itemCount).mapNotNull { clips.getItemAt(it).uri } }.orEmpty() }
            parseDrop(intent.action, intent.getCharSequenceExtra(Intent.EXTRA_TEXT)?.toString(),
                intent.getCharSequenceExtra(Intent.EXTRA_PROCESS_TEXT)?.toString(), uris.map { it.toString() })
        }.getOrElse { finish(); return }
        val app = applicationContext
        val owner = java.lang.ref.WeakReference(this)
        val files = input.streams.map(Uri::parse)
        // Only forward explicitly granted content, never our own private FileProvider.
        if (files.any { it.authority == "$packageName.fileprovider" ||
                checkUriPermission(it, android.os.Process.myPid(), android.os.Process.myUid(),
                    Intent.FLAG_GRANT_READ_URI_PERMISSION) != android.content.pm.PackageManager.PERMISSION_GRANTED }) {
            label.text = "无法读取分享文件"
            label.postDelayed({ finish() }, 600)
            return
        }
        if (files.isNotEmpty()) label.text = "⚡ 正在后台发往 Mac (${files.size} 个文件)"
        label.performHapticFeedback(HapticFeedbackConstants.VIRTUAL_KEY)
        val startedAt = android.os.SystemClock.uptimeMillis()
        val ready = CompletableDeferred<Boolean>()
        if (files.isEmpty()) ready.complete(true)
        DropQueue.scope.launch(Dispatchers.Main) {
            val duration = if (ready.await()) 450L else 600L
            delay((startedAt + duration - android.os.SystemClock.uptimeMillis()).coerceAtLeast(0))
            owner.get()?.takeUnless { it.isFinishing || it.isDestroyed }?.finish()
        }
        DropQueue.scope.launch {
            val result = runCatching { DropQueue.deliver(app, input, tile) { ready.complete(it) } }
            ready.complete(false) // A failed read must also dismiss the capsule.
            withContext(Dispatchers.Main) {
                val msg = result.getOrElse {
                    if (it.message == "暂无在线 Mac") "暂无在线 Mac" else "投送失败，请检查内容和 Mac 连接"
                }
                val activity = owner.get()
                if (activity != null && !activity.isFinishing && !activity.isDestroyed) activity.label.text = msg
                else if (result.isFailure || tile) Toast.makeText(app, msg, Toast.LENGTH_SHORT).show()
            }
        }
    }
}

// The exported share target can never be used to trigger a clipboard read.
class TileDropActivity : InstantDropActivity()

class InstantClipTileService : TileService() {
    override fun onClick() {
        super.onClick()
        unlockAndRun {
            val i = Intent(this, TileDropActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            if (Build.VERSION.SDK_INT >= 34) startActivityAndCollapse(PendingIntent.getActivity(this, 0, i, PendingIntent.FLAG_IMMUTABLE))
            else @Suppress("DEPRECATION") startActivityAndCollapse(i)
        }
    }
}
