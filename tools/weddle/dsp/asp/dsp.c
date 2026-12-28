#include "dsp.h"

#include <math.h>
#include <string.h>

_Static_assert(sizeof(Dsp) <= 192 * 1024, "DSP working set over budget");

static float clamp(float v, float low, float high)
{
    return v < low ? low : (v > high ? high : v);
}

static float s24(const uint8_t *p)
{
    int32_t x = p[0] | (int32_t)p[1] << 8 | (int32_t)p[2] << 16;
    if (x & 0x800000)
        x -= 0x1000000;
    return x * (1.0f / 8388608);
}

static float s16(const uint8_t *p)
{
    int x = p[0] | p[1] << 8;
    return (x >= 32768 ? x - 65536 : x) * (1.0f / 32768);
}

void dsp_reset(Dsp *d)
{
    Stream *s = &d->stream;
    memset(s, 0, sizeof *s);
    s->level = d->profile->gain;
    s->echo.suppression = 1;
    for (int m = 0; m < d->profile->mics; ++m)
        s->balance[m] = 1;
}

bool dsp_init(Dsp *d, const Profile *p)
{
    if (!valid_profile(p))
        return false;
    d->profile = p;
    d->mic_only = false;
    echo_init(d);
    if (p->radius_mm > 0) {
        for (int m = 0; m < 6; ++m) {
            float angle = (p->bearing + 60 * m) * 0.01745329252f;
            d->x[m] = cosf(angle);
            d->y[m] = sinf(angle);
        }
    }
    dsp_reset(d);
    return true;
}

#ifdef OWNER_BEAM
_Static_assert(SAMPLES == 320 && HISTORY == 20 && MAX_LAG == 8, "Rust beam ABI");
extern float owner_arrival(const float *, const float *, int, float *);
extern void owner_beam_add(float *, const float *, float, float, float);
#define arrival owner_arrival
#else
// Cross-correlate first differences, normalized per lag. A positive result
// means the channel led the anchor and must be held back. Fit the local
// peak between samples. No across-frame lookahead or circular shifts.
static float arrival(const float *a, const float *b, int limit, float *confidence)
{
    // One extra neighbor on each side permits a sub-sample fit even
    // when the best integer lag is at the search boundary.
    const int margin = limit + 1;
    float score[2 * MAX_LAG + 3] = {0};
    int peak = 1;
    for (int lag = -margin; lag <= margin; ++lag) {
        float ab = 0, aa = 0, bb = 0;
        for (int i = margin + 1; i < SAMPLES - margin; ++i) {
            float u = a[i] - a[i - 1];
            float v = b[i - lag] - b[i - lag - 1];
            aa += u * u;
            bb += v * v;
            ab += u * v;
        }
        int j = lag + margin;
        score[j] = aa > 1e-9f && bb > 1e-9f ? ab / sqrtf(aa * bb) : 0;
        if (j > 0 && j < 2 * margin && score[j] > score[peak])
            peak = j;
    }
    *confidence = score[peak];
    // Identical channels and DC steps can tie at many lags. Prefer
    // broadside to an arbitrary edge of the search interval.
    if (score[margin] >= score[peak] - 0.0001f && score[margin] > 0.999f)
        return 0;
    float l = score[peak - 1], r = score[peak + 1];
    if (l > score[peak] || r > score[peak])
        return peak - margin;
    float offset = 0.5f * (r - l) / (2 * score[peak] - l - r + 1e-8f);
    return clamp(peak - margin + offset, -limit, limit);
}
#endif

static void steer(Dsp *d, const bool use[MICS], bool calibrate)
{
    const Profile *p = d->profile;
    Stream *s = &d->stream;
    float lead[MICS] = {0}, rms[MICS] = {0};
    float total = 0, dx = 0, dy = 0;
    int coherent = 0;
    if (!use[p->anchor])
        return;
    for (int m = 0; m < p->mics; ++m) {
        if (!use[m])
            continue;
        const float *v = s->mic[m] + HISTORY;
        if (m != p->anchor) {
            float confidence;
            float lag = arrival(s->mic[p->anchor] + HISTORY, v, p->lag, &confidence);
            // During playback the residual can still point at the speaker.
            if (confidence < (s->ref_hold ? 0.80f : 0.45f))
                continue;
            lead[m] = lag;
            if (p->radius_mm > 0) {
                dx += lag * d->x[m];
                dy += lag * d->y[m];
            }
        }
        float energy = 0;
        for (int i = 0; i < SAMPLES; ++i)
            energy += v[i] * v[i];
        rms[m] = sqrtf(energy / SAMPLES);
        total += rms[m];
        ++coherent;
    }
    if (coherent <= p->mics / 2)
        return;

    // Project the six ring leads onto a plane-wave delay pattern. Clamp
    // the horizontal component to the physical aperture. Crown uses only
    // the independently observed leads, without an assumed geometry.
    if (p->radius_mm > 0) {
        float radius = p->radius_mm * RATE / 343000.0f;
        float scale = 1 / fmaxf(3, hypotf(dx, dy) / radius);
        for (int m = 0; m < 6; ++m)
            lead[m] = scale * (dx * d->x[m] + dy * d->y[m]);
    }
    float mean = total / coherent;
    for (int m = 0; m < p->mics; ++m) {
        s->lead[m] = lead[m];
        // Slowly equalize relative sensitivity only on a coherent source
        // without playback. Apply after AEC so its path stays stationary.
        if (calibrate && rms[m] > 1e-5f && mean > 1e-4f) {
            float target = clamp(mean / rms[m], 0.5f, 2);
            s->balance[m] += 0.06f * (target - s->balance[m]);
        }
    }
}

#ifndef OWNER_BEAM
static float delayed(const float *v, int i, float lead)
{
    // Four-point Lagrange interpolation. LATENCY and HISTORY include
    // both guard samples for every permitted lead in [-8,8].
    float t = LATENCY + lead;
    int whole = (int)t;
    float f = t - whole;
    const float *x = v + HISTORY + i - whole;
    return x[1] * (-f * (f - 1) * (f - 2) / 6) +
           x[0] * ((f + 1) * (f - 1) * (f - 2) / 2) -
           x[-1] * ((f + 1) * f * (f - 2) / 2) +
           x[-2] * ((f + 1) * f * (f - 1) / 6);
}
#endif

static bool mix(Dsp *d, const bool use[MICS], const float old[MICS], uint8_t *out)
{
    Stream *s = &d->stream;
    float frame[SAMPLES] = {0};
    int count = 0;
    for (int m = 0; m < d->profile->mics; ++m) {
        float *v = s->mic[m];
        if (use[m]) {
            ++count;
#ifdef OWNER_BEAM
            owner_beam_add(frame, v, s->lead[m], old[m], s->balance[m]);
#else
            for (int i = 0; i < SAMPLES; ++i) {
                float x = delayed(v, i, s->lead[m]);
                if (i < 32 && old[m] != s->lead[m]) {
                    float prev = delayed(v, i, old[m]);
                    x = prev + (x - prev) * ((i + 1) / 32.0f);
                }
                frame[i] += x * s->balance[m];
            }
#endif
        }
        memcpy(v, v + SAMPLES, HISTORY * sizeof(float));
    }
    if (!count)
        return false;
    float peak = 0;
    for (int i = 0; i < SAMPLES; ++i)
        peak = fmaxf(peak, fabsf(frame[i]));
    // Bound the peak before narrowing, with fast attack and slower release.
    float gain = d->profile->gain;
    s->level = fminf(s->level + 0.08f * (gain - s->level), 0.96f * count / (peak + 1e-12f));
    for (int i = 0; i < SAMPLES; ++i) {
        float x = frame[i] * (s->level * 32768 / count);
        if (!isfinite(x))
            return false;
        uint16_t y = (uint16_t)(int)roundf(clamp(x, -32768, 32767));
        out[2 * i] = (uint8_t)y;
        out[2 * i + 1] = (uint8_t)(y >> 8);
    }
    return true;
}

bool dsp_process(Dsp *d, const uint8_t *pcm, unsigned flags, uint8_t out[OUTPUT])
{
    Stream *s = &d->stream;
    const Profile *p = d->profile;
    bool present[MICS] = {0}, use[MICS] = {0}, clipped = false;
    int live = 0, clean = 0;
    bool paired = p->reference == PAIRED;
    int stride = paired ? 4 * p->mics : 3 * (p->mics + REFS);
    for (int m = 0; m < p->mics; ++m) {
        float sum = 0, power = 0;
        float offset = s->offset[m];
        float *v = s->mic[m] + HISTORY;
        bool saturated = false;
        for (int i = 0; i < SAMPLES; ++i) {
            // Paired S32LE holds signed 24 in bits 31..8. Ignore padding,
            // including when deciding whether SoftwareCut supplied zeros.
            float raw = s24(pcm + i * stride + (paired ? 4 * m + 1 : 3 * m));
            present[m] |= raw != 0;
            saturated |= fabsf(raw) >= 0.999f;
            v[i] = raw * p->trim[m];
            float x = v[i] - offset;
            sum += x;
            power += x * x;
        }
        // A bass-heavy frame can have a sizable mean without DC bias.
        // Require offset power above nine times the AC variance before
        // selecting fast settling, including when a stuck lane releases.
        float rate = sum * sum > 0.90f * SAMPLES * power ? 0.03f : 1.0f / 32768;
        for (int i = 0; i < SAMPLES; ++i) {
            v[i] -= offset;
            offset += rate * v[i];
        }
        s->offset[m] = offset;
        clipped |= saturated;
        use[m] = present[m] && !saturated;
        live += present[m];
        clean += use[m];
    }
    // SoftwareCut zeros MIC at capture. REF may remain live. Never leak a
    // prediction, delay tail or old level state across an all-zero MIC block.
    if (!live) {
        dsp_reset(d);
        memset(out, 0, OUTPUT);
        return true;
    }
    if (!clean)
        memcpy(use, present, sizeof use);
    float power = 0;
    for (int c = 0; !d->mic_only && c < REFS; ++c) {
        for (int i = 0; i < SAMPLES; ++i) {
            float x = paired ? s16(pcm + SAMPLES * stride + 4 * i + 2 * c)
                             : s24(pcm + i * stride + 3 * (p->mics + c));
            s->ref[c][i] = x;
            power += x * x;
            clipped |= fabsf(x) >= 0.999f;
        }
    }
    bool active = power > SAMPLES * 1e-8f;
    bool near = true;
    if (active) {
        s->ref_hold = RATE / (2 * SAMPLES);
        near = cancel_echo(d, flags, clipped);
    } else {
        // TECHO5 can supply silence for a missing software timestamp.
        // Drop stale reference history, retain learned transfer functions.
        memset(&s->echo.render, 0, sizeof s->echo.render);
        s->echo.suppression = 1;
        s->echo.coherent_hops = 0;
        s->echo.probe_rotation = 0;
        // A timestamp dropout can leave the speaker dominant in MIC.
        // Retain steering and calibration briefly while REF is missing.
        if (s->ref_hold) {
            --s->ref_hold;
            near = false;
        }
    }
    float old[MICS];
    memcpy(old, s->lead, sizeof old);
    // While the filter is acquiring the path, LISTENING can protect
    // an entire frame of raw echo. Do not steer to it.
    if (near && (!active || s->echo.locked))
        steer(d, use, !active && !(flags & PLAYING) && !clipped);
    return mix(d, use, old, out);
}
