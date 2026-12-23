//go:build cgo

/* Decodes a recording with Android's codecs (NdkMedia, Android 8 or later)
   and encodes it with LAME, one buffer at a time. */

#include "convert_android.h"

#if __has_include("lame.h")

#include <android/api-level.h>
#include <errno.h>
#include <fcntl.h>
#include <media/NdkMediaCodec.h>
#include <media/NdkMediaExtractor.h>
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <time.h>
#include <unistd.h>

#include "lame.h"

/* How long the decoder may give nothing before it counts as stuck. */
#define PATIENCE_MS 20000

typedef struct {
    keepin_mp3_state *st;
    int fd;
    FILE *out;
    AMediaExtractor *ex;
    AMediaCodec *codec;
    int started;
    lame_t lame;
    int rate, channels; /* of the decoder's sound, once it tells */
    unsigned char *mp3;
    size_t mp3_size;
} conversion;

static int fail(conversion *c, const char *why, int err) {
    c->st->err = err;
    snprintf(c->st->why, sizeof c->st->why, "%s", why);
    return KEEPIN_MP3_MEDIA;
}

static int fail_write(conversion *c) {
    c->st->err = errno ? errno : EIO;
    return KEEPIN_MP3_WRITE;
}

static void quiet(const char *format, va_list ap) {
    (void)format;
    (void)ap;
}

static int64_t now_ms(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return (int64_t)t.tv_sec * 1000 + t.tv_nsec / 1000000;
}

static int open_media(conversion *c, const char *in) {
    struct stat info;
    c->fd = open(in, O_RDONLY | O_CLOEXEC);
    if (c->fd < 0 || fstat(c->fd, &info) != 0) return fail(c, "opening the recording", errno);
    c->ex = AMediaExtractor_new();
    media_status_t s = AMediaExtractor_setDataSourceFd(c->ex, c->fd, 0, info.st_size);
    if (s != AMEDIA_OK) return fail(c, "reading the recording", s);
    size_t n = AMediaExtractor_getTrackCount(c->ex);
    for (size_t i = 0; i < n; i++) {
        AMediaFormat *f = AMediaExtractor_getTrackFormat(c->ex, i);
        const char *mime = NULL;
        if (!AMediaFormat_getString(f, AMEDIAFORMAT_KEY_MIME, &mime) || strncmp(mime, "audio/", 6) != 0) {
            AMediaFormat_delete(f);
            continue;
        }
        s = AMediaExtractor_selectTrack(c->ex, i);
        c->codec = AMediaCodec_createDecoderByType(mime);
        /* Surround sound comes as stereo: MP3 has no more. The first name is
           the AAC decoder's, the second every decoder's since Android 12L. */
        AMediaFormat_setInt32(f, "aac-max-output-channel_count", 2);
        AMediaFormat_setInt32(f, "max-output-channel-count", 2);
        /* Android 9 reads the start in the track's edit list in the movie's
           timescale, not the track's, and its decoder then drops seconds of
           sound as the encoder's delay. Told of none, it gives the whole
           recording, with the few hundredths of a second encoders add. */
        if (android_get_device_api_level() < 29) {
            AMediaFormat_setInt32(f, "encoder-delay", 0);
            AMediaFormat_setInt32(f, "encoder-padding", 0);
        }
        if (s == AMEDIA_OK && c->codec) s = AMediaCodec_configure(c->codec, f, NULL, NULL, 0);
        AMediaFormat_delete(f);
        if (!c->codec) return fail(c, "no decoder for the sound", 0);
        if (s == AMEDIA_OK) s = AMediaCodec_start(c->codec);
        if (s != AMEDIA_OK) return fail(c, "starting the decoder", s);
        c->started = 1;
        return KEEPIN_MP3_OK;
    }
    return fail(c, "no sound track", 0);
}

/* The decoder tells its format before its first sound. MP3 has one format
   from start to end. */
static int take_format(conversion *c) {
    AMediaFormat *f = AMediaCodec_getOutputFormat(c->codec);
    int32_t rate = 0, channels = 0, encoding = 2; /* 16-bit */
    AMediaFormat_getInt32(f, AMEDIAFORMAT_KEY_SAMPLE_RATE, &rate);
    AMediaFormat_getInt32(f, AMEDIAFORMAT_KEY_CHANNEL_COUNT, &channels);
    AMediaFormat_getInt32(f, "pcm-encoding", &encoding);
    AMediaFormat_delete(f);
    if (rate <= 0 || channels < 1 || channels > 2 || encoding != 2) return fail(c, "sound of a kind MP3 has not", channels);
    if (c->lame && (rate != c->rate || channels != c->channels)) return fail(c, "the sound changes its format", rate);
    c->rate = rate;
    c->channels = channels;
    return KEEPIN_MP3_OK;
}

static int start_lame(conversion *c) {
    if (!c->rate) {
        int r = take_format(c);
        if (r != KEEPIN_MP3_OK) return r;
    }
    c->lame = lame_init();
    if (!c->lame) return fail(c, "starting LAME", 0);
    lame_set_errorf(c->lame, quiet);
    lame_set_debugf(c->lame, quiet);
    lame_set_msgf(c->lame, quiet);
    lame_set_in_samplerate(c->lame, c->rate);
    lame_set_num_channels(c->lame, c->channels);
    if (c->channels == 1) lame_set_mode(c->lame, MONO);
    lame_set_VBR(c->lame, vbr_default);
    lame_set_VBR_q(c->lame, 2);
    lame_set_write_id3tag_automatic(c->lame, 0);
    int r = lame_init_params(c->lame);
    return r < 0 ? fail(c, "LAME refuses the sound", r) : KEEPIN_MP3_OK;
}

static int room(conversion *c, size_t need) {
    if (need <= c->mp3_size) return KEEPIN_MP3_OK;
    unsigned char *b = realloc(c->mp3, need);
    if (!b) return fail(c, "out of memory", ENOMEM);
    c->mp3 = b;
    c->mp3_size = need;
    return KEEPIN_MP3_OK;
}

static int encode(conversion *c, short *pcm, size_t bytes) {
    int r;
    if (!c->lame && (r = start_lame(c)) != KEEPIN_MP3_OK) return r;
    int frames = (int)(bytes / (sizeof(short) * (size_t)c->channels));
    /* LAME's bound, doubled for a rate it converts. */
    if ((r = room(c, (size_t)frames * 5 / 2 + 7200)) != KEEPIN_MP3_OK) return r;
    int n = c->channels == 2 ? lame_encode_buffer_interleaved(c->lame, pcm, frames, c->mp3, (int)c->mp3_size)
                             : lame_encode_buffer(c->lame, pcm, pcm, frames, c->mp3, (int)c->mp3_size);
    if (n < 0) return fail(c, "LAME could not encode", n);
    if (n > 0 && fwrite(c->mp3, 1, (size_t)n, c->out) != (size_t)n) return fail_write(c);
    return KEEPIN_MP3_OK;
}

static int finish(conversion *c) {
    if (!c->lame) return fail(c, "no sound", 0);
    int r = room(c, 7200);
    if (r != KEEPIN_MP3_OK) return r;
    int n = lame_encode_flush(c->lame, c->mp3, (int)c->mp3_size);
    if (n < 0) return fail(c, "LAME could not finish", n);
    if (n > 0 && fwrite(c->mp3, 1, (size_t)n, c->out) != (size_t)n) return fail_write(c);
    /* The first frame, left empty so far, tells players the length. */
    size_t tag = lame_get_lametag_frame(c->lame, c->mp3, c->mp3_size);
    if (tag > c->mp3_size) return fail(c, "LAME's first frame", (int)tag);
    if (tag > 0 && (fseek(c->out, 0, SEEK_SET) != 0 || fwrite(c->mp3, 1, tag, c->out) != tag)) return fail_write(c);
    return fflush(c->out) != 0 ? fail_write(c) : KEEPIN_MP3_OK;
}

static int run(conversion *c) {
    int fed = 0;
    int64_t last = now_ms();
    for (;;) {
        if (__atomic_load_n(&c->st->stop, __ATOMIC_RELAXED)) return fail(c, "stopped", ECANCELED);
        if (!fed) {
            ssize_t i = AMediaCodec_dequeueInputBuffer(c->codec, 0);
            if (i >= 0) {
                size_t size = 0;
                uint8_t *b = AMediaCodec_getInputBuffer(c->codec, (size_t)i, &size);
                ssize_t n = b ? AMediaExtractor_readSampleData(c->ex, b, size) : -1;
                int64_t at = AMediaExtractor_getSampleTime(c->ex);
                fed = n < 0;
                media_status_t s = AMediaCodec_queueInputBuffer(c->codec, (size_t)i, 0, fed ? 0 : (size_t)n, fed || at < 0 ? 0 : (uint64_t)at,
                                                                fed ? AMEDIACODEC_BUFFER_FLAG_END_OF_STREAM : 0);
                if (s != AMEDIA_OK) return fail(c, "feeding the decoder", s);
                if (!fed) AMediaExtractor_advance(c->ex);
            }
        }
        AMediaCodecBufferInfo info;
        ssize_t o = AMediaCodec_dequeueOutputBuffer(c->codec, &info, 5000);
        if (o >= 0) {
            size_t size = 0;
            uint8_t *b = AMediaCodec_getOutputBuffer(c->codec, (size_t)o, &size);
            int r = KEEPIN_MP3_OK;
            if (b && info.size > 0) {
                r = encode(c, (short *)(void *)(b + info.offset), (size_t)info.size);
                __atomic_store_n(&c->st->us, info.presentationTimeUs, __ATOMIC_RELAXED);
            }
            AMediaCodec_releaseOutputBuffer(c->codec, (size_t)o, false);
            if (r != KEEPIN_MP3_OK) return r;
            if (info.flags & AMEDIACODEC_BUFFER_FLAG_END_OF_STREAM) return finish(c);
            last = now_ms();
        } else if (o == AMEDIACODEC_INFO_OUTPUT_FORMAT_CHANGED) {
            int r = take_format(c);
            if (r != KEEPIN_MP3_OK) return r;
        } else if (o != AMEDIACODEC_INFO_TRY_AGAIN_LATER && o != AMEDIACODEC_INFO_OUTPUT_BUFFERS_CHANGED) {
            return fail(c, "the decoder stopped", (int)o);
        } else if (now_ms() - last > PATIENCE_MS) {
            return fail(c, "the decoder gives nothing", 0);
        }
    }
}

int keepin_mp3_available(void) { return 1; }

int keepin_mp3(const char *in, const char *out, keepin_mp3_state *st) {
    conversion c = {.st = st, .fd = -1};
    int r = open_media(&c, in);
    if (r == KEEPIN_MP3_OK && !(c.out = fopen(out, "wbe"))) r = fail_write(&c);
    if (r == KEEPIN_MP3_OK) r = run(&c);
    if (c.out && fclose(c.out) != 0 && r == KEEPIN_MP3_OK) r = fail_write(&c);
    if (c.lame) lame_close(c.lame);
    if (c.started) AMediaCodec_stop(c.codec);
    if (c.codec) AMediaCodec_delete(c.codec);
    if (c.ex) AMediaExtractor_delete(c.ex);
    if (c.fd >= 0) close(c.fd);
    free(c.mp3);
    return r;
}

#else /* built without LAME */

int keepin_mp3_available(void) { return 0; }

int keepin_mp3(const char *in, const char *out, keepin_mp3_state *st) {
    (void)in;
    (void)out;
    (void)st;
    return KEEPIN_MP3_MEDIA;
}

#endif
