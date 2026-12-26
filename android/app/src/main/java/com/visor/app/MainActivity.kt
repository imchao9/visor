package com.visor.app

import android.Manifest
import android.app.PictureInPictureParams
import android.content.res.Configuration
import android.util.Rational
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.LaunchedEffect
import android.content.Intent
import android.content.pm.PackageManager
import android.graphics.Color
import android.media.AudioManager
import android.content.ClipboardManager
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.view.KeyEvent
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.core.content.ContextCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import com.visor.app.data.DiagLogger
import com.visor.app.v2.engine.ConnectionPhase
import com.visor.app.v2.engine.VisorV2ViewModel
import com.visor.app.v2.ui.HybridHaptics
import com.visor.app.v2.ui.VisorV2App

class MainActivity : ComponentActivity() {
    private val vm: VisorV2ViewModel by lazy { EdgePortal.session(application) }

    private val pip = mutableStateOf(false)
    private val supportsPip by lazy { packageManager.hasSystemFeature(PackageManager.FEATURE_PICTURE_IN_PICTURE) }

    private fun pipParams(): PictureInPictureParams {
        val state = vm.state.value
        val ratio = state.desktopWidth.toDouble() / state.desktopHeight.coerceAtLeast(1)
        return PictureInPictureParams.Builder().apply {
            setAspectRatio(Rational((ratio * 1000).toInt().coerceIn(421, 2380), 1000))
            if (Build.VERSION.SDK_INT >= 31) setAutoEnterEnabled(state.phase == ConnectionPhase.LIVE)
        }.build()
    }

    private fun showPip() {
        if (supportsPip && vm.state.value.phase == ConnectionPhase.LIVE && !isInPictureInPictureMode)
            runCatching { enterPictureInPictureMode(pipParams()) }
    }

    override fun onUserLeaveHint() {
        super.onUserLeaveHint()
        if (Build.VERSION.SDK_INT < 31) showPip()
    }

    override fun onPictureInPictureModeChanged(active: Boolean, config: Configuration) {
        super.onPictureInPictureModeChanged(active, config)
        if (active) vm.gestures.onDoubleTapHoldEnd()
        vm.monitoring = active
        pip.value = active
        if (active) WindowCompat.getInsetsController(window, window.decorView).hide(WindowInsetsCompat.Type.ime())
    }

    private val mainHandler = Handler(Looper.getMainLooper())
    private var volumeDownPressed = false
    private var volumeDownPttFired = false

    private val volumeDownHoldRunnable = Runnable {
        if (volumeDownPressed && vm.state.value.phase == ConnectionPhase.LIVE) {
            volumeDownPttFired = true
            val hasMic = ContextCompat.checkSelfPermission(
                this,
                Manifest.permission.RECORD_AUDIO
            ) == PackageManager.PERMISSION_GRANTED
            if (hasMic) {
                HybridHaptics.voiceStart(this)
                vm.startSkydiveVoice()
            } else {
                HybridHaptics.tick(this)
                vm.triggerSkydiveToggle()
            }
        }
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        EdgePortal.activity = java.lang.ref.WeakReference(this)

        val verName = runCatching {
            packageManager.getPackageInfo(packageName, 0).versionName ?: "2.0"
        }.getOrDefault("2.0")
        DiagLogger.installCrashHandler(applicationContext, verName)
        DiagLogger.log("lifecycle", "MainActivity.onCreate", mapOf("version" to verName))

        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(Color.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(Color.TRANSPARENT)
        )

        // Extend into display cutout for edge-to-edge 20:9 full immersion on Xiaomi 15 Ultra
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            window.attributes = window.attributes.apply {
                layoutInDisplayCutoutMode =
                    WindowManager.LayoutParams.LAYOUT_IN_DISPLAY_CUTOUT_MODE_SHORT_EDGES
            }
        }

        if (savedInstanceState == null && intent.action == "visor.TRANSFERS") vm.openTransfers()
        setContent {
            val state = vm.state.collectAsState().value
            LaunchedEffect(state.phase, state.desktopWidth, state.desktopHeight) {
                if (supportsPip) runCatching { setPictureInPictureParams(pipParams()) }
            }
            VisorV2App(
                activity = this@MainActivity,
                pip = pip.value, onPip = if (supportsPip) ::showPip else null,
                vm = vm,
                onImmersiveModeChange = { immersive -> applyImmersiveMode(immersive) }
            )
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        if (intent.action == "visor.TRANSFERS") vm.openTransfers()
    }

    private val clipListener = ClipboardManager.OnPrimaryClipChangedListener {
        if (hasWindowFocus()) vm.onAppResumedForClipboard()
    }

    private val syncClipboard = Runnable {
        if (hasWindowFocus()) vm.onAppResumedForClipboard()
    }

    override fun onResume() {
        super.onResume()
        EdgePortal.foreground.value = true
        if (EdgePortal.prefs(this).getBoolean("portal", false)) EdgePortal.set(this, true)
        getSystemService(ClipboardManager::class.java).addPrimaryClipChangedListener(clipListener)
        vm.onAppForegrounded()
        if (vm.state.value.phase == ConnectionPhase.LIVE) {
            applyImmersiveMode(true)
        }
        window.decorView.postDelayed(syncClipboard, 350L)
    }

    override fun onWindowFocusChanged(hasFocus: Boolean) {
        super.onWindowFocusChanged(hasFocus)
        if (hasFocus) window.decorView.post(syncClipboard)
        if (hasFocus && vm.state.value.phase == ConnectionPhase.LIVE) {
            applyImmersiveMode(true)
        }
    }

    override fun onKeyDown(keyCode: Int, event: KeyEvent?): Boolean {
        if (keyCode == KeyEvent.KEYCODE_VOLUME_DOWN && vm.state.value.phase == ConnectionPhase.LIVE) {
            if (event?.repeatCount == 0 && !volumeDownPressed) {
                volumeDownPressed = true
                volumeDownPttFired = false
                mainHandler.postDelayed(volumeDownHoldRunnable, PTT_HOLD_DELAY_MS)
            }
            return true
        }
        return super.onKeyDown(keyCode, event)
    }

    override fun onKeyUp(keyCode: Int, event: KeyEvent?): Boolean {
        if (keyCode == KeyEvent.KEYCODE_VOLUME_DOWN && volumeDownPressed) {
            mainHandler.removeCallbacks(volumeDownHoldRunnable)
            val wasPtt = volumeDownPttFired
            volumeDownPressed = false
            volumeDownPttFired = false
            if (wasPtt) {
                HybridHaptics.tick(this)
                vm.stopSkydiveVoice()
            } else {
                // Quick tap preserves normal media volume down
                val audio = getSystemService(AUDIO_SERVICE) as? AudioManager
                audio?.adjustStreamVolume(
                    AudioManager.STREAM_MUSIC,
                    AudioManager.ADJUST_LOWER,
                    AudioManager.FLAG_SHOW_UI
                )
            }
            return true
        }
        return super.onKeyUp(keyCode, event)
    }

    override fun onDestroy() {
        if (EdgePortal.activity.get() === this) EdgePortal.activity.clear()
        if (!isChangingConfigurations) {
            if (EdgePortal.activity.get() == null) vm.parkForBackground()
            EdgePortal.release()
        }
        super.onDestroy()
    }

    override fun onPause() {
        EdgePortal.foreground.value = false
        window.decorView.removeCallbacks(syncClipboard)
        getSystemService(ClipboardManager::class.java).removePrimaryClipChangedListener(clipListener)
        vm.onAppBackgrounded()
        vm.onAppPausedForClipboard()
        super.onPause()
        if (volumeDownPressed || volumeDownPttFired) {
            mainHandler.removeCallbacks(volumeDownHoldRunnable)
            volumeDownPressed = false
            if (volumeDownPttFired) {
                volumeDownPttFired = false
                vm.stopSkydiveVoice()
            }
        }
    }

    private fun applyImmersiveMode(immersive: Boolean) {
        val controller = WindowCompat.getInsetsController(window, window.decorView)
        controller.systemBarsBehavior =
            WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
        if (immersive) {
            window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            controller.hide(WindowInsetsCompat.Type.systemBars())
        } else {
            window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
            controller.show(WindowInsetsCompat.Type.systemBars())
        }
    }

    companion object {
        private const val PTT_HOLD_DELAY_MS = 160L
    }
}
