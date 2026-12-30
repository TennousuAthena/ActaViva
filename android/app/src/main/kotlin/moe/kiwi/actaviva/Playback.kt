package moe.kiwi.actaviva

import android.media.*
import kotlinx.coroutines.*
import java.util.Locale

fun clock(total: Int): String = if (total >= 3600)
    String.format(Locale.ROOT, "%d:%02d:%02d", total / 3600, total / 60 % 60, total % 60)
else String.format(Locale.ROOT, "%02d:%02d", total / 60, total % 60)

class Playback(private val app: Notebook) {
    private var media: MediaPlayer? = null
    private var ticker: Job? = null
    private var ready = false
    private val audio = app.getSystemService(AudioManager::class.java)
    private val attrs = AudioAttributes.Builder().setUsage(AudioAttributes.USAGE_MEDIA)
        .setContentType(AudioAttributes.CONTENT_TYPE_SPEECH).build()
    private val focus = AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN).setAudioAttributes(attrs)
        .setOnAudioFocusChangeListener { if (it != AudioManager.AUDIOFOCUS_GAIN) pause() }.build()

    fun prepare(path: String, start: Float) {
        close()
        app.position = start
        media = MediaPlayer().also { player ->
            player.setAudioAttributes(attrs)
            if (Platform.simulated) player.setVolume(0f, 0f)
            player.setOnPreparedListener {
                if (media === it) { ready = true; seek(app.position) }
            }
            player.setOnCompletionListener { if (media === it) { pause(); seek(0f) } }
            player.setOnErrorListener { p, _, _ ->
                if (media === p) { close(); app.error = tr("无法播放录音") }
                true
            }
            try { player.setDataSource(path); player.prepareAsync() }
            catch (e: Exception) { player.release(); throw e }
        }
    }
    fun seek(time: Float) {
        val p = media ?: return
        app.position = if (ready) time.coerceIn(0f, p.duration / 1000f) else time.coerceAtLeast(0f)
        if (ready) p.seekTo((app.position * 1000).toLong(), MediaPlayer.SEEK_CLOSEST)
    }
    fun toggle() {
        if (app.playing) return pause()
        if (!ready || app.take.active) return
        val p = media ?: return
        if (audio.requestAudioFocus(focus) != AudioManager.AUDIOFOCUS_REQUEST_GRANTED) return
        p.start()
        app.playing = true
        ticker = app.scope.launch { while (isActive) { delay(150); app.position = p.currentPosition / 1000f } }
    }
    fun pause() {
        ticker?.cancel()
        if (app.playing) {
            app.playing = false
            media?.pause()
            audio.abandonAudioFocusRequest(focus)
        }
    }
    fun close() {
        pause()
        media?.release()
        media = null
        ready = false
        app.position = 0f
    }
}
