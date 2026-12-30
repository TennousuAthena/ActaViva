package moe.kiwi.actaviva.load

import android.app.Activity
import android.media.*
import android.os.Bundle
import java.io.File

// Another UID requests permanent media focus and plays a muted looping track.
class PlaybackProbe : Activity() {
    private val focus = AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN).build()
    private var track: AudioTrack? = null
    override fun onCreate(state: Bundle?) {
        super.onCreate(state)
        val audio = getSystemService(AudioManager::class.java)
        check(audio.requestAudioFocus(focus) == AudioManager.AUDIOFOCUS_REQUEST_GRANTED)
        val pcm = ShortArray(16000) { if (it % 64 < 32) 3000 else -3000 }
        track = AudioTrack.Builder().setAudioFormat(AudioFormat.Builder().setSampleRate(16000)
            .setChannelMask(AudioFormat.CHANNEL_OUT_MONO).setEncoding(AudioFormat.ENCODING_PCM_16BIT).build())
            .setTransferMode(AudioTrack.MODE_STATIC).setBufferSizeInBytes(pcm.size * 2).build().apply {
                check(setVolume(0f) == AudioTrack.SUCCESS)
                check(write(pcm, 0, pcm.size) == pcm.size)
                setLoopPoints(0, pcm.size, -1)
                play()
                window.decorView.postDelayed({ if (playbackHeadPosition > 0) File(filesDir, "playing").writeText("yes") }, 450)
            }
    }
    override fun onDestroy() {
        track?.release()
        getSystemService(AudioManager::class.java).abandonAudioFocusRequest(focus)
        super.onDestroy()
    }
}
