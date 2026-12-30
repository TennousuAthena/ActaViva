package moe.kiwi.actaviva

import java.io.File
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.Locale
import kotlin.math.sin
import kotlinx.coroutines.*
import org.json.JSONObject

/** This source set is compiled only into the separate simulator app. No microphone. Model traffic is restricted to loopback. */
object Platform {
    const val simulated = true
    private const val marker = "synthetic-storage-probe"
    fun locale(app: Notebook): Locale {
        val lang = File(app.filesDir, "lang")
        return Locale.forLanguageTag(if (lang.exists()) lang.readText().trim() else "zh-Hans-CN")
    }
    private lateinit var speech: File
    @Volatile private var muted = false
    @Volatile private var holdEof = false
    @Volatile private var activeApp: Notebook? = null
    fun source(silence: (Boolean) -> Unit): Input = object : Input {
        init { silence(muted) }
        var sample = 0L
        private val clip = if (speech.exists()) speech.inputStream() else null
        override fun read(samples: ByteArray): Int {
            Thread.sleep(100)
            silence(muted)
            if (clip != null) {
                val n = clip.read(samples)
                if (n <= 0) {
                    if (holdEof) {
                        while (holdEof && activeApp?.take?.phase == Phase.Running) Thread.sleep(50)
                        samples[0] = 0; samples[1] = 0
                        return 2
                    }
                    samples.fill(0)
                    return samples.size
                }
                if (holdEof) {
                    if (n % 2 != 0) samples[n] = 0
                    return n + (n % 2)
                }
                if (n < samples.size) samples.fill(0, n, samples.size)
                return samples.size
            }
            val bytes = ByteBuffer.wrap(samples).order(ByteOrder.LITTLE_ENDIAN)
            repeat(samples.size / 2) { bytes.putShort((10000 * sin(sample++ * .09)).toInt().toShort()) }
            return samples.size
        }
        override fun close() { clip?.close() }
    }

    // The test controller uses run-as, with no exported commands or network port.
    suspend fun onOpen(app: Notebook, keys: JSONObject) {
        activeApp = app
        speech = File(app.filesDir, "speech")
        val signal = File(app.filesDir, "command")
        val state = File(app.filesDir, "state")
        val restored = keys.keys().asSequence().any { keys.optString(it) == marker } &&
            (call("config") as JSONObject).getJSONObject("llm").getBoolean("saved")
        val temp = File(app.filesDir, "state.tmp")
        while (true) {
            delay(125)
            val command = withContext(Dispatchers.IO) {
                if (signal.isFile) signal.readText().trim().also { signal.delete() } else ""
            }
            when (command) {
                "speech" -> {
                    val dir = call("start", "mic" to true) as String
                    withContext(Dispatchers.IO) { speech.copyTo(File(dir, "mic.pcm")) }
                    val id = call("finish", "value" to dir) as String
                    app.refresh(); app.select(id)
                }
                "long" -> {
                    val dir = call("start", "mic" to true) as String
                    withContext(Dispatchers.IO) {
                        val data = ByteBuffer.allocate(32000).order(ByteOrder.LITTLE_ENDIAN)
                        File(dir, "mic.pcm").outputStream().buffered().use { stream ->
                            repeat(120) { minute ->
                                data.clear()
                                repeat(16000) { data.putShort(((if (it % 32 < 16) 8000 else -8000) + minute).toShort()) }
                                repeat(60) { stream.write(data.array()) }
                            }
                        }
                    }
                    val id = call("finish", "value" to dir) as String
                    app.refresh(); app.select(id)
                }
                "keys" -> {
                    val service = JSONObject(mapOf("provider" to "custom", "url" to "https://example.invalid/v1", "model" to "probe", "key" to marker))
                    val notice = call("modelNotice", "value" to "llm", "llm" to service) as JSONObject
                    service.put("consent", notice.getString("scope"))
                    val config = call("llmSave", "llm" to service) as JSONObject
                    check(config.getJSONObject("llm").getBoolean("saved"))
                    check(!File(app.home, "settings.json").readText().contains(marker))
                    File(app.filesDir, "saved").writeText("encrypted")
                }
                "mute", "unmute" -> muted = command == "mute"
                "hold", "unhold" -> holdEof = command == "hold"
            }
            val status = app.take
            val item = app.detail
            val config = app.shelf?.optJSONObject("config")
            val newest = app.shelf?.rows("records")?.firstOrNull()
            val job = app.getSystemService(android.app.job.JobScheduler::class.java).allPendingJobs.firstOrNull()
            val fields = JSONObject(mapOf("job" to job?.id, "urgent" to (android.os.Build.VERSION.SDK_INT >= 34 && job?.isUserInitiated == true),"phase" to status.phase.name, "samples" to status.frames,
                "newest" to newest?.optString("title"), "status" to newest?.optString("status"),
                "folder" to newest?.optString("folder"), "kind" to newest?.optString("kind"),
                "problem" to newest?.optString("error"), "language" to config?.optString("language"),
                "asr" to config?.optJSONObject("asr")?.optString("model"), "llm" to config?.optJSONObject("llm")?.optString("model"),
                "todos" to app.shelf?.rows("todos")?.size, "done" to app.shelf?.rows("todos")?.count { it.optString("status") == "done" },
                "caption" to app.captions, "tinyReady" to config?.optBoolean("tinyReady"), "partial" to item?.optString("gapNotice"),
                "transcript" to item?.rows("lines")?.joinToString("") { it.optString("text") },
                "firstLine" to item?.rows("lines")?.firstOrNull()?.optString("text"),
                "summary" to item?.optJSONObject("notes")?.optString("summary"), "talker" to item?.optJSONObject("speakers")?.optString("1"),
                "online" to app.online, "answer" to (app.single ?: app.questions).exchanges.lastOrNull()?.response?.optString("answer"),
                "insights" to item?.rows("insights")?.size, "archive" to item?.optString("audio")?.endsWith(".m4a"),
                "count" to app.shelf?.optInt("total"), "rows" to app.shelf?.rows("records")?.size,
                "key" to restored, "detail" to (item != null), "gaps" to item?.rows("interruptions")?.size,
                "guide" to app.guide, "playing" to app.playing, "position" to app.position.toDouble(),
                "detailStatus" to item?.optJSONObject("item")?.optString("status"),
                "duration" to item?.optJSONObject("item")?.optDouble("duration"), "error" to app.error))
            withContext(Dispatchers.IO) { temp.writeText(fields.toString()); check(temp.renameTo(state)) }
        }
    }
}
