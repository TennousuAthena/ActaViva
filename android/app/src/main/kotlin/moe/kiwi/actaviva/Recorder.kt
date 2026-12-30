package moe.kiwi.actaviva

import android.app.*
import android.content.Intent
import java.util.concurrent.ConcurrentLinkedQueue
import android.os.*
import android.util.AtomicFile
import java.io.Closeable
import java.io.File
import java.io.FileOutputStream
import java.nio.ByteBuffer
import java.nio.ByteOrder
import kotlin.math.abs
import kotlinx.coroutines.*
import kotlinx.coroutines.channels.Channel
import org.json.JSONArray
import org.json.JSONObject

const val RATE = 16000
interface Input : Closeable { fun read(samples: ByteArray): Int }

enum class Phase { Idle, Starting, Running, Paused, Interrupted, Saving }
data class Take(val phase: Phase = Phase.Idle, val frames: Long = 0, val level: Float = 0f) {
    val active get() = phase != Phase.Idle
    val running get() = phase == Phase.Running
    val seconds get() = (frames / RATE).toInt()
    val label get() = when (phase) {
        Phase.Paused -> tr("已暂停")
        Phase.Interrupted -> tr("录音已中断")
        Phase.Saving -> tr("正在保存录音")
        else -> tr("录音中")
    }
}

// All transitions run in order. Only the reader writes mic.pcm. It never
// waits on the UI, the library, or a notification.
class Recorder : Service() {
    companion object {
        const val START = "start"
        const val PAUSE = "pause"
        const val RESUME = "resume"
        const val STOP = "stop"
        private const val CHANNEL = "recording"
        private const val NOTIFICATION = 1
    }
    private val app get() = application as Notebook
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val events = Channel<String>(Channel.UNLIMITED)
    private val notes by lazy { getSystemService(NotificationManager::class.java) }
    private val wake by lazy { getSystemService(PowerManager::class.java)
        .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "ActaViva:Recorder").apply { setReferenceCounted(false) } }
    private val capture = CaptureState()
    private var folder: File? = null
    private var gaps = JSONArray()
    private var gap: JSONObject? = null
    private var reader: Job? = null
    @Volatile private var frames = 0L
    private var stopping = false

    override fun onBind(intent: Intent): IBinder? = null
    override fun onCreate() {
        super.onCreate()
        notes.createNotificationChannel(NotificationChannel(CHANNEL, tr("录音"), NotificationManager.IMPORTANCE_LOW).apply {
            setSound(null, null); enableVibration(false)
        })
        scope.launch {
            for (event in events) {
                if (stopping) break
                try {
                    when (event) {
                        START -> begin()
                        PAUSE -> if (app.take.running || app.take.phase == Phase.Interrupted) {
                            reader?.cancelAndJoin()
                            capture.pause()
                            if (wake.isHeld) wake.release()
                            publish(Phase.Paused)
                        }
                        RESUME -> if (app.take.phase == Phase.Paused) startInput()
                        STOP -> finish()
                    }
                } catch (e: CancellationException) { throw e }
                catch (_: Exception) {
                    app.error = tr("录制失败")
                    finish()
                }
            }
        }
    }
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == START && folder == null) {
            try { startForeground(NOTIFICATION, notification()) }
            catch (_: Exception) { app.error = tr("无法开始录音"); clear(); return START_NOT_STICKY }
        }
        if (app.take.active) intent?.action?.let { events.trySend(it) } else stopSelf()
        return START_NOT_STICKY
    }

    private fun notification(): Notification {
        val status = app.take
        val flags = PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java).setAction("capture"), flags)
        val note = Notification.Builder(this, CHANNEL).setSmallIcon(R.drawable.ic_microphone)
            .setContentTitle(status.label).setContentIntent(open).setOnlyAlertOnce(true).setOngoing(true)
            .setForegroundServiceBehaviorIfAvailable()
        fun action(command: String, label: String, icon: Int) {
            val intent = PendingIntent.getService(this, 1, Intent(this, Recorder::class.java).setAction(command), flags)
            note.addAction(Notification.Action.Builder(android.graphics.drawable.Icon.createWithResource(this, icon), label, intent).build())
        }
        if (status.running) {
            note.setUsesChronometer(true).setWhen(System.currentTimeMillis() - frames * 1000 / RATE)
            action(PAUSE, tr("暂停"), R.drawable.ic_pause)
        } else if (status.phase == Phase.Paused || status.phase == Phase.Interrupted) {
            note.setContentText(clock(status.seconds))
            if (status.phase == Phase.Paused) action(RESUME, tr("继续@@录音"), R.drawable.ic_play)
            else action(PAUSE, tr("暂停"), R.drawable.ic_pause)
        }
        if (status.phase != Phase.Saving) action(STOP, tr("停止"), R.drawable.ic_stop)
        return note.build()
    }
    private fun Notification.Builder.setForegroundServiceBehaviorIfAvailable() = apply {
        if (Build.VERSION.SDK_INT >= 31) setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE)
    }
    private fun publish(state: Phase) {
        app.take = Take(state, frames)
        runCatching { notes.notify(NOTIFICATION, notification()) }
    }
    private var captions: Job? = null
    private val captionState = CaptionState()
    private var captionToken = 0L
    private var captionDir: String? = null
    private fun startCaptions(dir: String) {
        val token = captionState.start()
        captionToken = token
        captionDir = null
        app.captions = ""
        if (app.shelf?.optJSONObject("config")?.optBoolean("tinyReady") != true) return
        captionDir = dir
        captions = scope.launch {
            try {
                while (isActive) {
                    delay(450)
                    // The native call runs on its own goroutine and reads only committed PCM.
                    val text = call("tinyCaption", "value" to dir) as String
                    captionState.append(token, text)?.let { app.captions = it }
                }
            } catch (e: CancellationException) { throw e }
            catch (_: Exception) {
                val closeDir = if (captionDir == dir) { captionDir = null; dir } else null
                captionState.notice(token, tr("字幕已暂停，录音继续。"))?.let { app.captions = it }
                if (closeDir != null) {
                    app.scope.launch { runCatching { call("tinyCaption", "value" to closeDir, "enabled" to true) } }
                }
            }
        }
    }
    private suspend fun begin() {
        if (folder != null) return
        if (app.home.usableSpace < 16L * 1024 * 1024) { app.error = tr("存储空间不足"); clear(); return }
        folder = File(call("start", "mic" to true) as String)
        startInput()
        startCaptions(checkNotNull(folder).path)
    }
    private fun persist() {
        val file = AtomicFile(File(checkNotNull(folder), "interruptions.json"))
        val out = file.startWrite()
        try { out.write(gaps.toString().toByteArray()); file.finishWrite(out) }
        catch (e: Exception) { file.failWrite(out); throw e }
    }
    @Suppress("WakelockTimeout") // Continuous input only, released on every pause, stop and destruction.
    private suspend fun startInput() {
        val dir = checkNotNull(folder)
        val changes = ConcurrentLinkedQueue<Pair<Boolean, Long>>()
        capture.resume()
        publish(Phase.Starting)
        wake.acquire()
        reader = scope.launch(Dispatchers.IO) {
            try {
                Platform.source { changes.add(it to System.currentTimeMillis()) }.use { input ->
                    FileOutputStream(File(dir, "mic.pcm"), true).use { sink ->
                        fun updates() {
                            while (true) {
                                val (muted, at) = changes.poll() ?: break
                                capture.silence(muted)
                                if (muted && gap == null) {
                                    gap = JSONObject().put("frame", frames).put("interrupted", at / 1000.0)
                                    gaps.put(gap)
                                    persist()
                                    scope.launch { if (!stopping) publish(Phase.Interrupted) }
                                }
                            }
                        }
                        updates()
                        val bytes = ByteArray(3200)
                        val buffer = ByteBuffer.wrap(bytes).order(ByteOrder.LITTLE_ENDIAN).asShortBuffer()
                        var last = -1L
                        while (isActive) {
                            updates()
                            val before = capture.beginRead()
                            val n = input.read(bytes)
                            updates()
                            if (!capture.accept(before, n) { sink.write(bytes, 0, n) }) {
                                check(capture.mode != CaptureState.Mode.Failed)
                                if (capture.mode == CaptureState.Mode.Waiting) changes.add(true to System.currentTimeMillis())
                                continue
                            }
                            frames = capture.frames
                            val first = last < 0L
                            if (gap != null || first) {
                                gap?.let { it.put("resumed", System.currentTimeMillis() / 1000.0); persist(); gap = null }
                                scope.launch { if (!stopping) publish(Phase.Running) }
                            }
                            if (frames - last >= RATE / 10) {
                                if (frames / RATE != last / RATE && dir.usableSpace < frames * 2 + 8L * 1024 * 1024) {
                                    scope.launch { app.error = tr("存储空间不足"); events.trySend(STOP) }
                                    break
                                }
                                last = frames
                                var peak = 0
                                for (i in 0 until n / 2) peak = maxOf(peak, abs(buffer.get(i).toInt()))
                                val value = Take(Phase.Running, frames, peak / 32768f)
                                scope.launch { if (app.take.running) app.take = value }
                            }
                        }
                        sink.fd.sync()
                    }
                }
            } catch (e: Exception) {
                if (isActive) {
                    capture.fail()
                    scope.launch { app.error = tr("录制失败"); events.trySend(STOP) }
                }
            }
        }
    }
    private suspend fun finish() {
        if (stopping) return
        stopping = true
        captionState.beginStop(captionToken)
        publish(Phase.Saving)
        try {
            reader?.cancelAndJoin()
            capture.stop()
            captions?.cancelAndJoin()
            val dir = folder ?: return
            val flushDir = if (captionDir == dir.path) { captionDir = null; dir.path } else null
            if (flushDir != null) {
                val tail = withTimeoutOrNull(2500) {
                    runCatching { call("tinyCaption", "value" to flushDir, "enabled" to true) as String }.getOrNull()
                }
                if (!tail.isNullOrBlank()) {
                    captionState.append(captionToken, tail)?.let { app.captions = it }
                }
            }
            captionState.finish(captionToken)
            val id = call("finish", "value" to dir.path) as String
            app.refresh("")
            app.select(id)
        } catch (e: Exception) { if (app.error == null) app.error = e.message ?: tr("录制失败") }
        finally { clear() }
    }
    private fun clear() {
        stopping = true
        captionState.finish(captionToken)
        val pending = captionDir
        captionDir = null
        if (pending != null) {
            app.scope.launch { runCatching { call("tinyCaption", "value" to pending, "enabled" to true) } }
        }
        events.close()
        if (wake.isHeld) wake.release()
        app.take = Take()
        app.showCapture = false
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }
    override fun onDestroy() {
        scope.cancel()
        if (!stopping) clear()
        super.onDestroy()
    }
}
