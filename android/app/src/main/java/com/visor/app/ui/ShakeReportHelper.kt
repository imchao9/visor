package com.visor.app.ui

import android.app.Activity
import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.hardware.Sensor
import android.hardware.SensorEvent
import android.hardware.SensorEventListener
import android.hardware.SensorManager
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.util.Base64
import android.view.PixelCopy
import java.io.ByteArrayOutputStream
import kotlin.math.sqrt

data class ShakeDetectionConfig(
    val linearThresholdMps2: Float = 14.5f,
    val requiredReversals: Int = 3,
    val minPeakGapMs: Long = 100L,
    val maxPeakGapMs: Long = 420L,
    val maxSequenceWindowMs: Long = 1150L,
    val maxReversalDot: Float = -0.35f,
    val cooldownMs: Long = 4500L,
    val warmupMs: Long = 450L,
    val gravityTimeConstantMs: Float = 180f,
    val maxSampleGapResetMs: Long = 450L
)

class ShakeSignalEvaluator(val config: ShakeDetectionConfig = ShakeDetectionConfig()) {
    private data class Peak(val timeMs: Long, val ux: Float, val uy: Float, val uz: Float, val mag: Float)

    private val peaks = mutableListOf<Peak>()
    private var warmupUntilMs = -1L
    private var lastTriggerMs = Long.MIN_VALUE
    private var lastRawSampleMs: Long? = null
    private var gravityX = 0f
    private var gravityY = 0f
    private var gravityZ = 0f

    fun reset(nowMs: Long = 0L) {
        peaks.clear()
        lastRawSampleMs = null
        gravityX = 0f
        gravityY = 0f
        gravityZ = 0f
        warmupUntilMs = if (nowMs > 0L) nowMs + config.warmupMs else -1L
        if (nowMs <= 0L || nowMs < lastTriggerMs) lastTriggerMs = Long.MIN_VALUE
    }

    fun onRawAccelerometer(ax: Float, ay: Float, az: Float, nowMs: Long): Boolean {
        val previousMs = lastRawSampleMs
        val dt = if (previousMs == null) 0L else nowMs - previousMs
        if (previousMs != null && dt <= 0L) return false

        lastRawSampleMs = nowMs
        if (previousMs == null || dt > config.maxSampleGapResetMs) {
            armWarmup(nowMs)
            gravityX = ax
            gravityY = ay
            gravityZ = az
            peaks.clear()
            return false
        }

        val alpha = config.gravityTimeConstantMs / (config.gravityTimeConstantMs + dt.toFloat())
        gravityX = alpha * gravityX + (1f - alpha) * ax
        gravityY = alpha * gravityY + (1f - alpha) * ay
        gravityZ = alpha * gravityZ + (1f - alpha) * az
        return onLinearAcceleration(ax - gravityX, ay - gravityY, az - gravityZ, nowMs)
    }

    fun onLinearAcceleration(ax: Float, ay: Float, az: Float, nowMs: Long): Boolean {
        armWarmup(nowMs)
        if (nowMs < warmupUntilMs ||
            (lastTriggerMs != Long.MIN_VALUE && nowMs - lastTriggerMs < config.cooldownMs)
        ) {
            peaks.clear()
            return false
        }

        val mag = sqrt(ax * ax + ay * ay + az * az)
        if (mag < config.linearThresholdMps2) return false

        val current = Peak(nowMs, ax / mag, ay / mag, az / mag, mag)
        val oldestMs = nowMs - config.maxSequenceWindowMs
        while (peaks.isNotEmpty() && peaks.first().timeMs < oldestMs) {
            peaks.removeAt(0)
        }

        val last = peaks.lastOrNull()
        if (last == null) {
            peaks.add(current)
            return false
        }

        val gap = nowMs - last.timeMs
        if (gap < 0L) return false
        if (gap > config.maxPeakGapMs) {
            peaks.clear()
            peaks.add(current)
            return false
        }

        val dot = current.ux * last.ux + current.uy * last.uy + current.uz * last.uz
        if (gap < config.minPeakGapMs) {
            if (dot > 0f && mag > last.mag) {
                peaks[peaks.lastIndex] = current.copy(timeMs = last.timeMs)
            }
            return false
        }

        if (dot <= config.maxReversalDot) {
            peaks.add(current)
            if (peaks.size <= config.requiredReversals) return false

            peaks.clear()
            lastTriggerMs = nowMs
            return true
        }

        peaks.clear()
        peaks.add(current)
        return false
    }

    private fun armWarmup(nowMs: Long) {
        if (warmupUntilMs == -1L) warmupUntilMs = nowMs + config.warmupMs
    }
}

class ShakeDetector(
    context: Context,
    private val evaluator: ShakeSignalEvaluator = ShakeSignalEvaluator(),
    private val onShake: () -> Unit
) : SensorEventListener {
    private val sensorManager = context.getSystemService(Context.SENSOR_SERVICE) as? SensorManager
    private val linearSensor = sensorManager?.getDefaultSensor(Sensor.TYPE_LINEAR_ACCELERATION)
    private val sensor = linearSensor ?: sensorManager?.getDefaultSensor(Sensor.TYPE_ACCELEROMETER)
    private val useLinearSensor = linearSensor != null
    private var registered = false

    fun start() {
        if (registered || sensorManager == null || sensor == null) return
        evaluator.reset(0L)
        registered = sensorManager.registerListener(this, sensor, SensorManager.SENSOR_DELAY_GAME)
    }

    fun stop() {
        if (registered) sensorManager?.unregisterListener(this)
        registered = false
        evaluator.reset(0L)
    }

    override fun onSensorChanged(event: SensorEvent?) {
        if (!registered || event == null) return
        val values = event.values
        if (values.size < 3) return
        val nowMs = if (event.timestamp > 0L) event.timestamp / 1_000_000L else SystemClock.elapsedRealtime()
        val detected = if (useLinearSensor) {
            evaluator.onLinearAcceleration(values[0], values[1], values[2], nowMs)
        } else {
            evaluator.onRawAccelerometer(values[0], values[1], values[2], nowMs)
        }
        if (detected) onShake()
    }

    override fun onAccuracyChanged(sensor: Sensor?, accuracy: Int) {}
}

/**
 * Captures the current Activity window as a lean JPEG (max 720px wide, ~50-90KB) + Bitmap preview.
 * Uses PixelCopy on Android 8+ (captures Compose & hardware TextureView H.264 frames accurately!).
 */
fun captureScreenContext(
    activity: Activity?,
    onResult: (bitmap: Bitmap?, jpegB64: String) -> Unit
) {
    val win = activity?.window
    val view = win?.decorView?.rootView
    if (win == null || view == null || view.width <= 0 || view.height <= 0) {
        onResult(null, "")
        return
    }

    val scale = (720f / view.width.toFloat()).coerceAtMost(1f)
    val dstW = (view.width * scale).toInt().coerceAtLeast(1)
    val dstH = (view.height * scale).toInt().coerceAtLeast(1)
    val bmp = runCatching { Bitmap.createBitmap(dstW, dstH, Bitmap.Config.ARGB_8888) }.getOrNull()
    if (bmp == null) {
        onResult(null, "")
        return
    }

    fun finishWith(b: Bitmap) {
        val b64 = runCatching {
            val out = ByteArrayOutputStream()
            b.compress(Bitmap.CompressFormat.JPEG, 68, out)
            Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP)
        }.getOrDefault("")
        onResult(b, b64)
    }

    runCatching {
        PixelCopy.request(
            win,
            bmp,
            { result ->
                if (result == PixelCopy.SUCCESS) {
                    finishWith(bmp)
                } else {
                    // Fallback to software view draw
                    runCatching {
                        val canvas = Canvas(bmp)
                        canvas.scale(scale, scale)
                        view.draw(canvas)
                    }
                    finishWith(bmp)
                }
            },
            Handler(Looper.getMainLooper())
        )
    }.onFailure {
        runCatching {
            val canvas = Canvas(bmp)
            canvas.scale(scale, scale)
            view.draw(canvas)
        }
        finishWith(bmp)
    }
}
