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
import android.speech.tts.UtteranceProgressListener
import com.visor.app.data.DiagLogger
import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.Locale
import java.util.concurrent.atomic.AtomicBoolean
import kotlin.math.abs
import kotlin.math.max
import kotlin.math.min
import kotlin.math.sqrt

enum class LivePhase {
    IDLE,
    LISTENING,
    USER_SPEAKING,
    THINKING,
    AI_SPEAKING,
    MUTED
}

/**
 * Hands-free full-duplex-like Voice Live Engine:
 * - Adaptive energy VAD with hardware AEC (VOICE_COMMUNICATION) + 500ms pre-roll buffer
 * - Automatically detects speech start & 1.15s end-of-speech pause -> emits WAV for SenseVoiceSmall
 * - Built-in Chinese TTS with UtteranceProgressListener -> auto-resumes listening after speaking
 * - Supports instant 1-tap barge-in (interrupt AI speech and listen immediately)
 */
class VoiceLiveEngine(
    private val context: Context,
    private val onPhaseChanged: (LivePhase) -> Unit,
    private val onVolumeChanged: (Float) -> Unit,
    private val onUtteranceCaptured: (ByteArray) -> Unit,
    private val onError: (String) -> Unit
) {
    private val mainHandler = Handler(Looper.getMainLooper())
    private val active = AtomicBoolean(false)
    private val listening = AtomicBoolean(false)
    private val muted = AtomicBoolean(false)
    private val forceFlush = AtomicBoolean(false)
    private val destroyed = AtomicBoolean(false)

    private var vadThread: Thread? = null
    private var tts: TextToSpeech? = null
    @Volatile
    private var ttsReady = false
    @Volatile
    private var pendingSpeakText: String? = null
    @Volatile
    private var curPhase: LivePhase = LivePhase.IDLE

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
                engine.setPitch(1.0f)
                // Prefer highest-quality installed Chinese voice
                runCatching {
                    val bestZh = engine.voices
                        ?.filter { v ->
                            v.locale.language.equals("zh", ignoreCase = true) &&
                                !v.isNetworkConnectionRequired
                        }
                        ?.maxByOrNull { it.quality }
                    if (bestZh != null) {
                        engine.voice = bestZh
                    }
                }
                // Use USAGE_MEDIA (STREAM_MUSIC) so Voice Live plays loud & clear on the main speaker
                // instead of quiet earpiece/assistant streams!
                runCatching {
                    engine.setAudioAttributes(
                        AudioAttributes.Builder()
                            .setUsage(AudioAttributes.USAGE_MEDIA)
                            .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH)
                            .build()
                    )
                }
                engine.setOnUtteranceProgressListener(object : UtteranceProgressListener() {
                    override fun onStart(utteranceId: String?) {
                        setPhase(LivePhase.AI_SPEAKING)
                    }

                    override fun onDone(utteranceId: String?) {
                        onTtsFinished()
                    }

                    @Deprecated("Deprecated in Java")
                    override fun onError(utteranceId: String?) {
                        onTtsFinished()
                    }

                    override fun onError(utteranceId: String?, errorCode: Int) {
                        onTtsFinished()
                    }
                })
                pendingSpeakText?.let { queued ->
                    pendingSpeakText = null
                    mainHandler.post { speak(queued) }
                }
            } else {
                DiagLogger.log("live", "tts_init_failed", mapOf("status" to status))
            }
        }
    }

    private fun setPhase(p: LivePhase) {
        curPhase = p
        mainHandler.post { onPhaseChanged(p) }
    }

    private fun onTtsFinished() {
        if (destroyed.get() || !active.get()) return
        // Small echo tail guard before reopening microphone
        mainHandler.postDelayed({
            if (!destroyed.get() && active.get() && !muted.get() && curPhase == LivePhase.AI_SPEAKING) {
                startListeningLoop()
            } else if (!destroyed.get() && active.get() && muted.get()) {
                setPhase(LivePhase.MUTED)
            }
        }, 220L)
    }

    fun startSession(welcomeSpeech: String? = null) {
        if (destroyed.get()) return
        active.set(true)
        muted.set(false)
        DiagLogger.log("live", "session_start")
        if (!welcomeSpeech.isNullOrBlank()) {
            speak(welcomeSpeech)
        } else {
            startListeningLoop()
        }
    }

    fun setThinking() {
        stopListeningLoop()
        setPhase(LivePhase.THINKING)
    }

    fun resumeListeningAfterTurn() {
        if (destroyed.get() || !active.get()) return
        if (muted.get()) {
            setPhase(LivePhase.MUTED)
        } else if (curPhase != LivePhase.AI_SPEAKING) {
            startListeningLoop()
        }
    }

    fun speak(text: String) {
        if (destroyed.get() || !active.get()) return
        val clean = text.trim()
        if (clean.isBlank()) {
            resumeListeningAfterTurn()
            return
        }
        stopListeningLoop()
        if (!ttsReady) {
            pendingSpeakText = clean
            setPhase(LivePhase.AI_SPEAKING)
            // Fallback in case TTS never initializes on device
            mainHandler.postDelayed({
                if (pendingSpeakText == clean && curPhase == LivePhase.AI_SPEAKING) {
                    pendingSpeakText = null
                    resumeListeningAfterTurn()
                }
            }, 3500L)
            return
        }
        setPhase(LivePhase.AI_SPEAKING)
        // Ensure loudspeaker media mode (never stuck in quiet telephony/earpiece mode)
        runCatching {
            val am = context.getSystemService(Context.AUDIO_SERVICE) as? AudioManager
            if (am != null && am.mode != AudioManager.MODE_NORMAL) {
                am.mode = AudioManager.MODE_NORMAL
            }
        }
        val uid = "live_${System.currentTimeMillis()}"
        val params = Bundle().apply {
            putFloat(TextToSpeech.Engine.KEY_PARAM_VOLUME, 1.0f)
            putInt(TextToSpeech.Engine.KEY_PARAM_STREAM, AudioManager.STREAM_MUSIC)
        }
        val rc = runCatching {
            tts?.speak(clean, TextToSpeech.QUEUE_FLUSH, params, uid)
        }.getOrNull()
        if (rc != TextToSpeech.SUCCESS) {
            DiagLogger.log("live", "tts_speak_failed", mapOf("rc" to rc))
            resumeListeningAfterTurn()
        }
    }

    /** Instant barge-in: stop AI speaking and begin listening immediately. */
    fun interruptAndListen() {
        if (destroyed.get() || !active.get()) return
        pendingSpeakText = null
        runCatching { tts?.stop() }
        muted.set(false)
        startListeningLoop()
    }

    /** If user is currently speaking, flush immediately without waiting for silence timeout. */
    fun forceFinishUtterance() {
        if (listening.get()) {
            forceFlush.set(true)
        }
    }

    fun setMuted(isMuted: Boolean) {
        muted.set(isMuted)
        if (isMuted) {
            stopListeningLoop()
            if (curPhase != LivePhase.AI_SPEAKING && curPhase != LivePhase.THINKING) {
                setPhase(LivePhase.MUTED)
            }
        } else if (active.get() && curPhase != LivePhase.AI_SPEAKING && curPhase != LivePhase.THINKING) {
            startListeningLoop()
        }
    }

    fun stopSession() {
        active.set(false)
        pendingSpeakText = null
        stopListeningLoop()
        runCatching { tts?.stop() }
        setPhase(LivePhase.IDLE)
        DiagLogger.log("live", "session_stop")
    }

    fun destroy() {
        destroyed.set(true)
        stopSession()
        runCatching {
            tts?.stop()
            tts?.shutdown()
        }
        tts = null
    }

    private fun stopListeningLoop() {
        listening.set(false)
        forceFlush.set(false)
        runCatching { vadThread?.interrupt() }
        vadThread = null
        mainHandler.post { onVolumeChanged(0f) }
    }

    @SuppressLint("MissingPermission")
    private fun startListeningLoop() {
        if (destroyed.get() || !active.get() || muted.get()) return
        if (listening.get()) return

        val sampleRate = 16000
        val channelCfg = AudioFormat.CHANNEL_IN_MONO
        val encoding = AudioFormat.ENCODING_PCM_16BIT
        val minBuf = AudioRecord.getMinBufferSize(sampleRate, channelCfg, encoding)
        if (minBuf <= 0) {
            onError("无法初始化麦克风缓冲区")
            return
        }
        val bufSize = (minBuf * 2).coerceAtLeast(6400)

        // Use VOICE_RECOGNITION (full-bandwidth 16kHz speech, no VoIP muffling & no speaker ducking!).
        // Because Voice Live pauses mic during AI TTS playback, telephony VOICE_COMMUNICATION is unnecessary
        // and was hurting both speaker loudness and SenseVoiceSmall recognition accuracy.
        val audioRecord = runCatching {
            AudioRecord(
                MediaRecorder.AudioSource.VOICE_RECOGNITION,
                sampleRate,
                channelCfg,
                encoding,
                bufSize
            )
        }.getOrNull() ?: runCatching {
            AudioRecord(
                MediaRecorder.AudioSource.MIC,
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

        listening.set(true)
        forceFlush.set(false)
        setPhase(LivePhase.LISTENING)

        vadThread = Thread({
            val chunkSamples = 960 // 60ms chunks at 16kHz -> snappy VAD response!
            val shortBuf = ShortArray(chunkSamples)
            val byteBuf = ByteArray(chunkSamples * 2)

            // 600ms pre-roll ring buffer (10 chunks of 60ms) so first syllable is never cut off
            val preRoll = ArrayDeque<ByteArray>(12)
            val speechOut = ByteArrayOutputStream(sampleRate * 2 * 8)

            var noiseFloor = 140.0
            var speechActive = false
            var speechStartMs = 0L
            var consecutiveVoiceChunks = 0
            var silenceMs = 0L
            var capturedWav: ByteArray? = null

            try {
                audioRecord.startRecording()
                while (listening.get() && active.get() && !muted.get() && !destroyed.get()) {
                    val read = audioRecord.read(shortBuf, 0, shortBuf.size)
                    if (read <= 0) continue

                    var sumSq = 0.0
                    for (i in 0 until read) {
                        val s = shortBuf[i].toInt()
                        sumSq += (s * s).toDouble()
                        byteBuf[i * 2] = (s and 0xFF).toByte()
                        byteBuf[i * 2 + 1] = ((s shr 8) and 0xFF).toByte()
                    }
                    val rms = sqrt(sumSq / read.toDouble())
                    val normVol = ((rms / 3000.0).toFloat()).coerceIn(0f, 1f)
                    mainHandler.post { onVolumeChanged(normVol) }

                    val chunkCopy = byteBuf.copyOf(read * 2)
                    val chunkMs = (read * 1000L) / sampleRate
                    val startThresh = max(noiseFloor * 2.2, 260.0).coerceAtMost(2000.0)
                    val keepThresh = max(noiseFloor * 1.5, 180.0).coerceAtMost(1400.0)

                    if (!speechActive) {
                        // Update adaptive ambient noise floor slowly when quiet
                        if (rms < startThresh) {
                            noiseFloor = noiseFloor * 0.92 + rms * 0.08
                        }
                        if (preRoll.size >= 10) preRoll.removeFirst()
                        preRoll.addLast(chunkCopy)

                        if (rms >= startThresh) {
                            consecutiveVoiceChunks++
                            if (consecutiveVoiceChunks >= 2) {
                                speechActive = true
                                speechStartMs = System.currentTimeMillis()
                                silenceMs = 0L
                                speechOut.reset()
                                for (p in preRoll) speechOut.write(p)
                                preRoll.clear()
                                setPhase(LivePhase.USER_SPEAKING)
                            }
                        } else {
                            consecutiveVoiceChunks = 0
                        }
                    } else {
                        speechOut.write(chunkCopy)
                        val spokenDuration = System.currentTimeMillis() - speechStartMs
                        if (rms >= keepThresh) {
                            silenceMs = 0L
                        } else {
                            silenceMs += chunkMs
                        }

                        val endBySilence = silenceMs >= 1250L && spokenDuration >= 360L
                        val endByForce = forceFlush.getAndSet(false) && spokenDuration >= 250L
                        val endByCap = spokenDuration >= 45_000L

                        if (endBySilence || endByForce || endByCap) {
                            val pcm = speechOut.toByteArray()
                            if (pcm.size >= sampleRate) { // >= 0.5s total including pre-roll
                                capturedWav = wrapPcmAsWav(pcm, sampleRate, 1, 16)
                                listening.set(false)
                                break
                            } else {
                                // Too short (accidental click/cough) -> reset silently and keep listening!
                                speechActive = false
                                consecutiveVoiceChunks = 0
                                silenceMs = 0L
                                speechOut.reset()
                                setPhase(LivePhase.LISTENING)
                            }
                        }
                    }
                }
            } catch (e: Exception) {
                if (active.get() && !destroyed.get()) {
                    mainHandler.post { onError("语音监听异常：${e.message}") }
                }
            } finally {
                runCatching { audioRecord.stop() }
                runCatching { audioRecord.release() }
                listening.set(false)
                mainHandler.post { onVolumeChanged(0f) }

                val wav = capturedWav
                if (wav != null && active.get() && !destroyed.get()) {
                    setPhase(LivePhase.THINKING)
                    mainHandler.post { onUtteranceCaptured(wav) }
                }
            }
        }, "VisorVoiceLiveVAD").apply { start() }
    }

    private fun wrapPcmAsWav(pcmData: ByteArray, sampleRate: Int, channels: Int, bitsPerSample: Int): ByteArray {
        // Normalize soft speech peak so ASR receives crisp, clear loudness without clipping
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
        header.putInt(16)
        header.putShort(1)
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
