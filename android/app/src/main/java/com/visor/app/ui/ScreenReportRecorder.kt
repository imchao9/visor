package com.visor.app.ui

import android.Manifest
import android.annotation.SuppressLint
import android.app.Activity
import android.content.Context
import android.content.pm.PackageManager
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Rect
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaFormat
import android.media.MediaMuxer
import android.media.MediaRecorder
import android.os.Handler
import android.os.HandlerThread
import android.util.Base64
import android.view.PixelCopy
import android.view.Surface
import androidx.core.content.ContextCompat
import com.visor.app.data.DiagLogger
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.ByteArrayOutputStream
import java.io.File
import java.lang.ref.WeakReference
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.math.sqrt

data class ScreenRecordingResult(
    val videoFile: File?,
    val durationSec: Int,
    val sizeBytes: Long,
    val thumbnailBitmap: Bitmap?,
    val thumbnailB64: String,
    val hasAudio: Boolean = false,
    val narrationWavBytes: ByteArray? = null,
    val error: String = ""
)

private data class QueuedMuxSample(
    val isVideo: Boolean,
    val data: ByteArray,
    val ptsUs: Long,
    val flags: Int
)

/**
 * Zero-permission-popup In-App Audio+Video Screen Recorder for 「问题上报模式」:
 * - Captures the live Activity window via PixelCopy at 6 FPS -> hardware H.264 MediaCodec
 * - Synchronously records microphone 16kHz PCM -> AAC-LC MediaCodec into the SAME MP4
 * - Also preserves spoken PCM -> WAV (when speech detected) for automatic ASR note fill
 * - Gracefully degrades to video-only if RECORD_AUDIO permission or AAC encoder is unavailable
 */
class ScreenReportRecorder(
    private val appContext: Context,
    private val onElapsedSec: (Int) -> Unit,
    private val onAutoStopped: () -> Unit
) {
    private val running = AtomicBoolean(false)
    private var activityRef: WeakReference<Activity?> = WeakReference(null)
    private var workerThread: Thread? = null
    private var copyThread: HandlerThread? = null
    private var outputFile: File? = null
    private var startMs: Long = 0L

    @Volatile
    private var lastThumbnail: Bitmap? = null

    @Volatile
    private var recordedAudioTrack: Boolean = false

    @Volatile
    private var capturedNarrationWav: ByteArray? = null

    @Volatile
    private var recorderError: String = ""

    fun updateActivity(activity: Activity?) {
        if (activity != null) {
            activityRef = WeakReference(activity)
        }
    }

    fun isRecording(): Boolean = running.get()

    fun hasAudioPermission(): Boolean =
        ContextCompat.checkSelfPermission(appContext, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED

    fun start(activity: Activity, recordAudio: Boolean = true): Boolean {
        if (!running.compareAndSet(false, true)) return false
        activityRef = WeakReference(activity)
        recorderError = ""
        lastThumbnail = null
        recordedAudioTrack = false
        capturedNarrationWav = null
        startMs = System.currentTimeMillis()

        val root = activity.window?.decorView?.rootView
        val srcW = (root?.width ?: 1080).coerceAtLeast(360)
        val srcH = (root?.height ?: 2400).coerceAtLeast(640)
        val scale = (544f / srcW.toFloat()).coerceAtMost(1f)
        // Align to 16px for universal hardware H.264 encoder compatibility
        val encW = (((srcW * scale).toInt() / 16) * 16).coerceAtLeast(160)
        val encH = (((srcH * scale).toInt() / 16) * 16).coerceAtLeast(160)

        val dir = File(appContext.cacheDir, "report_recordings").apply { mkdirs() }
        dir.listFiles()?.forEach { f ->
            if (System.currentTimeMillis() - f.lastModified() > 3600_000L) {
                runCatching { f.delete() }
            }
        }
        val outFile = File(dir, "visor_report_${System.currentTimeMillis()}.mp4")
        outputFile = outFile

        val pThread = HandlerThread("VisorPixelCopy").apply { start() }
        copyThread = pThread
        val copyHandler = Handler(pThread.looper)
        val wantAudio = recordAudio && hasAudioPermission()

        DiagLogger.log("diag_rec", "start", mapOf("w" to encW, "h" to encH, "audio" to wantAudio))

        workerThread = Thread({
            runEncodeLoop(outFile, encW, encH, copyHandler, wantAudio)
        }, "VisorScreenReportRec").apply { start() }

        return true
    }

    suspend fun stopAndFinalize(): ScreenRecordingResult = withContext(Dispatchers.IO) {
        val wasRunning = running.getAndSet(false)
        runCatching { workerThread?.join(5500L) }
        workerThread = null
        runCatching { copyThread?.quitSafely() }
        copyThread = null

        val duration = (((System.currentTimeMillis() - startMs) / 1000L).toInt()).coerceAtLeast(1)
        val thumb = lastThumbnail
        val thumbB64 = if (thumb != null) encodeJpegB64(thumb) else ""
        val file = outputFile?.takeIf { it.exists() && it.length() > 512L }
        val wav = capturedNarrationWav
        capturedNarrationWav = null

        DiagLogger.log(
            "diag_rec",
            "stop",
            mapOf(
                "was_running" to wasRunning,
                "dur_s" to duration,
                "bytes" to (file?.length() ?: 0L),
                "has_audio" to recordedAudioTrack,
                "has_wav" to (wav != null),
                "err" to recorderError
            )
        )

        ScreenRecordingResult(
            videoFile = file,
            durationSec = duration,
            sizeBytes = file?.length() ?: 0L,
            thumbnailBitmap = thumb,
            thumbnailB64 = thumbB64,
            hasAudio = recordedAudioTrack,
            narrationWavBytes = wav,
            error = recorderError
        )
    }

    fun cancelAndDiscard() {
        running.set(false)
        val t = workerThread
        workerThread = null
        Thread {
            runCatching { t?.join(3000L) }
            runCatching { copyThread?.quitSafely() }
            copyThread = null
            runCatching { outputFile?.delete() }
            outputFile = null
            lastThumbnail = null
            capturedNarrationWav = null
        }.start()
    }

    @SuppressLint("MissingPermission")
    private fun runEncodeLoop(
        outFile: File,
        encW: Int,
        encH: Int,
        copyHandler: Handler,
        wantAudio: Boolean
    ) {
        var videoCodec: MediaCodec? = null
        var inputSurface: Surface? = null
        var audioCodec: MediaCodec? = null
        var audioRecord: AudioRecord? = null
        var audioThread: Thread? = null
        var muxer: MediaMuxer? = null

        val muxLock = Any()
        var videoTrackIndex = -1
        var audioTrackIndex = -1
        var muxerStarted = false
        var audioEnabled = false
        val pendingSamples = ArrayList<QueuedMuxSample>(48)

        val scratchBmp = Bitmap.createBitmap(encW, encH, Bitmap.Config.ARGB_8888)
        val dstRect = Rect(0, 0, encW, encH)
        val paint = Paint(Paint.FILTER_BITMAP_FLAG)
        val startNano = System.nanoTime()

        fun startMuxerIfReadyLocked(forceVideoOnly: Boolean = false) {
            val m = muxer ?: return
            if (muxerStarted) return
            val ready = if (forceVideoOnly || !audioEnabled) {
                videoTrackIndex >= 0
            } else {
                videoTrackIndex >= 0 && audioTrackIndex >= 0
            }
            if (!ready) return
            if (forceVideoOnly && audioTrackIndex < 0) {
                audioEnabled = false
            }
            m.start()
            muxerStarted = true
            recordedAudioTrack = audioTrackIndex >= 0
            val info = MediaCodec.BufferInfo()
            for (s in pendingSamples) {
                val track = if (s.isVideo) videoTrackIndex else audioTrackIndex
                if (track < 0) continue
                info.set(0, s.data.size, s.ptsUs, s.flags)
                runCatching { m.writeSampleData(track, ByteBuffer.wrap(s.data), info) }
            }
            pendingSamples.clear()
        }

        fun writeOrQueueSample(isVideo: Boolean, buf: ByteBuffer, info: MediaCodec.BufferInfo) {
            if (info.size <= 0) return
            synchronized(muxLock) {
                if (muxerStarted) {
                    val track = if (isVideo) videoTrackIndex else audioTrackIndex
                    if (track >= 0) {
                        buf.position(info.offset)
                        buf.limit(info.offset + info.size)
                        runCatching { muxer?.writeSampleData(track, buf, info) }
                    }
                } else if (pendingSamples.size < 96) {
                    val copy = ByteArray(info.size)
                    buf.position(info.offset)
                    buf.get(copy)
                    pendingSamples.add(
                        QueuedMuxSample(
                            isVideo = isVideo,
                            data = copy,
                            ptsUs = info.presentationTimeUs,
                            flags = info.flags
                        )
                    )
                }
            }
        }

        try {
            val videoFmt = MediaFormat.createVideoFormat(MediaFormat.MIMETYPE_VIDEO_AVC, encW, encH).apply {
                setInteger(MediaFormat.KEY_COLOR_FORMAT, MediaCodecInfo.CodecCapabilities.COLOR_FormatSurface)
                setInteger(MediaFormat.KEY_BIT_RATE, 850_000)
                setInteger(MediaFormat.KEY_FRAME_RATE, 6)
                setInteger(MediaFormat.KEY_I_FRAME_INTERVAL, 2)
            }
            videoCodec = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_VIDEO_AVC)
            videoCodec.configure(videoFmt, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
            inputSurface = videoCodec.createInputSurface()
            videoCodec.start()

            // Optional synchronous microphone capture + AAC-LC encoding
            if (wantAudio) {
                runCatching {
                    val minBuf = AudioRecord.getMinBufferSize(
                        AUDIO_SAMPLE_RATE,
                        AudioFormat.CHANNEL_IN_MONO,
                        AudioFormat.ENCODING_PCM_16BIT
                    )
                    if (minBuf > 0) {
                        val recBufSize = (minBuf * 2).coerceAtLeast(4096)
                        val rec = AudioRecord(
                            MediaRecorder.AudioSource.VOICE_RECOGNITION,
                            AUDIO_SAMPLE_RATE,
                            AudioFormat.CHANNEL_IN_MONO,
                            AudioFormat.ENCODING_PCM_16BIT,
                            recBufSize
                        ).takeIf { it.state == AudioRecord.STATE_INITIALIZED }
                            ?: AudioRecord(
                                MediaRecorder.AudioSource.MIC,
                                AUDIO_SAMPLE_RATE,
                                AudioFormat.CHANNEL_IN_MONO,
                                AudioFormat.ENCODING_PCM_16BIT,
                                recBufSize
                            ).takeIf { it.state == AudioRecord.STATE_INITIALIZED }

                        if (rec != null) {
                            val aFmt = MediaFormat.createAudioFormat(
                                MediaFormat.MIMETYPE_AUDIO_AAC,
                                AUDIO_SAMPLE_RATE,
                                1
                            ).apply {
                                setInteger(MediaFormat.KEY_AAC_PROFILE, MediaCodecInfo.CodecProfileLevel.AACObjectLC)
                                setInteger(MediaFormat.KEY_BIT_RATE, 32_000)
                                setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, 8192)
                            }
                            val aCodec = MediaCodec.createEncoderByType(MediaFormat.MIMETYPE_AUDIO_AAC)
                            aCodec.configure(aFmt, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
                            aCodec.start()
                            audioRecord = rec
                            audioCodec = aCodec
                            audioEnabled = true
                        }
                    }
                }.onFailure { err ->
                    DiagLogger.log("diag_rec", "audio_init_fallback", mapOf("err" to (err.message ?: "init")))
                    runCatching { audioRecord?.release() }
                    runCatching { audioCodec?.release() }
                    audioRecord = null
                    audioCodec = null
                    audioEnabled = false
                }
            }

            muxer = MediaMuxer(outFile.absolutePath, MediaMuxer.OutputFormat.MUXER_OUTPUT_MPEG_4)

            // Launch microphone -> AAC + narration WAV thread if audio initialized cleanly
            if (audioEnabled && audioRecord != null && audioCodec != null) {
                val rec = audioRecord!!
                val aCodec = audioCodec!!
                audioThread = Thread({
                    val pcmReadBuf = ByteArray(2048)
                    val narrationPcm = ByteArrayOutputStream(64 * 1024)
                    val aInfo = MediaCodec.BufferInfo()
                    var lastAudioPtsUs = -1L
                    var speechFrames = 0
                    var totalPcmBytes = 0

                    fun drainAudio(endOfStream: Boolean) {
                        val deadline = System.currentTimeMillis() + if (endOfStream) 1200L else 20L
                        while (true) {
                            val outIdx = aCodec.dequeueOutputBuffer(aInfo, if (endOfStream) 15_000L else 0L)
                            when {
                                outIdx == MediaCodec.INFO_TRY_AGAIN_LATER -> {
                                    if (!endOfStream || System.currentTimeMillis() > deadline) break
                                }
                                outIdx == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED -> {
                                    synchronized(muxLock) {
                                        if (audioTrackIndex < 0 && audioEnabled) {
                                            audioTrackIndex = muxer?.addTrack(aCodec.outputFormat) ?: -1
                                            startMuxerIfReadyLocked(forceVideoOnly = false)
                                        }
                                    }
                                }
                                outIdx >= 0 -> {
                                    val encoded = aCodec.getOutputBuffer(outIdx)
                                    if (encoded != null) {
                                        if ((aInfo.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG) != 0) {
                                            aInfo.size = 0
                                        }
                                        if (aInfo.size > 0) {
                                            val pts = aInfo.presentationTimeUs.coerceAtLeast(lastAudioPtsUs + 1_000L)
                                            aInfo.presentationTimeUs = pts
                                            lastAudioPtsUs = pts
                                            writeOrQueueSample(isVideo = false, buf = encoded, info = aInfo)
                                        }
                                    }
                                    aCodec.releaseOutputBuffer(outIdx, false)
                                    if ((aInfo.flags and MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0) break
                                }
                            }
                        }
                    }

                    try {
                        rec.startRecording()
                        while (running.get()) {
                            val read = rec.read(pcmReadBuf, 0, pcmReadBuf.size)
                            if (read <= 0) continue

                            // Keep a capped copy for automatic ASR transcription when speech energy is detected
                            if (totalPcmBytes + read <= MAX_NARRATION_PCM_BYTES) {
                                narrationPcm.write(pcmReadBuf, 0, read)
                                totalPcmBytes += read
                            }
                            if (chunkRms(pcmReadBuf, read) > SPEECH_RMS_THRESHOLD) {
                                speechFrames++
                            }

                            val inIdx = aCodec.dequeueInputBuffer(15_000L)
                            if (inIdx >= 0) {
                                val inBuf = aCodec.getInputBuffer(inIdx)
                                if (inBuf != null) {
                                    inBuf.clear()
                                    val toWrite = read.coerceAtMost(inBuf.remaining())
                                    inBuf.put(pcmReadBuf, 0, toWrite)
                                    val ptsUs = ((System.nanoTime() - startNano) / 1000L).coerceAtLeast(0L)
                                    aCodec.queueInputBuffer(inIdx, 0, toWrite, ptsUs, 0)
                                }
                            }
                            drainAudio(endOfStream = false)
                        }

                        // Signal audio EOS
                        val eosIdx = aCodec.dequeueInputBuffer(50_000L)
                        if (eosIdx >= 0) {
                            val ptsUs = ((System.nanoTime() - startNano) / 1000L).coerceAtLeast(0L)
                            aCodec.queueInputBuffer(eosIdx, 0, 0, ptsUs, MediaCodec.BUFFER_FLAG_END_OF_STREAM)
                        }
                        drainAudio(endOfStream = true)

                        // Save WAV if user actually spoke (> ~0.4s voiced energy)
                        if (speechFrames >= 5 && narrationPcm.size() >= 6400) {
                            capturedNarrationWav = wrapPcmAsWav(narrationPcm.toByteArray(), AUDIO_SAMPLE_RATE)
                        }
                    } catch (t: Throwable) {
                        DiagLogger.log("diag_rec", "audio_loop_err", mapOf("err" to (t.message ?: t.javaClass.simpleName)))
                    } finally {
                        runCatching { rec.stop() }
                    }
                }, "VisorScreenReportAudio").apply { start() }
            }

            val vInfo = MediaCodec.BufferInfo()
            var lastVideoPtsUs = -1L
            var lastReportedSec = -1
            var frameCount = 0

            fun drainVideo(endOfStream: Boolean) {
                val c = videoCodec ?: return
                if (endOfStream) {
                    runCatching { c.signalEndOfInputStream() }
                }
                val deadline = System.currentTimeMillis() + if (endOfStream) 1800L else 40L
                while (true) {
                    val outIdx = c.dequeueOutputBuffer(vInfo, if (endOfStream) 20_000L else 0L)
                    when {
                        outIdx == MediaCodec.INFO_TRY_AGAIN_LATER -> {
                            if (!endOfStream || System.currentTimeMillis() > deadline) break
                        }
                        outIdx == MediaCodec.INFO_OUTPUT_FORMAT_CHANGED -> {
                            synchronized(muxLock) {
                                if (videoTrackIndex < 0) {
                                    videoTrackIndex = muxer?.addTrack(c.outputFormat) ?: -1
                                    startMuxerIfReadyLocked(forceVideoOnly = false)
                                }
                            }
                        }
                        outIdx >= 0 -> {
                            val encoded = c.getOutputBuffer(outIdx)
                            if (encoded != null) {
                                if ((vInfo.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG) != 0) {
                                    vInfo.size = 0
                                }
                                if (vInfo.size > 0) {
                                    val nowUs = ((System.nanoTime() - startNano) / 1000L)
                                        .coerceAtLeast(lastVideoPtsUs + 16_000L)
                                    vInfo.presentationTimeUs = nowUs
                                    lastVideoPtsUs = nowUs
                                    writeOrQueueSample(isVideo = true, buf = encoded, info = vInfo)
                                }
                            }
                            c.releaseOutputBuffer(outIdx, false)
                            if ((vInfo.flags and MediaCodec.BUFFER_FLAG_END_OF_STREAM) != 0) {
                                break
                            }
                        }
                    }
                }
            }

            while (running.get()) {
                val tickStart = System.currentTimeMillis()
                val elapsedSec = ((tickStart - startMs) / 1000L).toInt()
                if (elapsedSec != lastReportedSec) {
                    lastReportedSec = elapsedSec
                    onElapsedSec(elapsedSec)
                }
                if (elapsedSec >= MAX_DURATION_SEC) {
                    running.set(false)
                    onAutoStopped()
                    break
                }

                // Fallback: if audio track fails to emit format within 2s, start muxer with video only
                if (!muxerStarted && elapsedSec >= 2) {
                    synchronized(muxLock) {
                        startMuxerIfReadyLocked(forceVideoOnly = true)
                    }
                }

                val act = activityRef.get()
                val captured = captureWindowFrame(act, scratchBmp, copyHandler)
                if (captured) {
                    frameCount++
                    if (frameCount == 1 || frameCount % 12 == 0) {
                        lastThumbnail = runCatching { scratchBmp.copy(Bitmap.Config.ARGB_8888, false) }.getOrNull()
                            ?: lastThumbnail
                    }
                    runCatching {
                        val canvas: Canvas = inputSurface.lockCanvas(null)
                        canvas.drawColor(Color.BLACK)
                        canvas.drawBitmap(scratchBmp, null, dstRect, paint)
                        inputSurface.unlockCanvasAndPost(canvas)
                    }
                }

                drainVideo(endOfStream = false)

                val spent = System.currentTimeMillis() - tickStart
                val sleepMs = (FRAME_INTERVAL_MS - spent).coerceAtLeast(25L)
                if (running.get()) {
                    try {
                        Thread.sleep(sleepMs)
                    } catch (_: InterruptedException) {
                        break
                    }
                }
            }

            if (frameCount > 0) {
                lastThumbnail = runCatching { scratchBmp.copy(Bitmap.Config.ARGB_8888, false) }.getOrNull()
                    ?: lastThumbnail
                drainVideo(endOfStream = true)
            }

            // Wait for audio thread to finish draining before finalizing muxer
            runCatching { audioThread?.join(2000L) }
            synchronized(muxLock) {
                if (!muxerStarted && videoTrackIndex >= 0) {
                    startMuxerIfReadyLocked(forceVideoOnly = true)
                }
            }
        } catch (t: Throwable) {
            recorderError = t.message ?: t.javaClass.simpleName
            DiagLogger.log("diag_rec", "error", mapOf("err" to recorderError))
        } finally {
            running.set(false)
            runCatching { audioThread?.join(1500L) }
            runCatching { audioRecord?.release() }
            runCatching { audioCodec?.stop() }
            runCatching { audioCodec?.release() }
            runCatching { videoCodec?.stop() }
            runCatching { videoCodec?.release() }
            runCatching { inputSurface?.release() }
            synchronized(muxLock) {
                if (muxerStarted) {
                    runCatching { muxer?.stop() }
                }
                runCatching { muxer?.release() }
            }
            runCatching { scratchBmp.recycle() }
        }
    }

    private fun captureWindowFrame(activity: Activity?, target: Bitmap, handler: Handler): Boolean {
        val win = activity?.window ?: return false
        val decor = win.decorView
        if (decor.width <= 0 || decor.height <= 0 || activity.isFinishing || activity.isDestroyed) {
            return false
        }
        val latch = CountDownLatch(1)
        var ok = false
        runCatching {
            PixelCopy.request(
                win,
                target,
                { code ->
                    ok = (code == PixelCopy.SUCCESS)
                    latch.countDown()
                },
                handler
            )
        }.onFailure {
            latch.countDown()
        }
        runCatching { latch.await(150L, TimeUnit.MILLISECONDS) }
        return ok
    }

    private fun encodeJpegB64(bmp: Bitmap): String = runCatching {
        val out = ByteArrayOutputStream()
        bmp.compress(Bitmap.CompressFormat.JPEG, 70, out)
        Base64.encodeToString(out.toByteArray(), Base64.NO_WRAP)
    }.getOrDefault("")

    private fun chunkRms(pcm: ByteArray, length: Int): Double {
        var sum = 0.0
        val samples = length / 2
        if (samples <= 0) return 0.0
        var i = 0
        while (i + 1 < length) {
            val lo = pcm[i].toInt() and 0xFF
            val hi = pcm[i + 1].toInt()
            val sample = (hi shl 8) or lo
            sum += sample.toDouble() * sample.toDouble()
            i += 2
        }
        return sqrt(sum / samples)
    }

    private fun wrapPcmAsWav(pcm: ByteArray, sampleRate: Int): ByteArray {
        val channels = 1
        val bitsPerSample = 16
        val byteRate = sampleRate * channels * bitsPerSample / 8
        val blockAlign = channels * bitsPerSample / 8
        val dataSize = pcm.size
        val totalSize = 36 + dataSize
        val header = ByteBuffer.allocate(44).order(ByteOrder.LITTLE_ENDIAN).apply {
            put("RIFF".toByteArray(Charsets.US_ASCII))
            putInt(totalSize)
            put("WAVE".toByteArray(Charsets.US_ASCII))
            put("fmt ".toByteArray(Charsets.US_ASCII))
            putInt(16)
            putShort(1)
            putShort(channels.toShort())
            putInt(sampleRate)
            putInt(byteRate)
            putShort(blockAlign.toShort())
            putShort(bitsPerSample.toShort())
            put("data".toByteArray(Charsets.US_ASCII))
            putInt(dataSize)
        }.array()
        return ByteArray(44 + dataSize).also { out ->
            System.arraycopy(header, 0, out, 0, 44)
            System.arraycopy(pcm, 0, out, 44, dataSize)
        }
    }

    companion object {
        private const val FRAME_INTERVAL_MS = 166L // ~6 FPS
        private const val MAX_DURATION_SEC = 90
        private const val AUDIO_SAMPLE_RATE = 16_000
        private const val MAX_NARRATION_PCM_BYTES = AUDIO_SAMPLE_RATE * 2 * 60 // 60s @ 16kHz 16-bit mono (~1.92MB)
        private const val SPEECH_RMS_THRESHOLD = 420.0
    }
}

/**
 * Captures the latest process-scoped Android logcat lines (no extra permissions needed on Android)
 * and redacts any Bearer tokens before uploading to the diagnostics server.
 */
suspend fun captureAppLogcatTail(maxLines: Int = 220): String = withContext(Dispatchers.IO) {
    runCatching {
        val proc = ProcessBuilder("logcat", "-d", "-v", "time", "-t", maxLines.toString())
            .redirectErrorStream(true)
            .start()
        val raw = proc.inputStream.bufferedReader().use { it.readText() }
        runCatching { proc.waitFor(2L, TimeUnit.SECONDS) }
        val sanitized = raw.replace(Regex("Bearer\\s+[A-Za-z0-9_\\-\\.]+"), "Bearer ***")
        if (sanitized.length > 48_000) sanitized.takeLast(48_000) else sanitized
    }.getOrDefault("")
}
