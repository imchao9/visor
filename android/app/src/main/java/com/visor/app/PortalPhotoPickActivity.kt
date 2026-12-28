package com.visor.app

import android.net.Uri
import android.os.Bundle
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import com.visor.app.data.DropInput
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.lang.ref.WeakReference

internal enum class PortalPickerSessionState {
    IDLE,
    LAUNCHING,
    PICKING,
    STAGING,
    FINISHED
}

internal class PortalPickerCoordinator {
    var sessionId: Long = 0L
        private set
    var state: PortalPickerSessionState = PortalPickerSessionState.IDLE
        private set
    var confirmedSessionId: Long = 0L
        private set

    @Synchronized
    fun beginLaunch(): Long {
        sessionId += 1L
        state = PortalPickerSessionState.LAUNCHING
        return sessionId
    }

    @Synchronized
    fun shouldFinishOnCreate(id: Long): Boolean {
        if (id <= 0L) return false
        return id < sessionId || state == PortalPickerSessionState.FINISHED
    }

    /**
     * Records Activity creation for [id] and returns true only when this instance
     * should invoke the system photo picker (never re-launching on rotation).
     */
    @Synchronized
    fun onActivityCreated(id: Long): Boolean {
        if (id <= 0L || id < sessionId) return false
        if (id > sessionId) {
            sessionId = id
        }
        confirmedSessionId = maxOf(confirmedSessionId, id)
        return when (state) {
            PortalPickerSessionState.LAUNCHING,
            PortalPickerSessionState.IDLE -> {
                state = PortalPickerSessionState.PICKING
                true
            }
            PortalPickerSessionState.PICKING,
            PortalPickerSessionState.STAGING,
            PortalPickerSessionState.FINISHED -> false
        }
    }

    @Synchronized
    fun isLaunchConfirmed(id: Long): Boolean = id > 0L && confirmedSessionId >= id

    @Synchronized
    fun markStaging(id: Long) {
        if (id == sessionId && state != PortalPickerSessionState.FINISHED) {
            state = PortalPickerSessionState.STAGING
        }
    }

    @Synchronized
    fun markFinished(id: Long) {
        if (id == sessionId) {
            state = PortalPickerSessionState.FINISHED
        }
    }
}

internal object PortalPhotoPickerBridge {
    val coordinator = PortalPickerCoordinator()
    private var activeActivity: WeakReference<PortalPhotoPickActivity> = WeakReference(null)

    @Synchronized
    fun attach(activity: PortalPhotoPickActivity) {
        activeActivity = WeakReference(activity)
    }

    @Synchronized
    fun detach(activity: PortalPhotoPickActivity) {
        if (activeActivity.get() === activity) {
            activeActivity = WeakReference(null)
        }
    }

    fun finishActiveOnMain(activity: PortalPhotoPickActivity? = null) {
        val targets = synchronized(this) {
            listOfNotNull(activity, activeActivity.get()).distinct()
        }
        targets.forEach { target ->
            if (!target.isFinishing && !target.isDestroyed) {
                target.finish()
            }
        }
    }
}

/**
 * Lightweight translucent photo picker launched from EdgePortalService ("选照片") or its notification action.
 * Session state lives in [PortalPhotoPickerBridge] so rotation/config-changes never leak a transparent overlay.
 */
class PortalPhotoPickActivity : ComponentActivity() {
    private var sessionId: Long = 0L

    private val picker = registerForActivityResult(
        ActivityResultContracts.PickMultipleVisualMedia(maxItems = 10)
    ) { uris ->
        handleSelection(uris)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        PortalPhotoPickerBridge.attach(this)

        sessionId = savedInstanceState?.getLong(KEY_SESSION_ID, 0L)
            ?.takeIf { it > 0L }
            ?: intent.getLongExtra(EXTRA_SESSION_ID, 0L)
                .takeIf { it > 0L }
            ?: PortalPhotoPickerBridge.coordinator.beginLaunch()

        if (PortalPhotoPickerBridge.coordinator.shouldFinishOnCreate(sessionId)) {
            finish()
            return
        }

        val shouldLaunchPicker = PortalPhotoPickerBridge.coordinator.onActivityCreated(sessionId)
        if (shouldLaunchPicker) {
            runCatching {
                picker.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
            }.onFailure {
                PortalPhotoPickerBridge.coordinator.markFinished(sessionId)
                Toast.makeText(applicationContext, "无法打开系统相册", Toast.LENGTH_SHORT).show()
                PortalPhotoPickerBridge.finishActiveOnMain(this)
            }
        }
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putLong(KEY_SESSION_ID, sessionId)
    }

    override fun onDestroy() {
        PortalPhotoPickerBridge.detach(this)
        super.onDestroy()
    }

    private fun handleSelection(uris: List<Uri>) {
        val currentSession = sessionId
        if (uris.isEmpty()) {
            PortalPhotoPickerBridge.coordinator.markFinished(currentSession)
            PortalPhotoPickerBridge.finishActiveOnMain(this)
            return
        }
        PortalPhotoPickerBridge.coordinator.markStaging(currentSession)
        val app = applicationContext
        val input = DropInput(text = null, streams = uris.map(Uri::toString))
        val count = uris.size
        Toast.makeText(
            app,
            if (count == 1) "⚡ 正在发送到 Mac…" else "⚡ 正在发送 $count 张照片到 Mac…",
            Toast.LENGTH_SHORT
        ).show()

        DropQueue.scope.launch {
            val result = try {
                runCatching {
                    DropQueue.deliver(app, input, tile = false) {
                        PortalPhotoPickerBridge.coordinator.markFinished(currentSession)
                        launch(Dispatchers.Main) {
                            PortalPhotoPickerBridge.finishActiveOnMain()
                        }
                    }
                }
            } finally {
                PortalPhotoPickerBridge.coordinator.markFinished(currentSession)
                withContext(NonCancellable + Dispatchers.Main) {
                    PortalPhotoPickerBridge.finishActiveOnMain()
                }
            }
            withContext(Dispatchers.Main) {
                val message = result.getOrElse {
                    if (it.message == "暂无在线 Mac") "暂无在线 Mac" else "发送失败，请检查 Mac 连接"
                }
                Toast.makeText(app, message, Toast.LENGTH_SHORT).show()
            }
        }
    }

    companion object {
        const val EXTRA_SESSION_ID = "portal_picker_session_id"
        private const val KEY_SESSION_ID = "portal_photo_picker_session_id"
    }
}
