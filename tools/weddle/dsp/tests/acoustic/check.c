// Deterministic, entirely synthetic microphone and render signals.
#include "dsp.h"
#include "fft.h"

#include <assert.h>
#include <math.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static Dsp dsp;
static uint8_t input[MAX_INPUT], output[OUTPUT];
static uint32_t seed;

static float noise(void)
{
    seed = 1664525u * seed + 1013904223u;
    return (int)(seed >> 8) / 8388608.0f - 1;
}

static void put(int i, int c, float value)
{
    assert(value >= -1 && value <= 1);
    uint32_t v = (uint32_t)(int)(value * 8388607);
    uint8_t *b;
    if (dsp.profile->board == CRUMPET) {
        if (c >= 4) {
            b = input + SAMPLES * 16 + 4 * i + 2 * (c - 4);
            uint16_t ref = (uint16_t)(int)(value * 32767);
            b[0] = (uint8_t)ref;
            b[1] = (uint8_t)(ref >> 8);
            return;
        }
        b = input + 16 * i + 4 * c;
        *b++ = 0x55;
    } else {
        b = input + 3 * (i * (dsp.profile->mics + REFS) + c);
    }
    b[0] = (uint8_t)v;
    b[1] = (uint8_t)(v >> 8);
    b[2] = (uint8_t)(v >> 16);
}

static int get(int i)
{
    int y = output[i * 2] | output[i * 2 + 1] << 8;
    return y >= 32768 ? y - 65536 : y;
}

static void process(unsigned flags)
{
    assert(dsp_process(&dsp, input, flags, output));
    for (int i = 0; i < SAMPLES; ++i)
        assert(abs(get(i)) <= 31458);
}

// Compare every nonredundant bin with the mathematical DFT, independently
// of the optimized inverse. Exercise DC, Nyquist and null input halves.
static void transforms(void)
{
    float x[FFT], y[FFT];
    Spectrum bins;
    seed = 113;
    double worst = 0;
    for (int mode = 0; mode < 5; ++mode) {
        for (int i = 0; i < FFT; ++i) {
            x[i] = mode == 0 ? 1 : mode == 1 ? (i % 2 ? -1 : 1) : noise();
            if ((mode == 2 && i < HOP) || (mode == 3 && i >= HOP))
                x[i] = 0;
        }
        forward(&dsp, mode == 2 ? NULL : x, mode == 3 ? NULL : x + HOP, bins);
        for (int k = 0; k < BINS; ++k) {
            double re = 0, im = 0;
            for (int i = 0; i < FFT; ++i) {
                double angle = -6.283185307179586 * k * i / FFT;
                re += x[i] * cos(angle);
                im += x[i] * sin(angle);
            }
            worst = fmax(worst, hypot(re - bins[k].re, im - bins[k].im));
        }
        inverse(&dsp, bins, 0, y);
        inverse(&dsp, bins, HOP, y + HOP);
        for (int i = 0; i < FFT; ++i)
            assert(fabsf(x[i] - y[i]) < 2e-6f);
    }
    printf("  max DFT error %.7f\n", worst);
    assert(worst < 0.00002);
}

static void bass_and_bias(const Profile *p)
{
    // Test actual waveform error, including phase and gain.
    dsp_reset(&dsp);
    memset(input, 0, sizeof input);
    double signal = 0, error = 0;
    for (int f = 0; f < 28; ++f) {
        for (int i = 0; i < SAMPLES; ++i) {
            double x = 0.01 * sin((6.283185307179586 / 128) * (f * SAMPLES + i));
            for (int m = 0; m < p->mics; ++m)
                put(i, m, f >= 24 ? 0.02 : x);
        }
        process(0);
        if (f < 24) {
            for (int i = LATENCY; i < SAMPLES; ++i) {
                double target = 0.01 * sin((6.283185307179586 / 128) * (f * SAMPLES + i - LATENCY));
                double diff = get(i) / (32768.0 * p->gain) - target;
                error += diff * diff;
                signal += target * target;
            }
        } else {
            assert(abs(get(SAMPLES - 1)) <= 2);
        }
    }
    // A single bass-heavy block with a large nonzero mean is not a
    // persistent bias. A fast update here can pollute many future frames.
    dsp_reset(&dsp);
    for (int i = 0; i < SAMPLES; ++i) {
        float x = 0.007f + 0.01f * sinf(6.2831853f * i / 160);
        for (int m = 0; m < p->mics; ++m)
            put(i, m, x);
    }
    process(PLAYING);
    for (int m = 0; m < p->mics; ++m)
        assert(fabsf(dsp.stream.offset[m]) < 0.0002f);
    printf("  125 Hz signal/error %.2f dB, DC step rejected\n", 10 * log10(signal / error));
    assert(signal > 10000 * error);
}

static void config(const Profile *p)
{
    assert(!valid_profile(NULL));
    assert(valid_profile(p));
    Profile q = *p;
    q.reference = p->reference == SOFTWARE ? LOOPBACK : SOFTWARE;
    assert(!dsp_init(&dsp, &q));
    q = *p;
    q.anchor = q.mics;
    assert(!valid_profile(&q));
    q = *p;
    q.trim[1] = NAN;
    assert(!valid_profile(&q));
    q = *p;
    q.step = 1.2f;
    assert(!valid_profile(&q));
    q = *p;
    q.gain = INFINITY;
    assert(!valid_profile(&q));
    q = *p;
    q.residual_floor = 0;
    assert(!valid_profile(&q));
    q = *p;
    q.lag = MAX_LAG + 1;
    assert(!valid_profile(&q));
    q = *p;
    q.bearing = p->board == RADAR ? 108 : 150;
    assert(!valid_profile(&q));
    q = *p;
    q.radius_mm = p->radius_mm ? 0 : 36;
    assert(!valid_profile(&q));
}

static void calibration(const Profile *p)
{
    seed = 81;
    float sensitivity[MICS];
    for (int m = 0; m < p->mics; ++m)
        sensitivity[m] = 0.60f + 0.8f * m / (p->mics - 1);
    dsp_reset(&dsp);
    memset(input, 0, sizeof input);
    for (int f = 0; f < 90; ++f) {
        for (int i = 0; i < SAMPLES; ++i) {
            float v = 0.01f * noise();
            for (int m = 0; m < p->mics; ++m)
                put(i, m, v * sensitivity[m]);
        }
        process(f < 5 ? PLAYING : 0);
        if (f < 5)
            assert(dsp.stream.balance[0] == 1);
    }
    float min = 2, max = 0;
    for (int m = 0; m < p->mics; ++m) {
        float value = sensitivity[m] * dsp.stream.balance[m];
        min = fminf(min, value);
        max = fmaxf(max, value);
    }
    printf("  sensitivity spread %.2f -> %.3f dB\n",
           20 * log10(1.4 / 0.6), 20 * log10(max / min));
    assert(max / min < 1.01f && min > 0.99f);
}

// A non-periodic combination within the speech band. Fractional delays are
// synthesized analytically rather than using the helper's interpolation.
static double voice(double t)
{
    return 0.009 * sin(0.139 * t) + 0.007 * sin(0.312 * t) +
           0.004 * sin(0.85 * t) + 0.003 * cos(1.31 * t) + 0.002 * cos(1.62 * t);
}

static void directions(const Profile *p)
{
    double worst = 0, min_corr = 1, advantage = 100;
    for (int a = 0; a < 12; ++a) {
        dsp_reset(&dsp);
        memset(input, 0, sizeof input);
        float lead[MICS] = {0};
        if (p->board == BISCUIT || p->board == RADAR) {
            int first = p->board == BISCUIT ? 108 : 150;
            assert(p->bearing == first && p->radius_mm == 36);
            assert(fabs(dsp.x[0] - cos(first * 0.01745329252)) < 1e-5);
            for (int m = 0; m < 6; ++m)
                lead[m] = 1.6793 * cos((a * 30 - first - m * 60) * 0.01745329252);
        } else {
            // Arbitrary port ordering and relative delays. No Crown azimuth.
            lead[1] = (a - (p->board == CHECKERS && a >= 6 ? 5 : 6)) * 1.25f;
            lead[2] = (5 - a) * 0.9f;
            lead[3] = (a % 4 - 2) * 1.6f;
        }
        double yy = 0, vv = 0, yv = 0, plain = 0, steered = 0;
        for (int f = 0; f < 4; ++f) {
            for (int i = 0; i < SAMPLES; ++i)
                for (int m = 0; m < p->mics; ++m)
                    put(i, m, voice(f * SAMPLES + i + lead[m]));
            process(0);
            for (int i = 0; i < SAMPLES; ++i) {
                int t = f * SAMPLES + i - LATENCY;
                double v = voice(t), y = get(i) / (32768.0 * p->gain);
                double avg = 0;
                for (int m = 0; m < p->mics; ++m)
                    avg += voice(t + lead[m]) / p->mics;
                // Score both sums directly against clean speech.
                if (i < 48)
                    continue;
                yy += y * y;
                vv += v * v;
                yv += y * v;
                plain += (avg - v) * (avg - v);
                steered += (y - v) * (y - v);
            }
        }
        for (int m = 0; m < p->mics; ++m)
            worst = fmax(worst, fabs(dsp.stream.lead[m] - lead[m]));
        min_corr = fmin(min_corr, yv / sqrt(yy * vv));
        advantage = fmin(advantage, 10 * log10(plain / steered));
    }
    printf("  12 directions/lead patterns: worst %.3f samples, min corr %.4f, "
           "min error reduction vs average %.2f dB\n", worst, min_corr, advantage);
    assert(worst < 0.35 && min_corr > 0.97 && advantage > 1);
}

enum Mode { BOTH, LEFT, RIGHT, MONO, LEFT_HOT, RIGHT_HOT, CORRELATED, ANTI };
static float render[REFS][2048];

static void path_frame(const Profile *p, enum Mode mode, int f, bool talk, int shift)
{
    int lag = (p->board == BISCUIT ? 33 : 91) + shift;
    for (int i = 0; i < SAMPLES; ++i) {
        int t = f * SAMPLES + i;
        float l = mode == RIGHT ? 0 : 0.10f * noise();
        float r = mode == LEFT ? 0 : mode == MONO ? l : 0.09f * noise();
        if (mode == LEFT_HOT)
            r = 0.25f * l;
        if (mode == RIGHT_HOT)
            l = 0.25f * r;
        if (mode == CORRELATED)
            r = 0.7f * l + 0.06f * r;
        if (mode == ANTI)
            r = -l;
        render[0][t % 2048] = l;
        render[1][t % 2048] = r;
        put(i, p->mics, l);
        put(i, p->mics + 1, r);
        for (int m = 0; m < p->mics; ++m) {
            int j = t + 2048 - lag;
            float v = -0.28f * render[0][(j - m) % 2048] +
                       0.19f * render[1][(j - 19 - 2 * m) % 2048] +
                       0.06f * render[0][(j - 685) % 2048] +
                       0.04f * render[1][(j - 443) % 2048];
            put(i, m, v + (talk ? voice(t) : 0));
        }
    }
}

static void echo_frame(const Profile *p, enum Mode mode, int f, bool talk)
{
    path_frame(p, mode, f, talk, 0);
}

static double echo_mic0(const Profile *p, int t)
{
    int lag = t + 2048 - (p->board == BISCUIT ? 33 : 91);
    return -0.28 * render[0][lag % 2048] +
           0.19 * render[1][(lag - 19) % 2048] +
           0.06 * render[0][(lag - 685) % 2048] +
           0.04 * render[1][(lag - 443) % 2048];
}

// For a digitally silent interval report a conservative bound using
// one S16 output count RMS. Avoid scoring a divide-by-zero guard.
static double reduction_db(double before, double after, int frames, float gain)
{
    double lsb = 1 / (32768.0 * gain);
    return 10 * log10(before / fmax(after, frames * SAMPLES * lsb * lsb));
}

static double echo_test(const Profile *p, enum Mode mode, bool suppress)
{
    static Spectrum saved[MICS][REFS][PARTS];
    Profile q = *p;
    if (!suppress)
        q.residual_floor = 1;
    assert(dsp_init(&dsp, &q));
    seed = 5303;
    memset(render, 0, sizeof render);
    double before = 0, after = 0, yy = 0, vv = 0, yv = 0;
    for (int f = 0; f < 130; ++f) {
        bool talk = f >= 100 && f < 120;
        echo_frame(p, mode, f, talk);
        if (f == 100)
            memcpy(saved, dsp.stream.echo.weights, sizeof saved);
        process(PLAYING);
        if ((f >= 80 && f < 100) || f >= 124) {
            for (int i = 0; i < SAMPLES; ++i) {
                int t = f * SAMPLES + i;
                double v = echo_mic0(p, t);
                before += v * v;
                double y = get(i) / (32768.0 * q.gain);
                after += y * y;
            }
        }
        if (talk) {
            for (int i = LATENCY; i < SAMPLES; ++i) {
                double v = voice(f * SAMPLES + i - LATENCY);
                double y = get(i) / (32768.0 * q.gain);
                vv += v * v;
                yy += y * y;
                yv += v * y;
            }
        }
        if (f == 119)
            assert(!memcmp(saved, dsp.stream.echo.weights, sizeof saved));
    }
    double reduction = 10 * log10(before / (after + 1e-15));
    double corr = yv / sqrt(yy * vv), gain = 20 * log10(yv / vv);
    printf("  %s%s: MIC0/output %.1f dB, double-talk corr %.4f, speech gain %+.2f dB\n",
           (const char *[]){"stereo", "left", "right", "dual mono",
                            "left hot", "right hot", "correlated", "opposite"}[mode],
           suppress ? "" : " (no suppressor)", reduction, corr, gain);
    assert(reduction > 22 && corr > 0.97 && fabs(gain) < 1.0);
    assert(dsp_init(&dsp, p));
    return reduction;
}

static double speech_correlation(void)
{
    double vv = 0, yy = 0, yv = 0;
    for (int i = 90; i < SAMPLES; ++i) {
        double v = voice(i - LATENCY), y = get(i);
        vv += v * v;
        yy += y * y;
        yv += v * y;
    }
    return yv / sqrt(yy * vv);
}

static void failures(const Profile *p)
{
    dsp_reset(&dsp);
    for (int f = 0; f < 4; ++f) {
        echo_frame(p, BOTH, f, false);
        process(PLAYING | LISTENING);
        assert(dsp.stream.echo.rotation == 0);
    }
    process(PLAYING);
    assert(dsp.stream.echo.rotation != 0);
    // Loss of both render channels must not synthesize old echo.
    memset(input, 0, sizeof input);
    for (int i = 0; i < SAMPLES; ++i)
        for (int m = 0; m < p->mics; ++m)
            put(i, m, voice(i));
    process(PLAYING);
    assert(dsp.stream.echo.suppression == 1);
    assert(speech_correlation() > 0.95);
    // One rail-stuck lane, then all clipped, with alternating polarity.
    for (int i = 0; i < SAMPLES; ++i)
        put(i, 1, -1);
    process(0);
    assert(speech_correlation() > 0.95);
    for (int i = 0; i < SAMPLES; ++i)
        for (int m = 0; m < p->mics; ++m)
            put(i, m, i % 2 ? -1 : 1);
    process(0);
    // Release from a stuck ADC can produce a large DC-blocker transient.
    // Its peak must not wrap the remaining samples or reverse polarity.
    assert(get(100) > 0 && get(101) < 0);
    dsp_reset(&dsp);
    process(0);
    assert(get(100) > 30000 && get(101) < -30000);
    for (int f = 0; f < 40; ++f) {
        for (size_t i = 0; i < sizeof input; ++i)
            input[i] = (uint8_t)(127 * noise() + 128);
        process(0);
    }
}

// Move both paths by more than one hop without flagging a gap. Verify
// cancellation and a new interruption after each move, in both directions.
static void path_changes(const Profile *p)
{
    seed = 731;
    dsp_reset(&dsp);
    memset(render, 0, sizeof render);
    for (int phase = 0; phase < 3; ++phase) {
        int shift = phase == 1 ? 85 : 0;
        double before = 0, after = 0, vv = 0, yy = 0, yv = 0;
        for (int f = 0; f < 132; ++f) {
            int frame = 132 * phase + f;
            bool talk = f >= 120;
            path_frame(p, BOTH, frame, talk, shift);
            process(PLAYING);
            if (f < 100)
                continue;
            for (int i = 0; i < SAMPLES; ++i) {
                int t = frame * SAMPLES + i;
                double y = get(i) / (32768.0 * p->gain);
                if (!talk) {
                    double x = echo_mic0(p, t - shift);
                    before += x * x;
                    after += y * y;
                } else if (i >= LATENCY) {
                    double v = voice(t - LATENCY);
                    vv += v * v;
                    yy += y * y;
                    yv += y * v;
                }
            }
        }
        double db = reduction_db(before, after, 20, p->gain);
        double corr = yv / sqrt(yy * vv);
        printf("  delay +%d: %.1f dB, speech correlation %.4f\n", shift, db, corr);
        assert(db > 25 && corr > 0.97 && fabs(20 * log10(yv / vv)) < 0.5);
    }
    // End on one uncorrelated hop. A listening turn must cancel the
    // pending path change and keep every transfer function intact.
    Echo *e = &dsp.stream.echo;
    echo_frame(p, BOTH, 396, false);
    for (int i = SAMPLES - HOP; i < SAMPLES; ++i)
        for (int m = 0; m < p->mics; ++m)
            put(i, m, 0.015f * noise());
    process(PLAYING);
    assert(e->render.suspect && e->locked);
    static Paths saved[MICS];
    memcpy(saved, e->weights, sizeof saved);
    path_frame(p, BOTH, 397, false, 85);
    process(PLAYING | LISTENING);
    assert(!e->render.suspect && !memcmp(saved, e->weights, sizeof saved));
}

static void interrupt_playback(const Profile *p)
{
    // Speech starts while playback continues. Loss of both reference lanes
    // then silences REF even though the speaker flag is still set.
    dsp_reset(&dsp);
    memset(render, 0, sizeof render);
    seed = 93;
    for (int f = 0; f < 100; ++f) {
        echo_frame(p, BOTH, f, false);
        process(PLAYING);
    }
    assert(dsp.stream.echo.locked && dsp.stream.echo.suppression < 0.8f);
    echo_frame(p, BOTH, 100, true);
    process(PLAYING);
    assert(dsp.stream.echo.suppression == 1);
    double yy = 0, yv = 0, vv = 0;
    for (int i = LATENCY; i < SAMPLES; ++i) {
        double v = voice(100 * SAMPLES + i - LATENCY);
        double y = get(i) / (32768.0 * p->gain);
        yy += y * y;
        yv += y * v;
        vv += v * v;
    }
    assert(yv / sqrt(yy * vv) > 0.95 && yv / vv > 0.92);
    for (int i = 0; i < SAMPLES; ++i) {
        for (int m = 0; m < p->mics; ++m)
            put(i, m, voice(i) * (m ? 1 : 0.6f));
        put(i, p->mics, 0);
        put(i, p->mics + 1, 0);
    }
    process(PLAYING);
    assert(speech_correlation() > 0.95 && dsp.stream.balance[0] == 1);
    assert(dsp.stream.echo.render.head == 0);
    // The shorter unflagged dropout must not recalibrate on a speaker.
    for (int f = 1; f < RATE / (2 * SAMPLES); ++f) {
        process(0);
        assert(dsp.stream.balance[0] == 1);
    }
    process(0);
    assert(dsp.stream.balance[0] > 1);
    printf("  playback interruption: first block correlation %.4f, REF dropout OK\n",
           yv / sqrt(yy * vv));
}

static void volume_steps(const Profile *p)
{
    // The reference is upstream of the gain. Double then halve that gain
    // without a gap, keeping the same render level and impulse response.
    float ring[128] = {0};
    seed = 77;
    dsp_reset(&dsp);
    double reduction[3];
    for (int phase = 0; phase < 3; ++phase) {
        double before = 0, after = 0;
        for (int f = 0; f < 75; ++f) {
            for (int i = 0; i < SAMPLES; ++i) {
                int t = (phase * 75 + f) * SAMPLES + i;
                float x = 0.2f * noise();
                ring[t % 128] = x;
                float y = ring[(t + 128 - 55) % 128] * (phase == 1 ? -0.2f : -0.1f);
                for (int m = 0; m < p->mics; ++m)
                    put(i, m, y);
                put(i, p->mics, x);
                put(i, p->mics + 1, x);
                if (f >= 65)
                    before += y * y;
            }
            // Switching gain during an active listening turn must not
            // update either the main weights or the recovery filter.
            if (phase && f < 3) {
                static Paths held[MICS];
                if (!f)
                    memcpy(held, dsp.stream.echo.weights, sizeof held);
                process(PLAYING | LISTENING);
                assert(!memcmp(held, dsp.stream.echo.weights, sizeof held));
                assert(!dsp.stream.echo.probe_rotation && dsp.stream.echo.suppression == 1);
            } else {
                process(PLAYING);
            }
            if (f >= 65) {
                for (int i = 0; i < SAMPLES; ++i) {
                    double y = get(i) / (32768.0 * p->gain);
                    after += y * y;
                }
            }
        }
        reduction[phase] = reduction_db(before, after, 10, p->gain);
    }
    printf("  recovered echo reduction after gain up/down %.1f / %.1f dB\n",
           reduction[1], reduction[2]);
    for (int phase = 0; phase < 3; ++phase)
        assert(reduction[phase] > 40);
}

// Stereo becomes observable at the onset of near speech. Hold the main
// bank through the burst, then require convergence with no playback gap.
// Switching back to mono must drain all 16 overlap-save partitions.
static void transitions(const Profile *p)
{
    static Paths saved[MICS];
    seed = 818;
    dsp_reset(&dsp);
    memset(render, 0, sizeof render);
    double before[3] = {0}, after[3] = {0}, vv = 0, yv = 0;
    for (int f = 0; f < 360; ++f) {
        int phase = f / 120;
        bool talk = f >= 120 && f < 140;
        if (f == 120)
            memcpy(saved, dsp.stream.echo.weights, sizeof saved);
        echo_frame(p, phase == 1 ? BOTH : MONO, f, talk);
        process(PLAYING);
        Echo *e = &dsp.stream.echo;
        if (f == 119 || f == 243)
            assert(e->render.tail[1] == 0);
        if (f == 120 || f == 242)
            assert(e->render.tail[1] > 0);
        if (talk) {
            assert(!memcmp(saved, e->weights, sizeof saved));
            assert(e->suppression == 1);
            for (int i = LATENCY; i < SAMPLES; ++i) {
                double v = voice(f * SAMPLES + i - LATENCY);
                vv += v * v;
                yv += v * get(i) / (32768.0 * p->gain);
            }
        }
        if (f % 120 >= 100) {
            for (int i = 0; i < SAMPLES; ++i) {
                double x = echo_mic0(p, f * SAMPLES + i);
                double y = get(i) / (32768.0 * p->gain);
                before[phase] += x * x;
                after[phase] += y * y;
            }
        }
    }
    printf("  mono/stereo/mono:");
    for (int i = 0; i < 3; ++i) {
        double reduction = reduction_db(before[i], after[i], 20, p->gain);
        printf(" %.1f", reduction);
        assert(reduction > 25);
    }
    printf(" dB, speech gain at switch %+.2f dB\n", 20 * log10(yv / vv));
    assert(fabs(20 * log10(yv / vv)) < 1);
}

int main(void)
{
    printf("DSP state %zu bytes\n", sizeof dsp);
    const Profile *p = &selected;
    printf("%s\n", (const char *[]){"Biscuit", "Crown", "Radar", "Checkers", "Crumpet"}[p->board]);
    config(p);
    assert(dsp_init(&dsp, p));
    transforms();
    bass_and_bias(p);
    calibration(p);
    directions(p);
    double full = echo_test(p, BOTH, true);
    double linear = echo_test(p, BOTH, false);
    assert(full - linear > 3);
    echo_test(p, LEFT, true);
    echo_test(p, RIGHT, true);
    echo_test(p, MONO, true);
    echo_test(p, LEFT_HOT, true);
    echo_test(p, RIGHT_HOT, true);
    echo_test(p, CORRELATED, true);
    echo_test(p, ANTI, true);
    transitions(p);
    failures(p);
    volume_steps(p);
    path_changes(p);
    interrupt_playback(p);
    return 0;
}
