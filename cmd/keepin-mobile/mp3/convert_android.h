#ifndef KEEPIN_MP3_H
#define KEEPIN_MP3_H

#include <stdint.h>

enum { KEEPIN_MP3_OK, KEEPIN_MP3_MEDIA, KEEPIN_MP3_WRITE };

/* What Go and the conversion share while it runs; us and stop atomically. */
typedef struct {
    int64_t us;    /* of the recording, done */
    int32_t stop;  /* set by Go to end it */
    int32_t err;   /* errno, or the media library's or LAME's code */
    char why[96];
} keepin_mp3_state;

int keepin_mp3_available(void);
int keepin_mp3(const char *in, const char *out, keepin_mp3_state *st);

#endif
