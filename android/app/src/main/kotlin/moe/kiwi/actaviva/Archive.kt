package moe.kiwi.actaviva

import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaExtractor
import android.media.MediaFormat
import android.media.MediaMuxer
import java.io.File
import java.io.RandomAccessFile
import kotlin.math.abs
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import org.json.JSONObject

internal suspend fun convertAudio(method: String, args: JSONObject): Boolean {
    val target = File(args.getString("target"))
    when (method) {
        "media.wav" -> {
            require(args.getInt("rate") == RATE && args.getDouble("from") == 0.0)
            decode(File(args.getString("source")), target, args.getDouble("seconds"))
        }
        "media.m4a" -> {
            val source = File(args.getJSONArray("sources").getString(0))
            val frames = (source.length() - 44) / 2
            require(frames > 0 && target.parentFile!!.usableSpace > frames + 8L * 1024 * 1024)
            encode(source, target, args.getInt("kbps"))
            RandomAccessFile(target, "rw").use { it.fd.sync() }
            verify(target, frames)
        }
        else -> error("unsupported")
    }
    return true
}

// The core passes a canonical 44-byte WAV header and PCM16. Use the
// committed frame count as the presentation clock, including a short tail.
private suspend fun encode(source: File, target: File, kbps: Int) {
    val mime = MediaFormat.MIMETYPE_AUDIO_AAC
    val format = MediaFormat.createAudioFormat(mime, RATE, 1).apply {
        setInteger(MediaFormat.KEY_AAC_PROFILE, MediaCodecInfo.CodecProfileLevel.AACObjectLC)
        setInteger(MediaFormat.KEY_BIT_RATE, kbps * 1000)
    }
    val codec = MediaCodec.createEncoderByType(mime)
    try {
        codec.configure(format, null, null, MediaCodec.CONFIGURE_FLAG_ENCODE)
        codec.start()
        val mux = MediaMuxer(target.path, MediaMuxer.OutputFormat.MUXER_OUTPUT_MPEG_4)
        try {
            RandomAccessFile(source, "r").use { input ->
                input.seek(44)
                val data = ByteArray(8192)
                val info = MediaCodec.BufferInfo()
                var track = -1
                var pts = 0L
                var done = false
                var stalls = 0
                while (true) {
                    currentCoroutineContext().ensureActive()
                    if (!done) {
                        val i = codec.dequeueInputBuffer(2000)
                        if (i >= 0) {
                            val buffer = codec.getInputBuffer(i)!!
                            val size = input.read(data, 0, minOf(data.size, buffer.remaining()))
                            done = size < 0
                            if (!done) buffer.put(data, 0, size)
                            codec.queueInputBuffer(i, 0, maxOf(0, size), pts * 1000000 / RATE,
                                if (done) MediaCodec.BUFFER_FLAG_END_OF_STREAM else 0)
                            if (!done) pts += size / 2
                            stalls = 0
                        }
                    }
                    when (val i = codec.dequeueOutputBuffer(info, 2000)) {
                        MediaCodec.INFO_OUTPUT_FORMAT_CHANGED -> { track = mux.addTrack(codec.outputFormat); mux.start() }
                        in 0..Int.MAX_VALUE -> {
                            try {
                                if (info.flags and MediaCodec.BUFFER_FLAG_CODEC_CONFIG == 0 && info.size > 0)
                                    mux.writeSampleData(track, codec.getOutputBuffer(i)!!, info)
                            } finally { codec.releaseOutputBuffer(i, false) }
                            if (info.flags and MediaCodec.BUFFER_FLAG_END_OF_STREAM != 0) break
                            stalls = 0
                        }
                        else -> check(++stalls < 3000)
                    }
                }
            }
            mux.stop()
        } finally { mux.release() }
    } finally { codec.release() }
}

// Decode to a counter, never a second full-sized PCM copy. Allow at most
// encoder priming and two padded AAC frames, never a truncated tail.
private suspend fun verify(file: File, expected: Long) {
    val reader = MediaExtractor()
    try {
        reader.setDataSource(file.path)
        reader.selectTrack(0)
        val format = reader.getTrackFormat(0)
        val mime = format.getString(MediaFormat.KEY_MIME)!!
        require(mime == MediaFormat.MIMETYPE_AUDIO_AAC)
        var actual = 0L
        decodeTrack(reader, format, mime) { bytes, output ->
            require(output.getInteger(MediaFormat.KEY_SAMPLE_RATE) == RATE && output.getInteger(MediaFormat.KEY_CHANNEL_COUNT) == 1)
            actual += bytes.remaining() / 2
            true
        }
        require(actual > 0 && abs(actual - expected) <= 3072)
    } finally { reader.release() }
}
