package com.visor.app.v2.engine

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaRecorder
import android.media.audiofx.AcousticEchoCanceler
import android.media.audiofx.NoiseSuppressor
import android.os.Process
import kotlin.math.sqrt

internal class SkydiveVoiceBridge(
    private val context: Context,
    private val token: String,
    private val control: (String) -> Unit,
    private val send: (ByteArray) -> Unit,
    private val report: (SkydiveVoiceState) -> Unit
) {
    @Volatile private var worker: Thread? = null
    private var sequence = 0

    @Synchronized fun startListening() {
        if (worker != null) return
        if (context.checkSelfPermission(Manifest.permission.RECORD_AUDIO) != PackageManager.PERMISSION_GRANTED) {
            report(SkydiveVoiceState(micPermissionMissing = true, statusText = "需要麦克风权限"))
            return
        }
        val thread = Thread({ capture() }, "VisorMic")
        worker = thread
        thread.start()
    }

    private fun capture() {
        val self = Thread.currentThread()
        var record: AudioRecord? = null
        var echo: AcousticEchoCanceler? = null
        var noise: NoiseSuppressor? = null
        var result = SkydiveVoiceState(statusText = "麦克风不可用")
        try {
            Process.setThreadPriority(Process.THREAD_PRIORITY_AUDIO)
            val mask = AudioFormat.CHANNEL_IN_MONO
            val format = AudioFormat.ENCODING_PCM_16BIT
            val input = AudioRecord(MediaRecorder.AudioSource.VOICE_COMMUNICATION, 16000, mask,
                format, maxOf(2560, AudioRecord.getMinBufferSize(16000, mask, format)))
            record = input
            check(input.state == AudioRecord.STATE_INITIALIZED)
            echo = runCatching { AcousticEchoCanceler.create(input.audioSessionId) }.getOrNull()
            noise = runCatching { NoiseSuppressor.create(input.audioSessionId) }.getOrNull()
            runCatching { echo?.enabled = true }
            runCatching { noise?.enabled = true }
            val pcm = ShortArray(320)
            val encoder = ImaAdpcmCodec.MicEncoder(token)
            input.startRecording()
            check(input.recordingState == AudioRecord.RECORDSTATE_RECORDING)
            synchronized(this) {
                if (worker !== self) return
                control("START")
                report(SkydiveVoiceState(isListening = true))
            }
            var level = 0f
            while (worker === self) {
                var offset = 0
                while (offset < pcm.size && worker === self) {
                    val n = input.read(pcm, offset, pcm.size - offset, AudioRecord.READ_BLOCKING)
                    check(n > 0)
                    offset += n
                }
                val rms = sqrt(pcm.sumOf { it.toDouble() * it } / pcm.size)
                level = 0.7f * level + 0.3f * (rms / 8192).toFloat().coerceIn(0f, 1f)
                synchronized(this) {
                    if (worker !== self) return
                    send(encoder.encodeFrame(pcm, ++sequence))
                    report(SkydiveVoiceState(isListening = true, amplitude = level))
                }
            }
        } catch (_: SecurityException) {
            result = SkydiveVoiceState(micPermissionMissing = true, statusText = "需要麦克风权限")
        } catch (_: Exception) {
            // Report a device failure only if this recording still owns the session.
        } finally {
            runCatching { record?.stop() }
            runCatching { echo?.release() }
            runCatching { noise?.release() }
            runCatching { record?.release() }
            synchronized(this) {
                if (worker === self) {
                    worker = null
                    control("STOP")
                    report(result)
                }
            }
        }
    }

    @Synchronized fun stopListening() {
        val previous = worker ?: return
        worker = null
        previous.interrupt()
        control("STOP")
        report(SkydiveVoiceState())
    }
}
