package com.nodo.radio.mobile

import android.annotation.SuppressLint
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.AudioRecordingConfiguration
import android.media.AudioManager
import android.media.MediaRecorder
import android.media.audiofx.NoiseSuppressor
import android.os.Build
import androidx.annotation.RequiresApi

/** The microphone Android gives: the phone's own, or the one that is plugged in. */
class Mic private constructor(private val rec: AudioRecord, private val clean: NoiseSuppressor?) {
    /** Android silences the microphone during a call, or when another app takes it. */
    @Volatile var silenced = false; private set
    private var watch: Any? = null
    private val block = FloatArray(BLOCK)
    private var have = 0

    /** The next 20 ms, waiting for them at most a little; null when they do not come. */
    fun read(): FloatArray? {
        val end = System.nanoTime() + 60_000_000
        while (have < BLOCK) {
            val n = rec.read(block, have, BLOCK - have, AudioRecord.READ_NON_BLOCKING)
            if (n < 0) return null
            have += n
            if (have < BLOCK) {
                if (System.nanoTime() > end) return null
                Thread.sleep(3)
            }
        }
        have = 0
        return block
    }

    /** What is being heard with: a type of AudioDeviceInfo. */
    val device: Int? get() = rec.routedDevice?.type

    fun close() {
        clean?.release()
        if (Build.VERSION.SDK_INT >= 29) (watch as? AudioManager.AudioRecordingCallback)?.let { rec.unregisterAudioRecordingCallback(it) }
        runCatching { rec.stop() }
        rec.release()
    }

    @RequiresApi(29)
    private fun watchSilence() {
        val cb = object : AudioManager.AudioRecordingCallback() {
            override fun onRecordingConfigChanged(l: List<AudioRecordingConfiguration>) {
                silenced = l.any { it.clientAudioSessionId == rec.audioSessionId && it.isClientSilenced }
            }
        }
        rec.registerAudioRecordingCallback({ it.run() }, cb)
        watch = cb
    }

    companion object {
        /** Opens it; null when there is none, or no permission. */
        @SuppressLint("MissingPermission") // without it AudioRecord does not start, and that is null
        fun open(clean: Boolean): Mic? {
            val f = AudioFormat.Builder().setEncoding(AudioFormat.ENCODING_PCM_FLOAT).setSampleRate(RATE).setChannelMask(AudioFormat.CHANNEL_IN_MONO).build()
            val least = AudioRecord.getMinBufferSize(RATE, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_FLOAT)
            val rec = runCatching {
                AudioRecord.Builder().setAudioSource(MediaRecorder.AudioSource.MIC).setAudioFormat(f).setBufferSizeInBytes(maxOf(least, BLOCK * 4 * 6)).build()
            }.getOrNull() ?: return null
            if (rec.state != AudioRecord.STATE_INITIALIZED || runCatching { rec.startRecording() }.isFailure || rec.recordingState != AudioRecord.RECORDSTATE_RECORDING) {
                rec.release()
                return null
            }
            val ns = if (clean && NoiseSuppressor.isAvailable()) runCatching { NoiseSuppressor.create(rec.audioSessionId)?.apply { enabled = true } }.getOrNull() else null
            return Mic(rec, ns).apply { if (Build.VERSION.SDK_INT >= 29) watchSilence() }
        }
    }
}
