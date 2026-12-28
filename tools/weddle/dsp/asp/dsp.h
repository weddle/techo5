#ifndef TECHO5_VOICE_DSP_H
#define TECHO5_VOICE_DSP_H

#include <stdbool.h>
#include <stdint.h>

enum {
    RATE = 16000, SAMPLES = 320, MICS = 7, REFS = 2,
    MAX_INPUT = SAMPLES * (MICS + REFS) * 3, OUTPUT = SAMPLES * 2,
    PLAYING = 1, LISTENING = 4,
    HOP = 64, FFT = 2 * HOP, BINS = HOP + 1, PARTS = 16,
    MAX_LAG = 8, LATENCY = MAX_LAG + 2, HISTORY = LATENCY * 2
};

typedef struct {
    enum { BISCUIT, CROWN, RADAR, CHECKERS, CRUMPET } board;
    enum { LOOPBACK, SOFTWARE, PAIRED } reference;
    int mics, anchor, lag;
    float radius_mm, bearing;
    float trim[MICS];                 // linear gain, in descriptor order
    float step, residual_floor, gain;
} Profile;

extern const Profile selected;
bool valid_profile(const Profile *p);

typedef struct { float re, im; } Complex;
typedef Complex Spectrum[BINS];
typedef Spectrum Paths[REFS][PARTS];

typedef struct {
    Paths x, gradient;
    int tail[REFS], steer_hold;
    bool rank_one, suspect;
    uint8_t history;
    float previous[REFS][HOP];
    int head;
} Render;

typedef struct {
    Render render;
    Paths weights[MICS], probe;
    int probe_rotation, explained;
    float leak, suppression;
    int hold, rotation, coherent_hops;
    bool locked;
} Echo;

typedef struct {
    float mic[MICS][HISTORY + SAMPLES];
    float ref[REFS][SAMPLES];
    float offset[MICS];
    int ref_hold;
    float balance[MICS], lead[MICS];
    float level;
    Echo echo;
} Stream;

typedef struct {
    const Profile *profile;
    bool mic_only;
    Complex twiddle[HOP];
    int reverse[HOP];
    float x[MICS], y[MICS];
    Stream stream;
} Dsp;

void echo_init(Dsp *d);
bool cancel_echo(Dsp *d, unsigned flags, bool clipped);
bool dsp_init(Dsp *d, const Profile *profile);
void dsp_reset(Dsp *d);
bool dsp_process(Dsp *d, const uint8_t *pcm, unsigned flags, uint8_t out[OUTPUT]);

#endif
