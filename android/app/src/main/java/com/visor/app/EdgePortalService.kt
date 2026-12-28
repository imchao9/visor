package com.visor.app

import android.animation.ObjectAnimator
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Intent
import android.content.pm.ServiceInfo
import android.content.res.Configuration
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Path
import android.graphics.Color
import android.graphics.PixelFormat
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.net.Uri
import android.os.Build
import android.provider.Settings
import android.text.TextUtils
import android.view.DragEvent
import android.view.Gravity
import android.view.HapticFeedbackConstants
import android.view.MotionEvent
import android.view.View
import android.view.ViewConfiguration
import android.view.ViewGroup
import android.view.WindowManager
import android.view.animation.DecelerateInterpolator
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import androidx.core.content.FileProvider
import androidx.core.view.descendants
import com.visor.app.data.ClipboardSyncHelper
import com.visor.app.data.DropInput
import com.visor.app.data.PORTAL_RECENT_PHOTO_WINDOW_SEC
import com.visor.app.data.RecentMediaItem
import com.visor.app.data.hasImageReadPermission
import com.visor.app.data.isPortalQuickPhotoEligible
import com.visor.app.data.loadMediaThumbnail
import com.visor.app.data.queryRecentImages
import com.visor.app.v2.engine.ConnectionPhase
import com.visor.app.data.LocalClipboardContent
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import kotlinx.coroutines.yield
import kotlin.math.abs
import kotlin.math.roundToInt

class EdgePortalService : Service() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val wm by lazy { getSystemService(WindowManager::class.java) }
    private val prefs by lazy { EdgePortal.prefs(this) }
    private val vm by lazy { EdgePortal.session(application) }
    private val root: FrameLayout by lazy {
        object : FrameLayout(this) {
            override fun dispatchTouchEvent(event: MotionEvent): Boolean {
                when (event.actionMasked) {
                    MotionEvent.ACTION_DOWN -> {
                        touching = true
                        this@EdgePortalService.x = event.rawX
                        this@EdgePortalService.y = event.rawY
                        pauseToast()
                    }
                    MotionEvent.ACTION_UP, MotionEvent.ACTION_CANCEL -> {
                        touching = false
                        resumeToast()
                    }
                }
                return super.dispatchTouchEvent(event)
            }

            override fun onInterceptTouchEvent(event: MotionEvent): Boolean {
                val dx = event.rawX - this@EdgePortalService.x
                val dy = event.rawY - this@EdgePortalService.y
                if ((shelf || mode == PortalMode.TOAST) && event.actionMasked == MotionEvent.ACTION_MOVE &&
                    dx > dp(24f) && dx > abs(dy)) {
                    moving = false
                    return true
                }
                return super.onInterceptTouchEvent(event)
            }
        }
    }

    // Obsidian Optics palette tokens
    private val amber = Color.rgb(255, 122, 48)
    private val emerald = Color.rgb(34, 197, 94)
    private val obsidianPanel = Color.argb(242, 11, 12, 14)
    private val obsidianSurface = Color.rgb(20, 22, 26)
    private val obsidianElevated = Color.rgb(28, 31, 37)
    private val hairline = Color.argb(34, 255, 255, 255)
    private val hairlineStrong = Color.argb(54, 255, 255, 255)
    private val pureWhite = Color.rgb(245, 246, 248)
    private val mutedSilver = Color.rgb(147, 153, 166)

    private val params = WindowManager.LayoutParams(
        1, 1, WindowManager.LayoutParams.TYPE_APPLICATION_OVERLAY,
        portalOverlayFlags(focusable = false),
        PixelFormat.TRANSLUCENT
    ).apply {
        gravity = Gravity.TOP or Gravity.RIGHT
        softInputMode = WindowManager.LayoutParams.SOFT_INPUT_STATE_UNCHANGED
    }

    private var foregroundLive = false
    private var live = false
    private var touching = false
    private var incoming: ShelfItem? = null
    private var toastJob: Job? = null
    private var toastTimer = PortalTimer()
    private var status: TextView? = null
    private val downloads = Semaphore(2)
    private var dragging = false
    private var shelf = false
    private val dragGuard = PortalDragGuard()
    private val outbound get() = dragGuard.active
    private var dragTimeout: Job? = null
    private var mode = PortalMode.HIDDEN
    private var shelfJob: Job? = null
    private var pickerLaunchWatchJob: Job? = null
    private var glow: ObjectAnimator? = null
    private var position = .45f
    private val heightPx get() = resources.displayMetrics.heightPixels

    private fun dp(n: Float) = (resources.displayMetrics.density * n).roundToInt()

    private fun roundedBg(
        fillColor: Int,
        radiusDp: Float = 16f,
        strokeColor: Int = Color.TRANSPARENT,
        strokeDp: Float = 1f
    ) = GradientDrawable().apply {
        setColor(fillColor)
        cornerRadius = dp(radiusDp).toFloat()
        if (strokeColor != Color.TRANSPARENT) {
            setStroke(dp(strokeDp).coerceAtLeast(1), strokeColor)
        }
    }

    private fun label(
        value: String,
        color: Int = pureWhite,
        sizeSp: Float = 13f,
        bold: Boolean = false,
        gravity: Int = Gravity.CENTER
    ) = TextView(this).apply {
        text = value
        textSize = sizeSp
        maxLines = 1
        ellipsize = TextUtils.TruncateAt.END
        this.gravity = gravity
        setTextColor(color)
        if (bold) setTypeface(typeface, Typeface.BOLD)
    }

    private fun hint(value: String) = Toast.makeText(this, value, Toast.LENGTH_SHORT).show()
    override fun onBind(intent: Intent?) = null

    override fun onCreate() {
        super.onCreate()
        val manager = getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(
            NotificationChannel("portal", "侧边传送门", NotificationManager.IMPORTANCE_LOW)
                .apply { setSound(null, null); enableVibration(false); setShowBadge(false) }
        )
        val push = PendingIntent.getActivity(this, 0, Intent(this, TileDropActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        val pickPhoto = PendingIntent.getActivity(
            this,
            2,
            Intent(this, PortalPhotoPickActivity::class.java),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
        )
        val stop = PendingIntent.getService(this, 1, Intent(this, javaClass).setAction("close"), PendingIntent.FLAG_IMMUTABLE)
        val notice = Notification.Builder(this, "portal").setSmallIcon(R.mipmap.ic_launcher)
            .setContentTitle("灵镜 · 侧边传送门").setOngoing(true).setOnlyAlertOnce(true)
            .addAction(Notification.Action.Builder(null, "推剪贴板上 Mac", push).build())
            .addAction(Notification.Action.Builder(null, "选照片发 Mac", pickPhoto).build())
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
            combine(EdgePortal.foreground, vm.state, vm.portalConnected, vm.portalNode) { foreground, state, connected, node ->
                val id = state.activeNodeId ?: state.selectedNodeId
                val streaming = state.phase == ConnectionPhase.LIVE
                val online = node?.takeIf { it.first == id }?.second
                    ?: (streaming || state.nodes.any { it.id == id && it.status != "offline" })
                Triple(foreground, streaming, connected && online)
            }.distinctUntilChanged().collect { (foreground, streaming, online) ->
                live = online
                updateStatus()
                val hide = foreground && streaming
                if (mode == PortalMode.HIDDEN || foregroundLive != hide ||
                    incoming != null && (foreground || !live)) {
                    foregroundLive = hide
                    incoming = null
                    render()
                }
            }
        }
        scope.launch {
            vm.portalIncoming.collect { item ->
                if (canShowIncoming(EdgePortal.foreground.value, live, mode, touching)) {
                    incoming = item
                    render()
                }
            }
        }
    }

    private fun updateStatus() {
        status?.apply {
            text = if (live) "●  Mac 在线" else "○  Mac 未连接"
            setTextColor(if (live) emerald else mutedSilver)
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
        clearShelfResources()
        pickerLaunchWatchJob?.cancel()
        scope.cancel()
        glow?.cancel()
        root.animate().cancel()
        runCatching { wm.removeViewImmediate(root) }
        EdgePortal.service = false
        EdgePortal.release()
        super.onDestroy()
    }

    override fun onConfigurationChanged(newConfig: Configuration) {
        super.onConfigurationChanged(newConfig)
        render()
    }

    private fun clearShelfResources() {
        shelfJob?.cancel()
        shelfJob = null
        toastJob?.cancel()
        toastJob = null
        status = null
        clearImages(root)
    }

    private fun clearImages(group: ViewGroup) {
        group.descendants.filterIsInstance<ImageView>().forEach { it.setImageDrawable(null) }
    }

    private fun render() {
        if (!Settings.canDrawOverlays(this)) return disable()
        val next = portalMode(resources.configuration.orientation == Configuration.ORIENTATION_LANDSCAPE,
            foregroundLive, dragging, shelf, incoming != null)
        if (dragGuard.defer(next)) return
        focusJob?.cancel()
        val previousMode = mode
        mode = next
        if (mode != PortalMode.TOAST) incoming = null
        root.removeCallbacks(hold)
        moving = false
        clearShelfResources()
        glow?.cancel()
        glow = null
        root.animate().cancel()
        root.alpha = 1f
        root.translationX = 0f
        root.scaleX = 1f
        root.removeAllViews()
        root.background = null
        params.flags = portalOverlayFlags(focusable = false)

        when (mode) {
            PortalMode.HIDDEN -> {
                dragging = false
                shelf = false
                root.visibility = View.GONE
                touching = false
                resetOutbound()
                return
            }
            PortalMode.BAR -> {
                resetOutbound()
                params.width = dp(16f)
                params.height = dp(62f)
                val strip = FrameLayout(this).apply { background = roundedBg(Color.argb(152, 14, 15, 18), 18f) }
                val line = View(this).apply { background = roundedBg(amber, 18f) }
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
                params.width = dp(136f)
                params.height = dp(84f)
                root.background = roundedBg(obsidianPanel, 18f, amber, 1f)
                root.addView(
                    label("松手投送到 Mac", amber, 13f, bold = true),
                    FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT)
                )
                root.pivotX = params.width.toFloat()
                root.scaleX = .18f
                root.animate().scaleX(1f).setDuration(140).setInterpolator(DecelerateInterpolator()).start()
            }
            PortalMode.SHELF, PortalMode.TOAST -> {
                val pill = mode == PortalMode.TOAST
                params.width = minOf(dp(if (pill) 236f else 288f), resources.displayMetrics.widthPixels * 4 / 5)
                params.height = WindowManager.LayoutParams.WRAP_CONTENT
                root.background = roundedBg(obsidianPanel, 20f, hairlineStrong, 1f)
                shelfJob = SupervisorJob(scope.coroutineContext[Job])
                val content = CoroutineScope(scope.coroutineContext + requireNotNull(shelfJob))
                if (pill) {
                    toastTimer = PortalTimer()
                    content.showIncoming(requireNotNull(incoming))
                    resumeToast()
                } else content.showShelf()
                if (previousMode != mode) {
                    root.alpha = 0f
                    root.translationX = if (pill) params.width.toFloat() else dp(14f).toFloat()
                    root.animate()
                        .alpha(1f)
                        .translationX(0f)
                        .setDuration(140)
                        .setInterpolator(DecelerateInterpolator())
                        .start()
                }
            }
        }
        root.visibility = View.VISIBLE
        place()
        runCatching {
            if (Build.VERSION.SDK_INT >= 29) {
                root.systemGestureExclusionRects = if (mode == PortalMode.BAR)
                    listOf(android.graphics.Rect(0, 0, params.width, params.height)) else emptyList()
            }
            if (root.isAttachedToWindow || root.parent != null) wm.updateViewLayout(root, params) else wm.addView(root, params)
        }.onFailure { stopAfterWindowFailure() }
    }

    private fun place() {
        val height = when (mode) {
            PortalMode.SHELF -> minOf(dp(504f), heightPx * 4 / 5)
            PortalMode.TOAST -> dp(120f)
            else -> params.height
        }
        params.y = (position * heightPx).roundToInt().coerceIn(0, (heightPx - height - dp(40f)).coerceAtLeast(0))
    }

    private fun flash() {
        val strip = root.getChildAt(0) ?: return
        strip.background = roundedBg(amber, 18f)
        strip.postDelayed({
            if (mode == PortalMode.BAR && strip.isAttachedToWindow) {
                strip.background = roundedBg(Color.argb(152, 14, 15, 18), 18f)
            }
        }, 360)
    }

    private var x = 0f
    private var y = 0f
    private var start = 0f
    private var moving = false
    private val hold = Runnable {
        moving = true
        root.performHapticFeedback(HapticFeedbackConstants.LONG_PRESS)
    }

    private fun collapse() {
        shelf = false
        incoming = null
        render()
    }

    private fun expandShelf() {
        shelf = true
        render()
    }

    private fun pauseToast() {
        toastJob?.cancel()
        toastJob = null
        if (mode == PortalMode.TOAST) {
            toastTimer.pause(android.os.SystemClock.uptimeMillis())
            root.animate().cancel()
            root.alpha = 1f
            root.translationX = 0f
        }
    }

    private fun resumeToast() {
        if (mode != PortalMode.TOAST || touching || outbound || toastJob?.isActive == true) return
        toastJob = scope.launch {
            delay(toastTimer.resume(android.os.SystemClock.uptimeMillis()))
            root.animate().translationX(params.width.toFloat()).alpha(0f).setDuration(150).start()
            delay(150L)
            collapse()
        }
    }

    private fun touch(event: MotionEvent): Boolean {
        when (event.actionMasked) {
            MotionEvent.ACTION_OUTSIDE -> if (shelf) collapse()
            MotionEvent.ACTION_DOWN -> {
                start = position
                moving = false
                if (mode == PortalMode.BAR) root.postDelayed(hold, ViewConfiguration.getLongPressTimeout().toLong())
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
                val dx = (event.rawX - x) / resources.displayMetrics.density
                val dy = (event.rawY - y) / resources.displayMetrics.density
                when {
                    moving -> prefs.edit().putFloat("portal_y", position).apply()
                    (shelf || mode == PortalMode.TOAST) && dx > 24f && dx > abs(dy) -> collapse()
                    mode == PortalMode.BAR && opensShelf(dx, dy, moving) -> {
                        root.performHapticFeedback(HapticFeedbackConstants.VIRTUAL_KEY)
                        expandShelf()
                    }
                    mode == PortalMode.TOAST && !outbound -> expandShelf()
                }
            }
        }
        return true
    }

    private var focusJob: Job? = null

    // Only the binder read runs while focusable. A slow provider must not extend this deadline.
    private suspend fun readClip(): ClipData? {
        var focusApplied = false
        return try {
            withTimeoutOrNull(PORTAL_FOCUS_MS) {
                root.isFocusableInTouchMode = true
                params.flags = portalOverlayFlags(focusable = true)
                wm.updateViewLayout(root, params)
                focusApplied = true
                root.requestFocus()
                while (!root.hasWindowFocus()) delay(8)
                val manager = getSystemService(ClipboardManager::class.java)
                val read = DropQueue.scope.async { manager.primaryClip }
                try { read.await() } finally { read.cancel() }
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            null
        } finally {
            params.flags = portalOverlayFlags(focusable = false)
            root.clearFocus()
            root.isFocusableInTouchMode = false
            root.isFocusable = false
            // WindowManager may already own the view before the first attach callback.
            if (shouldRestorePortalFocus(focusApplied, root.isAttachedToWindow)) {
                runCatching { wm.updateViewLayout(root, params) }.onFailure { stopAfterWindowFailure() }
            }
        }
    }

    private fun stopAfterWindowFailure() {
        runCatching { wm.removeViewImmediate(root) }
        if (!Settings.canDrawOverlays(this)) disable() else stopSelf()
    }

    private fun sendPreview(snapshot: LocalClipboardContent?) {
        val app = applicationContext
        collapse()
        if (snapshot == null) {
            runCatching {
                startActivity(Intent(app, TileDropActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            }.onFailure { hint("请使用通知投送") }
            return
        }
        flash()
        DropQueue.scope.launch {
            val result = runCatching {
                DropQueue.deliver(app, DropInput(null, emptyList()), tile = true, prepared = snapshot) {}
            }.getOrElse {
                if (it.message == "暂无在线 Mac") "暂无在线 Mac" else "未能投送，请检查 Mac 连接"
            }
            withContext(Dispatchers.Main) { Toast.makeText(app, result, Toast.LENGTH_SHORT).show() }
        }
    }

    private fun resetOutbound(): Boolean {
        dragTimeout?.cancel()
        dragTimeout = null
        return dragGuard.finish()
    }

    private fun finishOutbound() {
        if (!outbound) return
        resetOutbound()
        touching = false
        // A fresh BAR render subsumes any deferred configuration/row changes.
        collapse()
    }

    private fun handleDrag(e: DragEvent): Boolean {
        if (outbound || e.localState === this) {
            if (e.action == DragEvent.ACTION_DRAG_ENDED) finishOutbound()
            return e.action != DragEvent.ACTION_DROP
        }
        if (mode == PortalMode.HIDDEN) return false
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

    private fun horizontal() = LinearLayout(this).apply {
        orientation = LinearLayout.HORIZONTAL
        gravity = Gravity.CENTER_VERTICAL
    }

    private fun vertical() = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
    private fun fill(top: Float = 0f) = LinearLayout.LayoutParams(-1, -2).apply { topMargin = dp(top) }
    private fun stretch() = LinearLayout.LayoutParams(0, -2, 1f)
    private fun pill(title: String, action: () -> Unit) = label(title, amber, 11.5f, bold = true).apply {
        background = roundedBg(obsidianElevated, 14f, hairline)
        setPadding(dp(10f), dp(7f), dp(10f), dp(7f))
        setOnClickListener { action() }
    }

    private fun thumb(side: Float, corner: Float = 9f) = object : ImageView(this) {
        private val mask = Path()
        override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
            super.onSizeChanged(w, h, oldw, oldh)
            val radius = dp(corner).toFloat()
            mask.reset()
            mask.addRoundRect(0f, 0f, w.toFloat(), h.toFloat(), radius, radius, Path.Direction.CW)
        }

        override fun onDraw(canvas: Canvas) {
            val checkpoint = canvas.save()
            canvas.clipPath(mask)
            super.onDraw(canvas)
            canvas.restoreToCount(checkpoint)
        }
    }.apply {
        scaleType = ImageView.ScaleType.CENTER_CROP
        background = roundedBg(obsidianElevated, corner)
        layoutParams = LinearLayout.LayoutParams(dp(side), dp(side)).apply { rightMargin = dp(8f) }
    }

    private fun CoroutineScope.showShelf() {
        val outer = vertical()
        val container = vertical().apply { setPadding(dp(12f), dp(12f), dp(12f), dp(8f)) }
        val header = horizontal()
        header.addView(label("手机 → Mac", mutedSilver, 11.5f, true, Gravity.START), stretch())
        header.addView(label("右滑收起", mutedSilver, 10.5f))
        container.addView(header)
        val preview = vertical().apply {
            background = roundedBg(obsidianSurface, 14f, Color.argb(140, 255, 122, 48))
            setPadding(dp(10f), dp(9f), dp(10f), dp(9f))
        }
        val previewRow = horizontal()
        val previewImage = thumb(40f).apply { visibility = View.GONE }
        previewRow.addView(previewImage)
        val summary = label("正在读取剪贴板…", pureWhite, 13f, gravity = Gravity.START or Gravity.CENTER_VERTICAL)
            .apply { maxLines = 2; minLines = 2 }
        previewRow.addView(summary, stretch())
        preview.addView(previewRow)
        var snapshot: LocalClipboardContent? = null
        val send = label("⚡ 一键送上 Mac", Color.rgb(11, 12, 14), 13f, true).apply {
            background = roundedBg(amber, 10f)
            isEnabled = false
            setOnClickListener { sendPreview(snapshot) }
        }
        preview.addView(send, fill(8f).apply { height = dp(38f) })
        container.addView(preview, fill(8f))
        focusJob = launch {
            // render() must finish attaching the overlay before requesting temporary focus.
            yield()
            val clip = readClip()
            ensureActive()
            val content = clip?.let {
                withContext(Dispatchers.IO) {
                    portalLoadOrNull { ClipboardSyncHelper.readPhoneClipboard(applicationContext, snapshot = it) }
                }
            }
            currentCoroutineContext().ensureActive()
            snapshot = content
            summary.text = when (content) {
                is LocalClipboardContent.Text -> "📋 当前复制：" + portalSummary(content.text)
                is LocalClipboardContent.Image -> "📋 当前复制：图片"
                null -> "剪贴板为空或暂不可读，点下方按钮重试"
            }
            send.isEnabled = true
            if (content is LocalClipboardContent.Image) {
                val bitmap = withContext(Dispatchers.IO) {
                    decodeThumbnail(dp(40f)) { opts ->
                        BitmapFactory.decodeByteArray(content.bytes, 0, content.bytes.size, opts)
                    }
                }
                currentCoroutineContext().ensureActive()
                if (bitmap != null) {
                    previewImage.setImageBitmap(bitmap)
                    previewImage.visibility = View.VISIBLE
                }
            }
        }

        val quickRow = horizontal()
        val canReadPhotos = hasImageReadPermission(applicationContext)
        val recentHint = label(if (canReadPhotos) "近 10 分钟暂无新照片" else "可从相册选择照片", mutedSilver, 11.5f,
            gravity = Gravity.START)
        quickRow.addView(recentHint, stretch())
        val recentSlot = FrameLayout(this@EdgePortalService).apply {
            visibility = View.GONE
            clipToOutline = true
            background = roundedBg(obsidianSurface, 12f)
        }
        quickRow.addView(recentSlot, LinearLayout.LayoutParams(0, dp(52f), 1f).apply { rightMargin = dp(8f) })
        quickRow.addView(buildShelfActionTile("选图") {
            collapse()
            launchPortalPhotoPicker()
        }, LinearLayout.LayoutParams(dp(88f), dp(52f)))
        container.addView(quickRow, fill(8f))
        container.addView(label("Mac 最近传来", mutedSilver, 11.5f, true, Gravity.START), fill(14f))
        val receiveList = vertical()
        val statusLine = label("正在同步…", mutedSilver, 12f, gravity = Gravity.START)
        receiveList.addView(statusLine, fill(8f))
        container.addView(receiveList, fill())
        val scroll = object : ScrollView(this@EdgePortalService) {
            override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
                val limit = (minOf(dp(504f), heightPx * 4 / 5) - dp(48f)).coerceAtLeast(1)
                super.onMeasure(widthMeasureSpec, MeasureSpec.makeMeasureSpec(limit, MeasureSpec.AT_MOST))
            }
        }
        scroll.addView(container)
        outer.addView(scroll, fill())
        val footer = horizontal().apply { setPadding(dp(14f), 0, dp(12f), 0) }
        status = label("", emerald, 11.5f, gravity = Gravity.START)
        updateStatus()
        footer.addView(status, stretch())
        footer.addView(pill("回全屏 Mac ↗") {
            collapse()
            runCatching {
                startActivity(Intent(applicationContext, MainActivity::class.java).addFlags(
                    Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_REORDER_TO_FRONT
                ))
            }.onFailure { hint("请从桌面打开灵镜") }
        })
        outer.addView(footer, fill().apply { height = dp(48f) })
        root.addView(outer)

        if (canReadPhotos) {
            launch {
                val recent = runCatching {
                    queryRecentImages(applicationContext, limit = 1, maxAgeSec = PORTAL_RECENT_PHOTO_WINDOW_SEC)
                        .firstOrNull()
                }.getOrNull() ?: return@launch
                if (!isPortalQuickPhotoEligible(recent, System.currentTimeMillis() / 1000L)) return@launch
                val bitmap = runCatching {
                    loadMediaThumbnail(applicationContext, Uri.parse(recent.uriString), 180)
                }.getOrNull() ?: return@launch
                ensureActive()
                recentHint.visibility = View.GONE
                populateRecentPhotoSlot(recentSlot, recent, bitmap)
            }
        }
        launch {
            val rows = mutableMapOf<ShelfItem, Pair<ViewGroup, Job>>()
            combine(vm.portalRevision, vm.state) { revision, state ->
                revision to (state.activeNodeId ?: state.selectedNodeId)
            }.distinctUntilChanged().collectLatest {
                if (dragGuard.defer(PortalMode.SHELF)) return@collectLatest
                val items = try {
                    vm.shelfItems()
                } catch (cancelled: CancellationException) {
                    throw cancelled
                } catch (_: Exception) {
                    null
                }
                currentCoroutineContext().ensureActive()
                if (dragGuard.defer(PortalMode.SHELF)) return@collectLatest
                if (items == null) {
                    statusLine.text = "同步失败，请稍后重试"
                    statusLine.visibility = View.VISIBLE
                    return@collectLatest
                }
                statusLine.text = "暂无来自 Mac 的内容"
                statusLine.visibility = if (items.isEmpty()) View.VISIBLE else View.GONE
                for (old in rows.keys - items.toSet()) {
                    val (view, job) = rows.remove(old) ?: continue
                    job.cancel()
                    clearImages(view)
                    receiveList.removeView(view)
                }
                items.forEachIndexed { index, item ->
                    val (view, _) = rows.getOrPut(item) {
                        val owner = SupervisorJob(coroutineContext[Job])
                        val row = CoroutineScope(coroutineContext + owner).receiveRow(item)
                        row.alpha = 0f
                        row.animate().alpha(1f).setDuration(160).start()
                        row to owner
                    }
                    if (receiveList.indexOfChild(view) != index + 1) {
                        receiveList.removeView(view)
                        receiveList.addView(view, index + 1, fill(6f))
                    }
                }
            }
        }
    }

    private fun launchPortalPhotoPicker() {
        pickerLaunchWatchJob?.cancel()
        val sessionId = PortalPhotoPickerBridge.coordinator.beginLaunch()
        val launched = runCatching {
            startActivity(
                Intent(applicationContext, PortalPhotoPickActivity::class.java)
                    .putExtra(PortalPhotoPickActivity.EXTRA_SESSION_ID, sessionId)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            )
        }.isSuccess
        if (!launched) {
            PortalPhotoPickerBridge.coordinator.markFinished(sessionId)
            hint("后台无法打开相册，请点通知栏「选照片发 Mac」")
            return
        }
        pickerLaunchWatchJob = scope.launch {
            delay(400L)
            if (!PortalPhotoPickerBridge.coordinator.isLaunchConfirmed(sessionId)) {
                PortalPhotoPickerBridge.coordinator.markFinished(sessionId)
                hint("系统限制后台打开相册，请点通知栏「选照片发 Mac」")
            }
        }
    }

    private fun buildShelfActionTile(title: String, onClick: () -> Unit) =
        label(title, pureWhite, 12.5f, bold = true).apply {
            background = roundedBg(obsidianElevated, 12f, hairline)
            setOnClickListener { onClick() }
        }

    private fun populateRecentPhotoSlot(
        slot: FrameLayout,
        item: RecentMediaItem,
        bitmap: Bitmap
    ) {
        slot.removeAllViews()
        val imageView = thumb(52f, 12f).apply { setImageBitmap(bitmap) }
        slot.addView(
            imageView,
            FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT)
        )

        val tagText = if (item.isScreenshot) "最新截屏" else "最新照片"
        val badge = label(tagText, pureWhite, 9.5f, bold = true).apply {
            val r = dp(12f).toFloat()
            background = GradientDrawable().apply {
                setColor(Color.argb(176, 11, 12, 14))
                cornerRadii = floatArrayOf(0f, 0f, 0f, 0f, r, r, r, r)
            }
            setPadding(dp(3f), dp(2f), dp(3f), dp(2f))
        }
        slot.addView(
            badge,
            FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.WRAP_CONTENT, Gravity.BOTTOM)
        )

        val borderOverlay = View(this).apply {
            background = roundedBg(Color.TRANSPARENT, 12f, Color.argb(160, 255, 122, 48), 1f)
        }
        slot.addView(
            borderOverlay,
            FrameLayout.LayoutParams(FrameLayout.LayoutParams.MATCH_PARENT, FrameLayout.LayoutParams.MATCH_PARENT)
        )

        slot.setOnClickListener {
            root.performHapticFeedback(HapticFeedbackConstants.VIRTUAL_KEY)
            val app = applicationContext
            collapse()
            flash()
            hint("⚡ 正在发送$tagText 到 Mac…")
            DropQueue.scope.launch {
                val result = runCatching {
                    DropQueue.deliver(app, DropInput(null, listOf(item.uriString)), tile = false) {}
                }.getOrElse {
                    if (it.message == "暂无在线 Mac") "暂无在线 Mac" else "发送失败，请检查 Mac 连接"
                }
                withContext(Dispatchers.Main) { Toast.makeText(app, result, Toast.LENGTH_SHORT).show() }
            }
        }
        slot.visibility = View.VISIBLE
    }

    private fun decodeThumbnail(target: Int, decode: (BitmapFactory.Options) -> Bitmap?): Bitmap? {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        decode(bounds)
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0) return null
        val opts = BitmapFactory.Options().apply {
            inSampleSize = portalSampleSize(bounds.outWidth, bounds.outHeight, target)
        }
        return decode(opts)
    }

    private fun CoroutineScope.showIncoming(item: ShelfItem) {
        val panel = vertical().apply {
            setPadding(dp(12f), dp(10f), dp(12f), dp(10f))
            setOnClickListener { expandShelf() }
        }
        panel.addView(label(item.title, amber, 12f, true, Gravity.START), fill())
        panel.addView(receiveRow(item, panel), fill(6f))
        root.addView(panel)
    }

    private fun CoroutineScope.receiveRow(item: ShelfItem, bubble: View? = null): ViewGroup {
        val compact = bubble != null
        val row = horizontal().apply {
            minimumHeight = dp(if (compact) 36f else 52f)
            if (!compact) {
                background = roundedBg(obsidianSurface, 12f, hairline)
                setPadding(dp(9f), dp(6f), dp(8f), dp(6f))
            }
        }
        val image = if (item.image) thumb(if (compact) 36f else 40f) else null
        if (image != null) row.addView(image)
        else if (!compact || item.file != null) {
            val badge = when {
                item.url != null -> "链"
                item.text != null -> "文"
                else -> "档"
            }
            row.addView(label(badge, if (item.text == null) amber else emerald, 12f, true).apply {
                background = roundedBg(obsidianElevated, 8f)
            }, LinearLayout.LayoutParams(dp(28f), dp(28f)).apply { rightMargin = dp(8f) })
        }
        val details = vertical().apply { setPadding(0, 0, dp(5f), 0) }
        details.addView(label(item.label, pureWhite, 12.5f, gravity = Gravity.START))
        if (item.text == null && !compact) {
            val size = if (params.width < dp(280f)) 9.5f else 10.5f
            details.addView(label("点按复制 · 按住直拖微信", mutedSilver, size, gravity = Gravity.START)
                .apply { maxLines = 2 }, fill(2f))
        }
        row.addView(details, stretch())

        if (item.text != null) {
            fun textAction(openButton: Boolean) {
                val target = item.openTarget(openButton)
                if (target != null) {
                    runCatching {
                        startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(target)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
                    }.onSuccess { collapse() }.onFailure { hint("无法打开链接") }
                } else if (ClipboardSyncHelper.writeTextToPhoneClipboard(applicationContext, item.text)) {
                    hint(if (item.url != null) "已复制链接到手机" else "已复制到手机")
                    collapse()
                } else hint("复制失败")
            }
            row.setOnClickListener { textAction(false) }
            if (compact) row.addView(pill("复制") { textAction(false) })
            if (item.url != null) row.addView(pill("打开 ↗") { textAction(true) },
                LinearLayout.LayoutParams(-2, -2).apply { leftMargin = dp(4f) })
            return row
        }

        val file = PortalFile { downloads.withPermit { vm.shelfFile(item) } }
        if (image != null) {
            launch {
                val local = file.get() ?: return@launch
                val target = image.layoutParams.width
                val bitmap = withContext(Dispatchers.IO) {
                    runCatching {
                        decodeThumbnail(target) { opts -> BitmapFactory.decodeFile(local.path, opts) }
                    }.getOrNull()
                }
                image.setImageBitmap(bitmap)
            }
        } else if (item.file != null && item.file.sizeBytes in 1..(5L * 1024 * 1024)) {
            launch { file.get() }
        }

        fun ready(action: suspend (java.io.File, ClipData) -> Unit) {
            launch {
                pauseToast()
                try {
                    val local = file.get() ?: return@launch hint("文件暂不可用")
                    val uri = FileProvider.getUriForFile(applicationContext, "$packageName.fileprovider", local)
                    action(local, ClipData.newUri(contentResolver, item.label, uri))
                } catch (cancelled: CancellationException) {
                    throw cancelled
                } catch (_: Exception) {
                    hint("文件暂不可用")
                } finally {
                    resumeToast()
                }
            }
        }
        fun copy() = ready { _, clip ->
            getSystemService(ClipboardManager::class.java).setPrimaryClip(clip)
            hint("已复制到手机")
            collapse()
        }
        row.setOnClickListener { copy() }
        if (compact) row.addView(pill("复制") { copy() })
        else row.addView(pill(if (item.image) "存图" else "保存") {
            ready { local, _ ->
                vm.saveShelf(item, local)
                hint(if (item.image) "已存入相册" else "已保存")
                collapse()
            }
        })
        val drag = View.OnLongClickListener { source ->
            ready { _, clip ->
                if (!touching || !source.isAttachedToWindow) return@ready hint("已缓存，请再次长按拖动")
                if (outbound) return@ready
                dragGuard.begin()
                val started = runCatching {
                    source.startDragAndDrop(clip, View.DragShadowBuilder(source), this@EdgePortalService,
                        View.DRAG_FLAG_GLOBAL or View.DRAG_FLAG_GLOBAL_URI_READ)
                }.getOrDefault(false)
                if (!started) {
                    if (resetOutbound()) render()
                    hint("已缓存，请再次长按拖动")
                } else if (outbound) {
                    dragTimeout = scope.launch {
                        delay(60_000L)
                        finishOutbound()
                    }
                }
            }
            true
        }
        row.setOnLongClickListener(drag)
        bubble?.setOnLongClickListener(drag)
        return row
    }
}
