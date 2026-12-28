// Link two builds of dsp.c: the original and a renamed copy using Rust AEC.
// Synthetic PCM only. Compare after every operation, including resets.
#include "dsp.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

extern bool rust_init(Dsp *, const Profile *);
extern void rust_reset(Dsp *);
extern bool rust_process(Dsp *, const uint8_t *, unsigned, uint8_t *);

static Dsp baseline, candidate;
static uint8_t input[MAX_INPUT];
static int frame, locked, suppressed, probing, steering_held, suspect;
static const char *scene;

static void compare(const char *field, const void *c, const void *rust, size_t size)
{
    if (!memcmp(c, rust, size))
        return;
    const unsigned char *a = c, *b = rust;
    size_t i = 0;
    while (a[i] == b[i])
        ++i;
    fprintf(stderr, "board=%d frame=%d %s: %s byte %zu C=%02x Rust=%02x\n",
            selected.board, frame, scene, field, i, a[i], b[i]);
    exit(EXIT_FAILURE);
}

// Bitwise (including signed zero), but never compare struct padding.
_Static_assert(sizeof(Complex) == 2 * sizeof(float), "padded spectrum");
static void compare_state(void)
{
#define CHECK(f) compare(#f, &baseline.f, &candidate.f, sizeof baseline.f)
    CHECK(mic_only);
    CHECK(twiddle);
    CHECK(reverse);
    CHECK(x);
    CHECK(y);
    CHECK(stream.mic);  // residual and beam history, before output quantization
    CHECK(stream.ref);
    CHECK(stream.offset);
    CHECK(stream.ref_hold);
    CHECK(stream.balance);
    CHECK(stream.lead);
    CHECK(stream.level);
    CHECK(stream.echo.render.x);
    CHECK(stream.echo.render.gradient);
    CHECK(stream.echo.render.tail);
    CHECK(stream.echo.render.steer_hold);
    CHECK(stream.echo.render.rank_one);
    CHECK(stream.echo.render.suspect);
    CHECK(stream.echo.render.history);
    CHECK(stream.echo.render.previous);
    CHECK(stream.echo.render.head);
    CHECK(stream.echo.weights);
    CHECK(stream.echo.probe);
    CHECK(stream.echo.probe_rotation);
    CHECK(stream.echo.explained);
    CHECK(stream.echo.leak);
    CHECK(stream.echo.suppression);
    CHECK(stream.echo.hold);
    CHECK(stream.echo.rotation);
    CHECK(stream.echo.coherent_hops);
    CHECK(stream.echo.locked);
#undef CHECK
}

// Use integer synthesis so all hosts see the same signed 24-bit samples.
static int noise(void)
{
    static uint32_t seed = 818;
    seed = 1664525u * seed + 1013904223u;
    return (int)(seed >> 11) - (1 << 20);
}

static void put(int i, int lane, int value)
{
    int n = selected.mics;
    uint32_t v = (uint32_t)value;
    uint8_t *p;
    if (selected.reference == PAIRED) {
        if (lane >= n) {
            p = input + 4 * (SAMPLES * n + i) + 2 * (lane - n);
            p[0] = (uint8_t)(v >> 8);
            p[1] = (uint8_t)(v >> 16);
            return;
        }
        p = input + 4 * (i * n + lane);
        *p++ = 0x55;  // nonzero padding even on mute
    } else {
        p = input + 3 * (i * (n + REFS) + lane);
    }
    p[0] = (uint8_t)v;
    p[1] = (uint8_t)(v >> 8);
    p[2] = (uint8_t)(v >> 16);
}

enum Scene {
    SILENCE, MONO, LOUDER, STEREO, TALK, LAST_HOP_JUMP, DELAYED, REF_LOSS,
    MUTE, ANTI, CORRELATED, LEFT_ONLY, RAIL_MIC, RAIL_REF, TINY, WEAK, NOISE
};

static void synthesize(enum Scene mode)
{
    enum { RING = PARTS * HOP };
    static int left[RING], right[RING];
    for (int i = 0; i < SAMPLES; ++i) {
        int l = noise(), r = noise(), rail = i % 2 ? -8388608 : 8388607;
        switch (mode) {
        case SILENCE: l = r = 0; break;
        case MONO: case LOUDER: r = l; break;
        case ANTI: r = -l; break;
        case CORRELATED: r = l / 2 + r / 64; break;
        case LEFT_ONLY: r = 0; break;
        case RAIL_REF: r = rail; break;
        case TINY: l = r = i % 2 ? -256 : 256; break;
        case WEAK: l /= 512; r /= 512; break;
        case NOISE: l *= 7; r *= 7; break;
        default: break;
        }
        int t = (frame * SAMPLES + i) % RING;
        left[t] = l;
        right[t] = r;
        // A lost reference timestamp does not interrupt the loudspeaker.
        put(i, selected.mics, mode == REF_LOSS ? 0 : l);
        put(i, selected.mics + 1, mode == REF_LOSS ? 0 : r);
        bool jump = mode == DELAYED || (mode == LAST_HOP_JUMP && i >= SAMPLES - HOP);
        int j = t + RING - (jump ? 141 : 53);
        int near = mode == TALK ? noise() / 4 : 0;
        for (int m = 0; m < selected.mics; ++m) {
            int mic = (-9 * left[(j - m) % RING] + 6 * right[(j - 19 - 2 * m) % RING]
                       + 2 * left[(j - 685) % RING]) / 32 + near;
            if (mode == LOUDER) mic *= 2;
            if (mode == MUTE || mode == SILENCE) mic = 0;
            if (mode == RAIL_MIC && m == selected.anchor) mic = rail;
            if (mode == TINY || mode == WEAK || mode == NOISE) mic = 7 * noise();
            put(i, m, mic);
        }
    }
}

static void run(const char *name, enum Scene mode, int count, unsigned flags)
{
    scene = name;
    for (int i = 0; i < count; ++i, ++frame) {
        uint8_t a[OUTPUT], b[OUTPUT];
        synthesize(mode);
        bool c = dsp_process(&baseline, input, flags, a);
        bool rust = rust_process(&candidate, input, flags, b);
        if (!c || !rust) {
            fprintf(stderr, "frame=%d %s: process C=%d Rust=%d\n", frame, scene, c, rust);
            exit(EXIT_FAILURE);
        }
        compare("PCM", a, b, OUTPUT);
        compare_state();
        const Echo *e = &baseline.stream.echo;
        locked += e->locked;
        suppressed += e->suppression < 1;
        probing += e->probe_rotation != 0;
        steering_held += e->render.steer_hold != 0;
        suspect += e->render.suspect;
    }
}

int main(void)
{
    scene = "init";
    if (!dsp_init(&baseline, &selected) || !rust_init(&candidate, &selected)) {
        fprintf(stderr, "board=%d: initialization failed\n", selected.board);
        return EXIT_FAILURE;
    }
    compare_state();
#define RUN(mode, n, flags) run(#mode, mode, n, flags)
    RUN(SILENCE, 2, 0);
    RUN(MONO, 96, PLAYING);
    RUN(LOUDER, 3, PLAYING | LISTENING);
    RUN(LOUDER, 40, PLAYING);
    RUN(MONO, 40, PLAYING);
    RUN(TALK, 14, PLAYING);  // expose the hidden stereo path during double talk
    RUN(STEREO, 130, PLAYING);
    RUN(TALK, 8, PLAYING | LISTENING);
    RUN(STEREO, 12, PLAYING);
    RUN(LAST_HOP_JUMP, 1, PLAYING);
    RUN(DELAYED, 100, PLAYING);
    RUN(REF_LOSS, 28, PLAYING);
    RUN(STEREO, 80, PLAYING);
    RUN(RAIL_MIC, 3, PLAYING);
    RUN(RAIL_REF, 3, PLAYING);
    RUN(MUTE, 2, PLAYING);
    RUN(ANTI, 36, PLAYING);
    RUN(MONO, 16, PLAYING);
    RUN(LEFT_ONLY, 12, PLAYING);
    RUN(CORRELATED, 15, PLAYING);
    scene = "reset";
    dsp_reset(&baseline);
    rust_reset(&candidate);
    compare_state();
    RUN(TINY, 4, 0);
    RUN(WEAK, 16, PLAYING);
    RUN(NOISE, 12, 0);
    RUN(STEREO, 35, PLAYING);
#undef RUN
    printf("board=%d frames=%d pcm_bytes=%d locked=%d suppressed=%d shadow=%d "
           "steer_hold=%d suspect=%d\n", selected.board, frame, frame * OUTPUT,
           locked, suppressed, probing, steering_held, suspect);
    if (!locked || !suppressed || !probing || !steering_held) {
        fprintf(stderr, "incomplete AEC exercise\n");
        return EXIT_FAILURE;
    }
    return EXIT_SUCCESS;
}
