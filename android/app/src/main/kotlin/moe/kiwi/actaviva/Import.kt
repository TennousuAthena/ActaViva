package moe.kiwi.actaviva

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.lazy.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.*
import org.json.JSONArray
import org.json.JSONObject
import android.media.AudioFormat
import android.media.MediaCodec
import android.media.MediaExtractor
import android.media.MediaFormat
import android.net.Uri
import android.provider.OpenableColumns
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import java.io.File
import java.io.RandomAccessFile
import java.nio.ByteBuffer
import java.nio.ByteOrder
import moe.kiwi.actaviva.core.Library

@Composable fun ImportButton(app: Notebook, config: JSONObject) {
    var pending by remember { mutableStateOf<Pair<List<Uri>, JSONObject>?>(null) }
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { files ->
        if (files.isNotEmpty()) {
            if (config.getJSONObject("asr").has("consent") || (config.optBoolean("tinyReady") && config.getJSONObject("llm").has("consent"))) pending = files to config
            else app.importAudio(files, config)
        }
    }
    Action(R.drawable.ic_add, tr("导入录音"), !app.importing) { picker.launch(arrayOf("audio/*")) }
    pending?.let { (files, snapshot) ->
        Prompt(tr("导入录音"), snapshot.destinations(files.size), tr("导入"), { pending = null }) {
            pending = null; app.importAudio(files, snapshot)
        }
    }
}

private fun Notebook.importAudio(files: List<Uri>, config: JSONObject) {
    if (importing) return
    importing = true
    attempt {
        var duplicates = 0
        var failed = 0
        var failure = ""
        try {
            for (uri in files.distinct()) {
                try {
                    if (withContext(Dispatchers.IO) { importDocument(uri, config) }) duplicates++
                } catch (e: CancellationException) { throw e }
                catch (e: Exception) { failed++; failure = (e as? Library.Failure)?.message.orEmpty() }
            }
        } finally { importing = false; refresh("") }
        if (failed > 0) error = if (failed == 1 && failure.isNotBlank()) failure else tr("导入失败 · {0} 个文件", failed)
        else if (duplicates > 0) error = tr("已在录音库中")
    }
}

private suspend fun Notebook.importDocument(uri: Uri, config: JSONObject): Boolean {
    require(uri.scheme == "content")
    val name = contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use {
        if (it.moveToFirst()) it.getString(0) else null
    }?.substringAfterLast('/')?.substringBeforeLast('.')?.trim()?.take(160).orEmpty().ifBlank { tr("录音") }
    val original = File(home, "incoming.media")
    val wav = File(home, "incoming.wav")
    try {
        contentResolver.openInputStream(uri)!!.use { source ->
            original.outputStream().use { out ->
                val buffer = ByteArray(128 * 1024)
                var chunks = 0
                while (true) {
                    currentCoroutineContext().ensureActive()
                    if (chunks++ % 16 == 0) require(home.usableSpace > 64L * 1024 * 1024)
                    val n = source.read(buffer)
                    if (n < 0) break
                    out.write(buffer, 0, n)
                }
            }
        }
        decode(original, wav)
        require(home.usableSpace > wav.length() + 64L * 1024 * 1024)
        val result = call("pickMedia", "value" to original.absolutePath, "was" to name,
            "asr" to config.getJSONObject("asr"), "llm" to config.getJSONObject("llm")) as JSONObject
        return result.getBoolean("known")
    } finally { original.delete(); wav.delete() }
}

// Stream one track. The output clock spans codec buffers, including samples
// split across the 44.1 kHz to 16 kHz boundary. No full-file PCM allocation.
private class Wave(private val file: RandomAccessFile, private val dir: File) {
    private var lastRate = 0
    private var phase = 0
    private var integral = 0L
    private val out = ByteBuffer.allocate(65536).order(ByteOrder.LITTLE_ENDIAN)
    init { file.setLength(0); file.seek(44) }
    fun append(buffer: ByteBuffer, format: MediaFormat) {
        val rate = format.getInteger(MediaFormat.KEY_SAMPLE_RATE)
        val channels = format.getInteger(MediaFormat.KEY_CHANNEL_COUNT)
        val encoding = format.getInteger(MediaFormat.KEY_PCM_ENCODING, AudioFormat.ENCODING_PCM_16BIT)
        require(encoding == AudioFormat.ENCODING_PCM_16BIT && channels in 1..32 && rate in 8000..384000)
        if (lastRate != rate) { lastRate = rate; phase = 0; integral = 0 }
        val samples = buffer.order(ByteOrder.LITTLE_ENDIAN).asShortBuffer()
        while (samples.remaining() >= channels) {
            var sum = 0
            repeat(channels) { sum += samples.get().toInt() }
            var ticks = RATE
            while (ticks > 0) {
                val span = minOf(ticks, rate - phase)
                integral += (sum / channels).toLong() * span
                ticks -= span
                phase += span
                if (phase == rate) {
                    out.putShort((integral / rate).toShort())
                    if (!out.hasRemaining()) flush()
                    phase = 0; integral = 0
                }
            }
        }
    }
    private fun flush() {
        require(file.filePointer < Int.MAX_VALUE - 65536 && dir.usableSpace > 64L * 1024 * 1024)
        file.write(out.array(), 0, out.position()); out.clear()
    }
    fun finish() {
        flush()
        val size = file.length().toInt() - 44
        require(size > 0)
        file.seek(0)
        file.write(out.put("RIFF".toByteArray()).putInt(size + 36).put("WAVEfmt ".toByteArray()).putInt(16)
            .putShort(1).putShort(1).putInt(RATE).putInt(RATE * 2).putShort(2).putShort(16)
            .put("data".toByteArray()).putInt(size).array(), 0, 44)
    }
}

internal suspend fun decode(source: File, destination: File, seconds: Double = 0.0) {
    val reader = MediaExtractor()
    try {
        reader.setDataSource(source.path)
        val track = (0 until reader.trackCount).first { reader.getTrackFormat(it).getString(MediaFormat.KEY_MIME)?.startsWith("audio/") == true }
        reader.selectTrack(track)
        val format = reader.getTrackFormat(track)
        val mime = format.getString(MediaFormat.KEY_MIME)!!
        RandomAccessFile(destination, "rw").use { file ->
            val wave = Wave(file, source.parentFile!!)
            if (mime == "audio/raw") {
                val data = ByteBuffer.allocateDirect(256 * 1024)
                while (true) {
                    currentCoroutineContext().ensureActive()
                    data.clear()
                    val size = reader.readSampleData(data, 0)
                    if (size < 0) break
                    data.position(0); data.limit(size)
                    wave.append(data, format)
                    if (!reader.advance()) break
                }
            } else decodeTrack(reader, format, mime) { bytes, fmt ->
                wave.append(bytes, fmt)
                seconds <= 0 || file.filePointer < 44 + seconds * 32000
            }
            wave.finish()
        }
    } finally { reader.release() }
}

internal suspend fun decodeTrack(reader: MediaExtractor, input: MediaFormat, mime: String, consume: (ByteBuffer, MediaFormat) -> Boolean) {
    val codec = MediaCodec.createDecoderByType(mime)
    try {
        codec.configure(input, null, null, 0)
        codec.start()
        var ended = false
        var stalls = 0
        val info = MediaCodec.BufferInfo()
        while (true) {
            currentCoroutineContext().ensureActive()
            if (!ended) {
                val i = codec.dequeueInputBuffer(10000)
                if (i >= 0) {
                    val n = reader.readSampleData(codec.getInputBuffer(i)!!, 0)
                    ended = n < 0
                    if (ended) codec.queueInputBuffer(i, 0, 0, 0, MediaCodec.BUFFER_FLAG_END_OF_STREAM)
                    else { codec.queueInputBuffer(i, 0, n, reader.sampleTime, 0); reader.advance() }
                    stalls = 0
                }
            }
            val i = codec.dequeueOutputBuffer(info, 10000)
            if (i >= 0) {
                try {
                    if (info.size > 0 && !consume(codec.getOutputBuffer(i)!!, codec.getOutputFormat(i))) break
                } finally { codec.releaseOutputBuffer(i, false) }
                if (info.flags and MediaCodec.BUFFER_FLAG_END_OF_STREAM != 0) break
                stalls = 0
            } else check(++stalls < 1000)
        }
    } finally { codec.release() }
}
