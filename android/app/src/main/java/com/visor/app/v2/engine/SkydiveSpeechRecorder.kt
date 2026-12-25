package com.visor.app.v2.engine

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaRecorder
import android.media.audiofx.AcousticEchoCanceler
import android.media.audiofx.NoiseSuppressor
import androidx.core.content.ContextCompat
import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.math.sqrt

/**
 * Lightweight 16kHz mono PCM16 + hardware AEC voice recorder producing standard WAV bytes
 * for direct speech-to-Skydive transcription (works out-of-the-box without Mac virtual audio drivers).
 */
internal class SkydiveSpeechRecorder(
    private val context: Context,
    private val onAmplitude: (Float) -> Unit
) {
    private val recording = AtomicBoolean(false)
    private var worker: Thread? = null
    private val pcmBuffer = ByteArrayOutputStream()
    private val bufferLock = Any()

    fun isRecording(): Boolean = recording.get()

    fun start(): Boolean {
        if (ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) !=
            PackageManager.PERMISSION_GRANTED
        ) {
            return false
        }
        if (!recording.compareAndSet(false, true)) return true
        synchronized(bufferLock) { pcmBuffer.reset() }

        val minBuf = AudioRecord.getMinBufferSize(
            SAMPLE_RATE,
            AudioFormat.CHANNEL_IN_MONO,
            AudioFormat.ENCODING_PCM_16BIT
        ).coerceAtLeast(3200)

        val record = try {
            AudioRecord(
                MediaRecorder.AudioSource.VOICE_COMMUNICATION,
                SAMPLE_RATE,
                AudioFormat.CHANNEL_IN_MONO,
                AudioFormat.ENCODING_PCM_16BIT,
                minBuf * 2
            )
        } catch (_: SecurityException) {
            recording.set(false)
            return false
        } catch (_: IllegalArgumentException) {
            recording.set(false)
            return false
        }

        if (record.state != AudioRecord.STATE_INITIALIZED) {
            record.release()
            recording.set(false)
            return false
        }

        val aec = runCatching {
            if (AcousticEchoCanceler.isAvailable()) {
                AcousticEchoCanceler.create(record.audioSessionId)?.apply { enabled = true }
            } else null
        }.getOrNull()
        val ns = runCatching {
            if (NoiseSuppressor.isAvailable()) {
                NoiseSuppressor.create(record.audioSessionId)?.apply { enabled = true }
            } else null
        }.getOrNull()

        worker = Thread({
            val chunk = ShortArray(320) // 20ms at 16kHz
            val bytes = ByteArray(chunk.size * 2)
            var smooth = 0f
            try {
                record.startRecording()
                while (recording.get()) {
                    val n = record.read(chunk, 0, chunk.size)
                    if (n <= 0) continue
                    var sumSq = 0.0
                    for (i in 0 until n) {
                        val s = chunk[i].toInt()
                        sumSq += s * s
                        bytes[i * 2] = (s and 0xFF).toByte()
                        bytes[i * 2 + 1] = ((s ushr 8) and 0xFF).toByte()
                    }
                    synchronized(bufferLock) {
                        if (pcmBuffer.size() < MAX_PCM_BYTES) {
                            pcmBuffer.write(bytes, 0, n * 2)
                        }
                    }
                    val rms = sqrt(sumSq / n).toFloat() / 6500f
                    smooth = smooth * 0.55f + rms.coerceIn(0f, 1f) * 0.45f
                    onAmplitude(smooth)
                }
            } catch (_: Throwable) {
                // ignore stop races
            } finally {
                runCatching { record.stop() }
                runCatching { aec?.release() }
                runCatching { ns?.release() }
                runCatching { record.release() }
                onAmplitude(0f)
            }
        }, "visor-skydive-speech").apply {
            isDaemon = true
            start()
        }
        return true
    }

    fun stopAndBuildWav(): ByteArray? {
        if (!recording.compareAndSet(true, false)) return null
        runCatching { worker?.join(600L) }
        worker = null
        val pcm = synchronized(bufferLock) {
            val data = pcmBuffer.toByteArray()
            pcmBuffer.reset()
            data
        }
        // Require at least ~200ms of audio
        if (pcm.size < SAMPLE_RATE * 2 / 5) return null
        return wrapWav(pcm, SAMPLE_RATE, 1, 16)
    }

    fun cancel() {
        if (recording.compareAndSet(true, false)) {
            runCatching { worker?.join(300L) }
            worker = null
            synchronized(bufferLock) { pcmBuffer.reset() }
        }
    }

    companion object {
        private const val SAMPLE_RATE = 16000
        private const val MAX_PCM_BYTES = SAMPLE_RATE * 2 * 45 // 45 seconds max

        internal fun wrapWav(pcm: ByteArray, sampleRate: Int, channels: Int, bitsPerSample: Int): ByteArray {
            val byteRate = sampleRate * channels * bitsPerSample / 8
            val blockAlign = channels * bitsPerSample / 8
            val out = ByteBuffer.allocate(44 + pcm.size).order(ByteOrder.LITTLE_ENDIAN)
            out.put("RIFF".toByteArray())
            out.putInt(36 + pcm.size)
            out.put("WAVE".toByteArray())
            out.put("fmt ".toByteArray())
            out.putInt(16)
            out.putShort(1) // PCM
            out.putShort(channels.toShort())
            out.putInt(sampleRate)
            out.putInt(byteRate)
            out.putShort(blockAlign.toShort())
            out.putShort(bitsPerSample.toShort())
            out.put("data".toByteArray())
            out.putInt(pcm.size)
            out.put(pcm)
            return out.array()
        }
    }
}
