package moe.kiwi.actaviva

import android.annotation.SuppressLint
import android.media.AudioManager
import android.media.AudioRecordingConfiguration
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaRecorder
import org.json.JSONObject

object Platform {
    const val simulated = false
    fun locale(app: Notebook) = app.resources.configuration.locales[0]
    suspend fun onOpen(app: Notebook, keys: JSONObject) = Unit

    @SuppressLint("MissingPermission") // MainActivity asks for access before starting Recorder.
    fun source(silence: (Boolean) -> Unit): Input {
        val channel = AudioFormat.CHANNEL_IN_MONO
        val format = AudioFormat.ENCODING_PCM_16BIT
        val size = AudioRecord.getMinBufferSize(RATE, channel, format)
        check(size > 0)
        val mic = AudioRecord(MediaRecorder.AudioSource.MIC, RATE, channel, format, maxOf(16384, size * 2))
        val observer = object : AudioManager.AudioRecordingCallback() {
            override fun onRecordingConfigChanged(configs: List<AudioRecordingConfiguration>) {
                configs.firstOrNull { it.clientAudioSessionId == mic.audioSessionId }?.let { silence(it.isClientSilenced) }
            }
        }
        var known = false
        fun snapshot() {
            mic.activeRecordingConfiguration?.let { silence(it.isClientSilenced); known = true }
        }
        try {
            mic.registerAudioRecordingCallback({ it.run() }, observer)
            mic.startRecording()
            check(mic.recordingState == AudioRecord.RECORDSTATE_RECORDING)
            // Registration need not deliver the initial state.
            snapshot()
        } catch (e: Exception) { mic.release(); throw e }
        return object : Input {
            var reads = 0
            override fun read(samples: ByteArray): Int {
                val count = mic.read(samples, 0, samples.size, AudioRecord.READ_BLOCKING)
                // The audio server may publish the initial configuration late.
                if (!known || ++reads % 10 == 0) snapshot()
                return count
            }
            override fun close() { try { mic.unregisterAudioRecordingCallback(observer); mic.stop() } finally { mic.release() } }
        }
    }
}
