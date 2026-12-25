package com.visor.app

import android.animation.ObjectAnimator
import android.app.*
import android.content.*
import android.content.res.Configuration
import android.content.pm.ServiceInfo
import android.os.Build
import com.visor.app.data.DropInput
import android.graphics.Color
import android.graphics.PixelFormat
import android.graphics.drawable.GradientDrawable
import android.net.Uri
import android.provider.Settings
import android.view.*
import android.widget.*
import androidx.core.content.FileProvider
import com.visor.app.data.ClipboardSyncHelper
import com.visor.app.data.firstWebUrl
import com.visor.app.v2.engine.ConnectionPhase
import com.visor.app.v2.engine.VisorV2ViewModel.ShelfItem
import kotlinx.coroutines.*
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlin.math.abs
import kotlin.math.roundToInt

class EdgePortalService : Service() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val wm by lazy { getSystemService(WindowManager::class.java) }
    private val prefs by lazy { EdgePortal.prefs(this) }
    private val vm by lazy { EdgePortal.session(application) }
    private val root: FrameLayout by lazy {
        object : FrameLayout(this) {
            private var downX = 0f
            override fun onInterceptTouchEvent(event: MotionEvent): Boolean {
                if (event.actionMasked == MotionEvent.ACTION_DOWN) downX = event.rawX
                if (shelf && event.actionMasked == MotionEvent.ACTION_MOVE && event.rawX - downX > dp(24f)) {
                    this@EdgePortalService.x = downX
                    moving = false
                    return true
                }
                return super.onInterceptTouchEvent(event)
            }
        }
    }
    private val orange = Color.rgb(232, 93, 42)
    private val carbon = Color.argb(240, 14, 15, 18)
    private val params = WindowManager.LayoutParams(
        1, 1, WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY,
        WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE or WindowManager.LayoutParams.FLAG_NOT_TOUCH_MODAL or
            WindowManager.LayoutParams.FLAG_WATCH_OUTSIDE_TOUCH or WindowManager.LayoutParams.FLAG_SECURE,
        PixelFormat.TRANSLUCENT
    ).apply { gravity = Gravity.TOP or Gravity.RIGHT }
    private var live = false
    private var dragging = false
    private var shelf = false
    private var outbound = false
    private var mode = PortalMode.HIDDEN
    private var shelfJob: Job? = null
    private var glow: ObjectAnimator? = null
    private var position = .45f
    private val heightPx get() = resources.displayMetrics.heightPixels
    private fun dp(n: Float) = (resources.displayMetrics.density * n).roundToInt()
    private fun shape(color: Int, radius: Float = 18f) = GradientDrawable().apply {
        setColor(color)
        cornerRadius = dp(radius).toFloat()
    }
    private fun label(value: String, color: Int = Color.WHITE) = TextView(this).apply {
        text = value
        textSize = 13f
        maxLines = 1
        ellipsize = android.text.TextUtils.TruncateAt.END
        gravity = Gravity.CENTER
        setTextColor(color)
        setPadding(dp(5f), dp(6f), dp(5f), dp(6f))
    }
    private fun hint(value: String) = Toast.makeText(this, value, Toast.LENGTH_SHORT).show()
    override fun onBind(intent: Intent?) = null

    override fun onCreate() {
        super.onCreate()
        val manager = getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(NotificationChannel("portal", "侧边传送门", NotificationManager.IMPORTANCE_LOW)
            .apply { setSound(null, null); enableVibration(false); setShowBadge(false) })
        val push = PendingIntent.getActivity(this, 0, Intent(this, TileDropActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        val stop = PendingIntent.getService(this, 1, Intent(this, javaClass).setAction("close"), PendingIntent.FLAG_IMMUTABLE)
        val notice = Notification.Builder(this, "portal").setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle("灵镜 · 侧边传送门").setOngoing(true).setOnlyAlertOnce(true)
            .addAction(Notification.Action.Builder(null, "推剪贴板上 Mac", push).build())
            .addAction(Notification.Action.Builder(null, "关闭传送门", stop).build()).build()
        val started = runCatching {
            if (Build.VERSION.SDK_INT >= 34) {
                startForeground(290, notice, ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
            } else startForeground(290, notice)
        }.isSuccess
        if (!started || !Settings.canDrawOverlays(this)) {
            disable()
            return
        }
        EdgePortal.service = true
        vm.keepPortalConnected()
        position = prefs.getFloat("portal_y", .45f)
        root.setOnDragListener { _, event -> handleDrag(event) }
        root.setOnTouchListener { _, event -> touch(event) }
        scope.launch {
            combine(EdgePortal.foreground, vm.state) { foreground, state ->
                foreground && state.phase == ConnectionPhase.LIVE
            }.distinctUntilChanged().collect { live = it; render() }
        }
        scope.launch {
            EdgePortal.pulse.collect { if (it > 0 && mode == PortalMode.BAR) flash() }
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == "close" || !Settings.canDrawOverlays(this)) disable()
        return START_STICKY
    }

    private fun disable() {
        prefs.edit().putBoolean("portal", false).apply()
        stopSelf()
    }

    override fun onTimeout(startId: Int, fgsType: Int) {
        stopSelf()
    }

    override fun onDestroy() {
        root.removeCallbacks(hold)
        scope.cancel()
        glow?.cancel()
        runCatching { wm.removeViewImmediate(root) }
        EdgePortal.service = false
        EdgePortal.release()
        super.onDestroy()
    }

    override fun onConfigurationChanged(newConfig: Configuration) {
        super.onConfigurationChanged(newConfig)
        render()
    }

    private fun render() {
        focusJob?.cancel()
        if (!Settings.canDrawOverlays(this)) return disable()
        mode = portalMode(resources.configuration.orientation == Configuration.ORIENTATION_LANDSCAPE, live, dragging, shelf)
        shelfJob?.cancel()
        glow?.cancel()
        root.removeAllViews()
        root.background = null
        when (mode) {
            PortalMode.HIDDEN -> {
                dragging = false
                shelf = false
                root.visibility = View.GONE
                return
            }
            PortalMode.BAR -> {
                params.width = dp(16f)
                params.height = dp(62f)
                val strip = FrameLayout(this).apply { background = shape(Color.argb(152, 14, 15, 18)) }
                val line = View(this).apply { background = shape(orange) }
                strip.addView(line, FrameLayout.LayoutParams(dp(1.5f), dp(46f), Gravity.CENTER))
                root.addView(strip, FrameLayout.LayoutParams(dp(3.5f), dp(62f), Gravity.RIGHT))
                glow = ObjectAnimator.ofFloat(line, View.ALPHA, .28f, .78f).apply {
                    duration = 1700
                    repeatMode = ObjectAnimator.REVERSE
                    repeatCount = ObjectAnimator.INFINITE
                    start()
                }
            }
            PortalMode.DROP -> {
                params.width = dp(128f)
                params.height = dp(84f)
                root.background = shape(carbon)
                root.addView(label("⚡ 松手投送到 Mac", orange))
                root.pivotX = params.width.toFloat()
                root.scaleX = .15f
                root.animate().scaleX(1f).setDuration(150).start()
            }
            PortalMode.SHELF -> {
                params.width = minOf(dp(236f), resources.displayMetrics.widthPixels * 4 / 5)
                params.height = WindowManager.LayoutParams.WRAP_CONTENT
                root.background = shape(carbon)
                showShelf()
            }
        }
        if (mode != PortalMode.DROP) { root.animate().cancel(); root.scaleX = 1f }
        root.visibility = View.VISIBLE
        place()
        runCatching {
            if (android.os.Build.VERSION.SDK_INT >= 29) {
                root.systemGestureExclusionRects = if (mode == PortalMode.BAR)
                    listOf(android.graphics.Rect(0, 0, params.width, params.height)) else emptyList()
            }
            if (root.isAttachedToWindow) wm.updateViewLayout(root, params) else wm.addView(root, params)
        }.onFailure { disable() }
    }

    private fun place() {
        val height = if (shelf) dp(320f) else params.height
        params.y = (position * heightPx).roundToInt().coerceIn(0, (heightPx - height - dp(40f)).coerceAtLeast(0))
    }

    private fun flash() {
        val strip = root.getChildAt(0) ?: return
        strip.background = shape(orange)
        strip.postDelayed({ strip.background = shape(Color.argb(152, 14, 15, 18)) }, 360)
    }
    private var x = 0f
    private var y = 0f
    private var start = 0f
    private var moving = false
    private val hold = Runnable {
        moving = true
        root.performHapticFeedback(HapticFeedbackConstants.LONG_PRESS)
    }
    private fun touch(event: MotionEvent): Boolean {
        when (event.actionMasked) {
            MotionEvent.ACTION_OUTSIDE -> if (shelf) { shelf = false; render() }
            MotionEvent.ACTION_DOWN -> {
                x = event.rawX
                y = event.rawY
                start = position
                moving = false
                if (!shelf) root.postDelayed(hold, ViewConfiguration.getLongPressTimeout().toLong())
            }
            MotionEvent.ACTION_MOVE -> {
                if (abs(event.rawX - x) > dp(8f)) root.removeCallbacks(hold)
                if (moving) {
                    position = (start + (event.rawY - y) / heightPx).coerceIn(.03f, .90f)
                    place()
                    runCatching { wm.updateViewLayout(root, params) }
                }
            }
            MotionEvent.ACTION_CANCEL -> root.removeCallbacks(hold)
            MotionEvent.ACTION_UP -> {
                root.removeCallbacks(hold)
                when {
                    moving -> prefs.edit().putFloat("portal_y", position).apply()
                    shelf && event.rawX - x > dp(24f) -> { shelf = false; render() }
                    !shelf && x - event.rawX > dp(20f) -> { shelf = true; render() }
                    !shelf && abs(event.rawY - y) < dp(10f) -> {
                        flash()
                        root.performHapticFeedback(HapticFeedbackConstants.VIRTUAL_KEY)
                        pushClipboard()
                    }
                }
            }
        }
        return true
    }

    private var focusJob: Job? = null

    private fun pushClipboard() {
        if (focusJob?.isActive == true) return
        focusJob = scope.launch {
            val flag = WindowManager.LayoutParams.FLAG_NOT_FOCUSABLE
            var focused = false
            val app = applicationContext
            val snapshot = try {
                withTimeoutOrNull(220L) {
                    root.isFocusableInTouchMode = true
                    params.flags = params.flags and flag.inv()
                    wm.updateViewLayout(root, params)
                    root.requestFocus()
                    focused = withTimeoutOrNull(180L) {
                        while (!root.hasWindowFocus()) delay(8)
                        true
                    } == true
                    if (!focused || mode != PortalMode.BAR) return@withTimeoutOrNull null
                    // Keep only the binder read inside the focus window, never decoding or uploading.
                    val read = DropQueue.scope.async {
                        app.getSystemService(ClipboardManager::class.java).primaryClip
                    }
                    try { read.await() } finally { read.cancel() }
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                null
            } finally {
                params.flags = params.flags or flag
                root.clearFocus()
                root.isFocusableInTouchMode = false
                root.isFocusable = false
                if (root.isAttachedToWindow && runCatching { wm.updateViewLayout(root, params) }.isFailure) {
                    runCatching { wm.removeViewImmediate(root) }
                    disable()
                }
            }
            if (mode != PortalMode.BAR || !root.isAttachedToWindow) return@launch
            if (!focused) {
                runCatching { startActivity(Intent(app, TileDropActivity::class.java)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }.onFailure { hint("请使用通知投送") }
            } else if (snapshot == null) {
                hint("未能读取剪贴板")
            } else {
                DropQueue.scope.launch {
                    val result = runCatching {
                        DropQueue.deliver(app, DropInput(null, emptyList()), tile = true, snapshot = snapshot) {}
                    }.getOrDefault("未能投送，请检查剪贴板或连接")
                    withContext(Dispatchers.Main) { Toast.makeText(app, result, Toast.LENGTH_SHORT).show() }
                }
            }
        }
    }

    private fun handleDrag(e: DragEvent): Boolean {
        if (outbound || mode == PortalMode.HIDDEN) return false
        when (e.action) {
            DragEvent.ACTION_DRAG_STARTED -> { dragging = true; shelf = false; render() }
            DragEvent.ACTION_DROP -> {
                val clip = e.clipData ?: return false
                val items = (0 until clip.itemCount).map(clip::getItemAt)
                val input = portalDrop(items.mapNotNull { it.text?.toString() }, items.mapNotNull { it.uri?.toString() })
                    ?: return false
                val grant = runCatching { EdgePortal.activity.get()?.requestDragAndDropPermissions(e) }.getOrNull()
                DropQueue.scope.launch {
                    var pendingGrant = grant
                    fun releaseGrant() {
                        runCatching { pendingGrant?.release() }
                        pendingGrant = null
                    }
                    val result = try {
                        DropQueue.deliver(applicationContext, input, false) { releaseGrant() }
                    } catch (_: Exception) { "投送失败，请使用系统分享" }
                    finally { releaseGrant() }
                    withContext(Dispatchers.Main) { hint(result) }
                }
            }
            DragEvent.ACTION_DRAG_ENDED -> { dragging = false; render() }
        }
        return true
    }

    private fun showShelf() {
        val list = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(8f), dp(6f), dp(8f), dp(6f))
        }
        val title = label("最近来自 Mac · 加载中", orange)
        title.setOnTouchListener { _, event -> touch(event) }
        list.addView(title)
        val scroll = object : ScrollView(this) {
            override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
                val limit = minOf(dp(320f), heightPx * 4 / 5)
                super.onMeasure(widthMeasureSpec, MeasureSpec.makeMeasureSpec(limit, MeasureSpec.AT_MOST))
            }
        }
        scroll.addView(list)
        root.addView(scroll)
        shelfJob = scope.launch {
            val items = runCatching { vm.shelfItems() }.getOrElse { title.text = "加载失败，请重试"; return@launch }
            ensureActive()
            title.text = if (items.isEmpty()) "暂无来自 Mac 的内容" else "最近来自 Mac · 向右滑关闭"
            items.forEach { item -> addRow(list, item) }
        }
    }

    private fun CoroutineScope.addRow(list: LinearLayout, item: ShelfItem) {
        val row = LinearLayout(this@EdgePortalService).apply { gravity = Gravity.CENTER_VERTICAL }
        val name = label(item.label)
        row.addView(name, LinearLayout.LayoutParams(0, dp(54f), 1f))
        list.addView(row)
        val copy = label("复制", orange)
        row.addView(copy)
        if (item.text != null) {
            val url = firstWebUrl(item.text)
            name.setOnClickListener {
                if (url == null) copy.performClick()
                else runCatching { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(url))
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }.onSuccess { shelf = false; render() }
            }
            copy.setOnClickListener {
                if (ClipboardSyncHelper.writeTextToPhoneClipboard(applicationContext, item.text)) hint("已复制")
            }
            return
        }
        val save = label(if (item.file == null || item.file.mimeType.startsWith("image/")) "存相册" else "保存", orange)
        row.addView(save)
        val file = async(start = CoroutineStart.LAZY) { runCatching { vm.shelfFile(item) } }
        if (item.file == null || item.file.sizeBytes in 1..(5L * 1024 * 1024)) file.start()
        fun ready(action: (java.io.File, ClipData) -> Unit) {
            launch {
                val local = file.await().getOrNull() ?: return@launch hint("文件暂不可用")
                runCatching {
                    val uri = FileProvider.getUriForFile(applicationContext, "$packageName.fileprovider", local)
                    action(local, ClipData.newUri(contentResolver, item.label, uri))
                }.onFailure { hint("文件暂不可用") }
            }
        }
        copy.setOnClickListener {
            ready { _, clip -> runCatching { getSystemService(ClipboardManager::class.java).setPrimaryClip(clip) }
                .onSuccess { hint("已复制") }.onFailure { hint("复制失败") } }
        }
        save.setOnClickListener {
            ready { local, _ -> launch {
                runCatching { vm.saveShelf(item, local) }.onSuccess { hint("已保存") }.onFailure { hint("保存失败") }
            } }
        }
        name.setOnLongClickListener {
            ready { _, clip ->
                outbound = true
                val started = runCatching { name.startDragAndDrop(clip, View.DragShadowBuilder(name), null,
                    View.DRAG_FLAG_GLOBAL or View.DRAG_FLAG_GLOBAL_URI_READ) }.getOrDefault(false)
                if (started) { shelf = false; render() } else hint("已缓存，请再次长按拖动")
                root.postDelayed({ outbound = false }, 500)
            }
            true
        }
    }
}
