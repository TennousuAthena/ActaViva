// Decode a picker-granted file on a worker, using the first audio track.
// No URI resolver, network access or executable codecs from the input.
#include <multimedia/player_framework/native_avcodec_audiocodec.h>
#include <multimedia/player_framework/native_avcodec_base.h>
#include <multimedia/player_framework/native_avdemuxer.h>
#include <multimedia/player_framework/native_avsource.h>
#include <multimedia/player_framework/native_avbuffer.h>
#include <multimedia/player_framework/native_avformat.h>
#include <stdint.h>
#include <stdbool.h>
#include <stdio.h>
#include <string.h>
#include <sys/stat.h>
#include <unistd.h>

typedef struct {
    FILE *dest;
    int32_t rate, channels, format;
    int phase, count;
    int64_t sum;
    uint32_t bytes;
} Output;

static bool formatOf(OH_AVFormat *f, Output *o) {
    int32_t rate, channels, format = SAMPLE_S16LE;
    if (!f || !OH_AVFormat_GetIntValue(f, OH_MD_KEY_AUD_SAMPLE_RATE, &rate) ||
        !OH_AVFormat_GetIntValue(f, OH_MD_KEY_AUD_CHANNEL_COUNT, &channels)) return false;
    OH_AVFormat_GetIntValue(f, OH_MD_KEY_AUDIO_SAMPLE_FORMAT, &format);
    if (rate < 8000 || rate > 384000 || channels <= 0 || channels > 32 ||
        (format != SAMPLE_S16LE && format != SAMPLE_F32LE && format != SAMPLE_S16P && format != SAMPLE_F32P)) return false;
    o->channels = channels; o->rate = rate; o->format = format;
    return true;
}

// Keep both fractional phase and running sums across packets. This is a
// speech recording, so downmix and average over each 16 kHz sample period.
static bool samples(OH_AVBuffer *buffer, Output *o, bool *end) {
    OH_AVCodecBufferAttr a;
    if (OH_AVBuffer_GetBufferAttr(buffer, &a) != AV_ERR_OK) return false;
    *end = (a.flags & AVCODEC_BUFFER_FLAGS_EOS) != 0;
    // Raw WAV and decoded AAC packets can carry CODEC_DATA together with
    // SYNC_FRAME. A final packet can carry both samples and EOS.
    if (a.size == 0 || (a.flags & AVCODEC_BUFFER_FLAGS_DISCARD)) return true;
    uint8_t *base = OH_AVBuffer_GetAddr(buffer);
    if (!base || a.offset < 0 || a.size < 0 || (int64_t)a.offset + a.size > OH_AVBuffer_GetCapacity(buffer)) return false;
    base += a.offset;
    bool planar = o->format == SAMPLE_S16P || o->format == SAMPLE_F32P;
    bool floating = o->format == SAMPLE_F32LE || o->format == SAMPLE_F32P;
    int stride = (floating ? 4 : 2) * o->channels;
    if (a.size % stride) return false;
    int frames = a.size / stride;
    for (int i = 0; i < frames; i++) {
        int sum = 0;
        for (int c = 0; c < o->channels; c++) {
            int index = planar ? c * frames + i : i * o->channels + c;
            if (floating) {
                float x;
                memcpy(&x, base + index * 4, 4);
                if (!(x >= -1 && x <= 1)) x = x < 0 ? -1 : x > 0 ? 1 : 0;
                sum += (int)(x * 32767);
            } else {
                int16_t sample;
                memcpy(&sample, base + index * 2, 2);
                sum += sample;
            }
        }
        o->sum += sum / o->channels;
        o->count++;
        o->phase += 16000;
        if (o->phase >= o->rate) {
            int16_t sample = (int16_t)(o->sum / o->count);
            while (o->phase >= o->rate) {
                if (o->bytes > UINT32_MAX - 38 || fwrite(&sample, 2, 1, o->dest) != 1) return false;
                o->bytes += 2;
                o->phase -= o->rate;
            }
            o->count = 0; o->sum = 0;
        }
    }
    return true;
}

static bool decompress(OH_AVCodec *codec, OH_AVDemuxer *demux, uint32_t track, Output *o) {
    bool eos = false, drained = false;
    int stalled = 0;
    while (!drained && stalled < 500) {
        uint32_t index;
        stalled++;
        if (!eos) {
            OH_AVErrCode ret = OH_AudioCodec_QueryInputBuffer(codec, &index, 1000);
            if (ret == AV_ERR_OK) {
                OH_AVBuffer *input = OH_AudioCodec_GetInputBuffer(codec, index);
                OH_AVCodecBufferAttr a;
                if (!input || OH_AVDemuxer_ReadSampleBuffer(demux, track, input) != AV_ERR_OK ||
                    OH_AVBuffer_GetBufferAttr(input, &a) != AV_ERR_OK) return false;
                eos = (a.flags & AVCODEC_BUFFER_FLAGS_EOS) != 0;
                if (OH_AudioCodec_PushInputBuffer(codec, index) != AV_ERR_OK) return false;
                stalled = 0;
            } else if (ret != AV_ERR_TRY_AGAIN_LATER) return false;
        }
        OH_AVErrCode ret = OH_AudioCodec_QueryOutputBuffer(codec, &index, stalled || eos ? 10000 : 0);
        if (ret == AV_ERR_TRY_AGAIN_LATER) continue;
        if (ret == AV_ERR_STREAM_CHANGED) {
            OH_AVFormat *format = OH_AudioCodec_GetOutputDescription(codec);
            bool ok = formatOf(format, o);
            if (format) OH_AVFormat_Destroy(format);
            if (!ok) return false;
            continue;
        }
        if (ret != AV_ERR_OK) return false;
        OH_AVBuffer *output = OH_AudioCodec_GetOutputBuffer(codec, index);
        bool ok = output && samples(output, o, &drained);
        if (OH_AudioCodec_FreeOutputBuffer(codec, index) != AV_ERR_OK || !ok) return false;
        stalled = 0;
    }
    return drained;
}

bool decodeAudio(int src, int dest) {
    struct stat info;
    if (src < 0 || dest < 0 || src == dest || fstat(src, &info) || info.st_size < 16) return false;
    OH_AVSource *source = OH_AVSource_CreateWithFD(src, 0, info.st_size);
    if (!source) return false;
    bool ok = false;
    OH_AVFormat *meta = OH_AVSource_GetSourceFormat(source), *track = NULL;
    OH_AVDemuxer *demux = NULL;
    OH_AVCodec *codec = NULL;
    Output o = {0};
    int32_t n = 0, i;
    const char *mime;
    if (!meta || !OH_AVFormat_GetIntValue(meta, OH_MD_KEY_TRACK_COUNT, &n)) goto done;
    for (i = 0; i < n; i++) {
        int32_t type;
        track = OH_AVSource_GetTrackFormat(source, i);
        if (!track) continue;
        if (OH_AVFormat_GetIntValue(track, OH_MD_KEY_TRACK_TYPE, &type) && type == MEDIA_TYPE_AUD) break;
        OH_AVFormat_Destroy(track); track = NULL;
    }
    if (!track || !OH_AVFormat_GetStringValue(track, OH_MD_KEY_CODEC_MIME, &mime) || !mime) goto done;
    demux = OH_AVDemuxer_CreateWithSource(source);
    if (!demux || OH_AVDemuxer_SelectTrackByID(demux, i) != AV_ERR_OK) goto done;
    int copy = dup(dest);
    if (copy < 0) goto done;
    o.dest = fdopen(copy, "wb");
    if (!o.dest) { close(copy); goto done; }
    // RIFF PCM, mono, 16 kHz, 16 bit. Both length fields are filled below.
    uint8_t header[44] = "RIFF\0\0\0\0WAVEfmt \x10\0\0\0\x01\0\x01\0\x80\x3e\0\0\0\x7d\0\0\x02\0\x10\0data";
    if (fwrite(header, 1, 44, o.dest) != 44) goto done;
    if (!strcmp(mime, OH_AVCODEC_MIMETYPE_AUDIO_RAW)) {
        if (!formatOf(track, &o)) goto done;
        OH_AVBuffer *buffer = OH_AVBuffer_Create(1024 * 1024);
        if (!buffer) goto done;
        bool end = false;
        while (!end && OH_AVDemuxer_ReadSampleBuffer(demux, i, buffer) == AV_ERR_OK) {
            if (!samples(buffer, &o, &end)) { end = false; break; }
        }
        OH_AVBuffer_Destroy(buffer);
        if (!end) goto done;
    } else {
        codec = OH_AudioCodec_CreateByMime(mime, false);
        if (!codec || !OH_AVFormat_SetIntValue(track, OH_MD_KEY_ENABLE_SYNC_MODE, 1) ||
            !OH_AVFormat_SetIntValue(track, OH_MD_KEY_AUDIO_SAMPLE_FORMAT, SAMPLE_S16LE) || !formatOf(track, &o) ||
            OH_AudioCodec_Configure(codec, track) || OH_AudioCodec_Prepare(codec) || OH_AudioCodec_Start(codec)) goto done;
        bool finished = decompress(codec, demux, i, &o);
        OH_AudioCodec_Stop(codec);
        if (!finished) goto done;
    }
    if (!o.bytes) goto done;
    uint32_t size = o.bytes + 36;
    memcpy(header + 4, &size, 4);
    memcpy(header + 40, &o.bytes, 4);
    ok = !fseek(o.dest, 0, SEEK_SET) && fwrite(header, 1, 44, o.dest) == 44;
done:
    if (o.dest && fclose(o.dest)) ok = false;
    if (codec) OH_AudioCodec_Destroy(codec);
    if (demux) OH_AVDemuxer_Destroy(demux);
    if (track) OH_AVFormat_Destroy(track);
    if (meta) OH_AVFormat_Destroy(meta);
    OH_AVSource_Destroy(source);
    return ok;
}
