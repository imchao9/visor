package com.visor.app.ui

import android.annotation.SuppressLint
import android.content.Context
import android.media.AudioAttributes
import android.media.AudioFormat
import android.media.AudioManager
import android.media.AudioRecord
import android.media.MediaRecorder
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.speech.tts.TextToSpeech
import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.Locale
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.math.abs
import kotlin.math.min
import kotlin.math.sqrt

/**
 * True continuous, uninterrupted Android AudioRecord voice recorder + Chinese TTS engine.
 *
 * Unlike Android SpeechRecognizer (which forcefully stops after ~1.5-5s of silence),
 * AudioRecord streams raw 16kHz 16-bit mono PCM continuously for minutes without EVER cutting off,
 * then packs a standard WAV file for sub-second server-side SenseVoiceSmall transcription!
 */
class VoiceController(
    private val context: Context,
    private val onListeningChanged: (Boolean) -> Unit,
    private val onVolumeChanged: (Float) -> Unit,
    private val onAudioCaptured: (ByteArray) -> Unit,
    private val onError: (String) -> Unit
) {
    private val mainHandler = Handler(Looper.getMainLooper())
    private val recording = AtomicBoolean(false)
    private var recordThread: Thread? = null
    @Volatile
    private var activeAudioRecord: AudioRecord? = null
    private var tts: TextToSpeech? = null
    private var ttsReady = false

    @Volatile
    private var cancelRequested = false

    init {
        tts = TextToSpeech(context.applicationContext) { status ->
            if (status == TextToSpeech.SUCCESS) {
                val engine = tts ?: return@TextToSpeech
                val res = engine.setLanguage(Locale.CHINA)
                ttsReady = res != TextToSpeech.LANG_MISSING_DATA && res != TextToSpeech.LANG_NOT_SUPPORTED
                if (!ttsReady) {
                    engine.language = Locale.getDefault()
                    ttsReady = true
                }
                engine.setSpeechRate(1.04f)
                runCatching {
                    engine.setAudioAttributes(
                        AudioAttributes.Builder()
                            .setUsage(AudioAttributes.USAGE_MEDIA)
                            .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
                            .build()
                    )
                }
            }
        }
    }

    @SuppressLint("MissingPermission")
    fun startListening() {
        if (recording.get()) return
        stopSpeaking()
        cancelRequested = false

        val sampleRate = 16000
        val channelCfg = AudioFormat.CHANNEL_IN_MONO
        val encoding = AudioFormat.ENCODING_PCM_16BIT
        val minBuf = AudioRecord.getMinBufferSize(sampleRate, channelCfg, encoding)
        if (minBuf <= 0) {
            onError("无法初始化麦克风录音缓冲区")
            return
        }
        val bufSize = (minBuf * 2).coerceAtLeast(6400)

        val audioRecord = runCatching {
            AudioRecord(
                MediaRecorder.AudioSource.VOICE_RECOGNITION,
                sampleRate,
                channelCfg,
                encoding,
                bufSize
            )
        }.getOrNull()

        if (audioRecord == null || audioRecord.state != AudioRecord.STATE_INITIALIZED) {
            runCatching { audioRecord?.release() }
            onError("麦克风启动失败，请检查录音权限")
            return
        }

        activeAudioRecord = audioRecord
        recording.set(true)
        mainHandler.post { onListeningChanged(true) }

        recordThread = Thread({
            val pcmOut = ByteArrayOutputStream(sampleRate * 2 * 10)
            val shortBuf = ShortArray(1600) // 100ms chunks at 16kHz
            val byteBuf = ByteArray(shortBuf.size * 2)
            var readError = false
            try {
                audioRecord.startRecording()
                while (recording.get()) {
                    val read = audioRecord.read(shortBuf, 0, shortBuf.size)
                    if (read > 0) {
                        var sumSq = 0.0
                        for (i in 0 until read) {
                            val s = shortBuf[i].toInt()
                            sumSq += (s * s).toDouble()
                            byteBuf[i * 2] = (s and 0xFF).toByte()
                            byteBuf[i * 2 + 1] = ((s shr 8) and 0xFF).toByte()
                        }
                        pcmOut.write(byteBuf, 0, read * 2)
                        val rms = sqrt(sumSq / read.toDouble())
                        val norm = ((rms / 4500.0).toFloat()).coerceIn(0f, 1f)
                        mainHandler.post { onVolumeChanged(norm) }
                    } else if (read < 0) {
                        // Hardware/focus error — exit loop cleanly instead of hanging forever
                        if (recording.get()) {
                            readError = true
                            recording.set(false)
                        }
                        break
                    }
                    // Safety cap at 5 minutes (9.6MB PCM)
                    if (pcmOut.size() >= sampleRate * 2 * 300) {
                        recording.set(false)
                    }
                }
            } catch (e: Exception) {
                if (!cancelRequested && recording.get()) {
                    readError = true
                    mainHandler.post { onError("录音异常：${e.message}") }
                }
            } finally {
                recording.set(false)
                if (activeAudioRecord === audioRecord) {
                    activeAudioRecord = null
                }
                runCatching { audioRecord.stop() }
                runCatching { audioRecord.release() }
                mainHandler.post {
                    onListeningChanged(false)
                    onVolumeChanged(0f)
                }
                if (!cancelRequested) {
                    val pcm = pcmOut.toByteArray()
                    if (pcm.size >= sampleRate / 2) { // >= 0.25s
                        val wav = wrapPcmAsWav(pcm, sampleRate, 1, 16)
                        mainHandler.post { onAudioCaptured(wav) }
                    } else if (readError) {
                        mainHandler.post { onError("麦克风读取被中断，请重试") }
                    } else {
                        mainHandler.post { onError("录音时间太短，请再试一次") }
                    }
                }
            }
        }, "VisorAudioRecord").apply { start() }
    }

    fun stopAndFinish() {
        cancelRequested = false
        val wasRecording = recording.getAndSet(false)
        // Immediately stop AudioRecord so any blocking read() unblocks in 0ms
        runCatching { activeAudioRecord?.stop() }
        if (wasRecording) {
            mainHandler.post {
                onListeningChanged(false)
                onVolumeChanged(0f)
            }
        }
    }

    fun cancelListening() {
        cancelRequested = true
        val wasRecording = recording.getAndSet(false)
        runCatching { activeAudioRecord?.stop() }
        if (wasRecording) {
            mainHandler.post {
                onListeningChanged(false)
                onVolumeChanged(0f)
            }
        }
    }

    fun speak(text: String) {
        val clean = text.trim()
        if (clean.isBlank() || !ttsReady) return
        val params = Bundle().apply {
            putFloat(TextToSpeech.Engine.KEY_PARAM_VOLUME, 1.0f)
            putInt(TextToSpeech.Engine.KEY_PARAM_STREAM, AudioManager.STREAM_MUSIC)
        }
        runCatching {
            tts?.speak(clean, TextToSpeech.QUEUE_FLUSH, params, "visor_${System.currentTimeMillis()}")
        }
    }

    fun stopSpeaking() {
        runCatching { tts?.stop() }
    }

    fun destroy() {
        cancelRequested = true
        recording.set(false)
        runCatching { activeAudioRecord?.stop() }
        activeAudioRecord = null
        runCatching {
            tts?.stop()
            tts?.shutdown()
        }
        tts = null
    }

    private fun wrapPcmAsWav(pcmData: ByteArray, sampleRate: Int, channels: Int, bitsPerSample: Int): ByteArray {
        val sampleCount = pcmData.size / 2
        val normalized = pcmData.copyOf()
        if (sampleCount > 0) {
            var peak = 0
            for (i in 0 until sampleCount) {
                val lo = normalized[i * 2].toInt() and 0xFF
                val hi = normalized[i * 2 + 1].toInt()
                val s = (hi shl 8) or lo
                val a = abs(s)
                if (a > peak) peak = a
            }
            if (peak in 180..18000) {
                val gain = min(24000.0 / peak.toDouble(), 5.0)
                for (i in 0 until sampleCount) {
                    val lo = normalized[i * 2].toInt() and 0xFF
                    val hi = normalized[i * 2 + 1].toInt()
                    val s = (hi shl 8) or lo
                    val boosted = (s * gain).toInt().coerceIn(-32767, 32767)
                    normalized[i * 2] = (boosted and 0xFF).toByte()
                    normalized[i * 2 + 1] = ((boosted shr 8) and 0xFF).toByte()
                }
            }
        }
        val byteRate = sampleRate * channels * bitsPerSample / 8
        val blockAlign = channels * bitsPerSample / 8
        val totalDataLen = normalized.size + 36
        val header = ByteBuffer.allocate(44).order(ByteOrder.LITTLE_ENDIAN)
        header.put("RIFF".toByteArray(Charsets.US_ASCII))
        header.putInt(totalDataLen)
        header.put("WAVE".toByteArray(Charsets.US_ASCII))
        header.put("fmt ".toByteArray(Charsets.US_ASCII))
        header.putInt(16) // PCM fmt chunk size
        header.putShort(1) // AudioFormat = 1 (PCM)
        header.putShort(channels.toShort())
        header.putInt(sampleRate)
        header.putInt(byteRate)
        header.putShort(blockAlign.toShort())
        header.putShort(bitsPerSample.toShort())
        header.put("data".toByteArray(Charsets.US_ASCII))
        header.putInt(normalized.size)

        val out = ByteArray(44 + normalized.size)
        System.arraycopy(header.array(), 0, out, 0, 44)
        System.arraycopy(normalized, 0, out, 44, normalized.size)
        return out
    }
}
