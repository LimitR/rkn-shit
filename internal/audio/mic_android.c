// mic_android.c — AAudio microphone recorder for Android (API 26+).
// Records at 48000 Hz, mono, 16-bit signed PCM.
// Delivers frames of 960 samples (20 ms) via a ring buffer.
// Uses VOICE_COMMUNICATION input preset (API 28+) which enables hardware AEC,
// noise suppression and AGC. Silently skipped on API 26-27.
// Build flag: android (via CGo in pcm_android.go).

#include <aaudio/AAudio.h>
#include <android/log.h>
#include <pthread.h>
#include <string.h>
#include <stdint.h>

#define LOG_TAG "rknshit-mic"
#define LOGI(...) __android_log_print(ANDROID_LOG_INFO,  LOG_TAG, __VA_ARGS__)
#define LOGE(...) __android_log_print(ANDROID_LOG_ERROR, LOG_TAG, __VA_ARGS__)

#define FRAME_SZ  960   /* 48000 Hz × 20 ms */
#define RING_CAP  8     /* ready-frames ring buffer depth */

static int16_t ring[RING_CAP][FRAME_SZ];
static int ringWr = 0, ringRd = 0, ringN = 0;

static pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t  cv = PTHREAD_COND_INITIALIZER;

static AAudioStream *gStream = NULL;
static int gClosed = 0; /* set to 1 by mic_close to unblock mic_read */

/* AAudio data callback — called from a high-priority audio thread.
 * AAudio delivers exactly FRAME_SZ frames per call (we requested it).
 * If it delivers more, we process full FRAME_SZ chunks and discard the tail. */
static aaudio_data_callback_result_t onAudioData(
        AAudioStream *stream, void *userData,
        void *audioData, int32_t numFrames) {
    (void)stream; (void)userData;

    const int16_t *src = (const int16_t *)audioData;
    int remaining = numFrames;

    while (remaining >= FRAME_SZ) {
        pthread_mutex_lock(&mu);
        memcpy(ring[ringWr], src, FRAME_SZ * sizeof(int16_t));
        ringWr = (ringWr + 1) % RING_CAP;
        if (ringN < RING_CAP) {
            ringN++;
        } else {
            ringRd = (ringRd + 1) % RING_CAP; /* drop oldest on overrun */
        }
        pthread_cond_signal(&cv);
        pthread_mutex_unlock(&mu);

        src       += FRAME_SZ;
        remaining -= FRAME_SZ;
    }

    return AAUDIO_CALLBACK_RESULT_CONTINUE;
}

/* Stops and closes the AAudio stream. Wakes any thread blocked in mic_read.
 * Safe to call when gStream is NULL. */
void mic_close(void) {
    /* Signal gClosed first so any goroutine waiting in mic_read unblocks
     * before we tear down the stream. */
    pthread_mutex_lock(&mu);
    gClosed = 1;
    pthread_cond_broadcast(&cv);
    pthread_mutex_unlock(&mu);

    if (gStream) {
        AAudioStream_requestStop(gStream);
        AAudioStream_close(gStream); /* blocks until in-flight callback returns */
        gStream = NULL;
        LOGI("mic_close: done");
    }
}

/* Opens the microphone via AAudio. Returns 0 on success, negative on error. */
int mic_open(void) {
    mic_close();
    ringWr = 0; ringRd = 0; ringN = 0; gClosed = 0;

    AAudioStreamBuilder *builder;
    aaudio_result_t r = AAudio_createStreamBuilder(&builder);
    if (r != AAUDIO_OK) {
        LOGE("AAudio_createStreamBuilder failed: %s (%d)",
             AAudio_convertResultToText(r), r);
        return -1;
    }

    AAudioStreamBuilder_setDirection(builder, AAUDIO_DIRECTION_INPUT);
    AAudioStreamBuilder_setSampleRate(builder, 48000);
    AAudioStreamBuilder_setChannelCount(builder, 1);
    AAudioStreamBuilder_setFormat(builder, AAUDIO_FORMAT_PCM_I16);
    AAudioStreamBuilder_setDataCallback(builder, onAudioData, NULL);
    /* Request FRAME_SZ frames per callback so onAudioData always gets 960 samples. */
    AAudioStreamBuilder_setFramesPerDataCallback(builder, FRAME_SZ);

    /* VOICE_COMMUNICATION preset: hardware AEC, NS, AGC (API 28+).
     * Guarded at compile time so builds targeting API 26-27 are unaffected. */
#if __ANDROID_API__ >= 28
    AAudioStreamBuilder_setInputPreset(builder, AAUDIO_INPUT_PRESET_VOICE_COMMUNICATION);
#endif

    r = AAudioStreamBuilder_openStream(builder, &gStream);
    AAudioStreamBuilder_delete(builder);
    if (r != AAUDIO_OK) {
        LOGE("AAudioStreamBuilder_openStream failed: %s (%d)",
             AAudio_convertResultToText(r), r);
        gStream = NULL;
        return -2;
    }

    r = AAudioStream_requestStart(gStream);
    if (r != AAUDIO_OK) {
        LOGE("AAudioStream_requestStart failed: %s (%d)",
             AAudio_convertResultToText(r), r);
        AAudioStream_close(gStream);
        gStream = NULL;
        return -3;
    }

    LOGI("mic_open: AAudio recording started at 48 kHz mono, frame=%d samples", FRAME_SZ);
    return 0;
}

/* Blocks until one 960-sample frame is ready (returns 0) or the stream is
 * closed (returns 1). On close, *out is filled with silence so the caller
 * can detect the condition and stop without reading garbage audio. */
int mic_read(int16_t *out) {
    pthread_mutex_lock(&mu);
    while (ringN == 0 && !gClosed) {
        pthread_cond_wait(&cv, &mu);
    }
    if (gClosed) {
        memset(out, 0, FRAME_SZ * sizeof(int16_t));
        pthread_mutex_unlock(&mu);
        return 1; /* closed — caller should stop */
    }
    memcpy(out, ring[ringRd], FRAME_SZ * sizeof(int16_t));
    ringRd = (ringRd + 1) % RING_CAP;
    ringN--;
    pthread_mutex_unlock(&mu);
    return 0;
}
