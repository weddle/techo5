// Two-input, per-microphone partitioned block NLMS. Each prediction uses
// overlap-save. Project one partition per hop onto causal 64-tap filters
// (a full sweep takes 64 ms), bounding the gradient-constraint FFT cost.
#include "dsp.h"
#include "fft.h"

#include <math.h>
#include <string.h>

_Static_assert(SAMPLES % HOP == 0 && (FFT & (FFT - 1)) == 0, "FFT geometry");

void echo_init(Dsp *d)
{
    for (int i = 0; i < HOP; ++i) {
        float a = -6.28318530718f * i / FFT;
        d->twiddle[i] = (Complex){cosf(a), sinf(a)};
    }
    for (int i = 0; i < HOP; ++i) {
        int r = 0;
        for (int bit = 1; bit < HOP; bit <<= 1)
            r = 2 * r + !!(i & bit);
        d->reverse[i] = r;
    }
}

// Cache the normalized input once per hop for all microphone updates.
static float condition(Render *r, float power[BINS], bool locked)
{
    if (r->steer_hold)
        --r->steer_hold;
    if (!r->tail[0] || !r->tail[1]) {
        // With just one excited component the preconditioner is identity.
        // No matrix or gradient copy needed, including for exact dual mono.
        int c = r->tail[0] ? 0 : 1;
        float sum = 0;
        for (int p = 0; p < PARTS; ++p) {
            for (int k = 0; k < BINS; ++k) {
                Complex x = r->x[c][p][k];
                float energy = x.re * x.re + x.im * x.im;
                power[k] += energy;
                sum += energy;
            }
        }
        r->rank_one = sum > 0;
        return sum;
    }
    // Real render covariance over the same history as the prediction.
    // Apply a regularized inverse only in the gradient. The trace of
    // whitened power equals the raw trace even for proportional inputs.
    float mid = 0, side = 0, cross = 0;
    for (int p = 0; p < PARTS; ++p) {
        for (int k = 0; k < BINS; ++k) {
            Complex a = r->x[0][p][k], b = r->x[1][p][k];
            mid += a.re * a.re + a.im * a.im;
            side += b.re * b.re + b.im * b.im;
            cross += a.re * b.re + a.im * b.im;
        }
    }
    float sum = mid + side + 1e-8f;
    float eps = 0.04f * sum;
    float weak = fmaxf(0, mid * side - cross * cross) / sum;
    // While a previously hidden path becomes audible, a protected
    // residual can point at the loudspeaker. Retain the last steering
    // delays briefly instead of following the newly exposed echo.
    if (weak < 0.005f * sum)
        r->rank_one = true;
    if (r->rank_one && weak > 0.03f * sum) {
        r->rank_one = false;
        if (locked)
            r->steer_hold = RATE / (2 * HOP);
    }
    float norm = eps + 2 * weak;
    float g0 = (side + eps) / norm, g1 = (mid + eps) / norm, g2 = cross / norm;
    for (int p = 0; p < PARTS; ++p) {
        for (int k = 0; k < BINS; ++k) {
            Complex a = r->x[0][p][k], b = r->x[1][p][k];
            Complex u = {g0 * a.re - g2 * b.re, g0 * a.im - g2 * b.im};
            Complex v = {g1 * b.re - g2 * a.re, g1 * b.im - g2 * a.im};
            r->gradient[0][p][k] = u;
            r->gradient[1][p][k] = v;
            power[k] += a.re * u.re + a.im * u.im + b.re * v.re + b.im * v.im;
        }
    }
    return sum;
}

static void render(Dsp *d, int pos, float step[BINS])
{
    Render *r = &d->stream.echo.render;
    if (r->history <= PARTS)
        ++r->history;
    r->head = (r->head + PARTS - 1) % PARTS;
    float power[BINS] = {0};
    for (int c = 0; c < REFS; ++c) {
        // Orthonormal mid/side preserves the information in both paths.
        // A silent component costs no filtering once the last nonzero
        // overlap has left all partitions. Keep its learned response.
        float ref[HOP];
        bool active = false;
        for (int i = 0; i < HOP; ++i) {
            float left = d->stream.ref[0][pos + i], right = d->stream.ref[1][pos + i];
            ref[i] = (c ? left - right : left + right) * 0.70710678f;
            active |= ref[i] != 0;
        }
        if (!active && !r->tail[c])
            continue;
        r->tail[c] = active ? PARTS + 1 : r->tail[c] - 1;
        forward(d, r->previous[c], ref, r->x[c][r->head]);
        memcpy(r->previous[c], ref, sizeof ref);
    }
    float sum = condition(r, power, d->stream.echo.locked);
    // Blend 45% broadband power into the per-bin normalization. Spectral
    // peaks otherwise adapt slowly, even with identical render channels.
    // Retain the 2% broadband and absolute floors for weak excitation.
    float floor = 0.0001f + 0.47f * sum / BINS;
    for (int k = 0; k < BINS; ++k)
        step[k] = d->profile->step / (0.55f * power[k] + floor);
}

static void predict(const Dsp *d, Paths weights, float estimate[HOP])
{
    const Echo *e = &d->stream.echo;
    Spectrum y = {0};
    for (int c = 0; c < REFS; ++c) {
        if (!e->render.tail[c])
            continue;
        for (int p = 0; p < PARTS; ++p) {
            const Complex *x = e->render.x[c][(e->render.head + p) % PARTS];
            const Complex *w = weights[c][p];
            for (int k = 0; k < BINS; ++k) {
                y[k].re += w[k].re * x[k].re - w[k].im * x[k].im;
                y[k].im += w[k].re * x[k].im + w[k].im * x[k].re;
            }
        }
    }
    inverse(d, y, HOP, estimate);
}

static void learn(Dsp *d, Paths weights, int rotation, const float error[HOP],
                  const float step[BINS])
{
    Echo *e = &d->stream.echo;
    Spectrum g;
    forward(d, NULL, error, g);
    for (int k = 0; k < BINS; ++k) {
        g[k].re *= step[k];
        g[k].im *= step[k];
    }
    for (int c = 0; c < REFS; ++c) {
        if (!e->render.tail[c])
            continue;
        Spectrum *source = e->render.tail[1 - c] ? e->render.gradient[c] : e->render.x[c];
        for (int p = 0; p < PARTS; ++p) {
            const Complex *x = source[(e->render.head + p) % PARTS];
            Complex *w = weights[c][p];
            for (int k = 0; k < BINS; ++k) {
                w[k].re += g[k].re * x[k].re + g[k].im * x[k].im;
                w[k].im += g[k].im * x[k].re - g[k].re * x[k].im;
                // Bound even a pathological stream of tiny, unrelated refs.
                if (w[k].re * w[k].re + w[k].im * w[k].im > 64)
                    w[k] = (Complex){0, 0};
            }
        }
        float causal[HOP];
        Complex *w = weights[c][rotation];
        inverse(d, w, 0, causal);
        forward(d, causal, NULL, w);
    }
}

// During an unexplained surge, a single shadow filter tries to predict
// the anchor MIC residual. Score each hop BEFORE updating the probe.
// Only consistent out-of-sample improvement can release the main bank.
// This is needed when stereo excites a path unobservable in dual mono.
static bool explains_surge(Dsp *d, const float residual[HOP], const float step[BINS])
{
    Echo *e = &d->stream.echo;
    if (!e->probe_rotation) {
        memset(e->probe, 0, sizeof e->probe);
        e->explained = 0;
    }
    float predicted[HOP], error[HOP], before = 0, after = 0;
    predict(d, e->probe, predicted);
    for (int i = 0; i < HOP; ++i) {
        error[i] = residual[i] - predicted[i];
        before += residual[i] * residual[i];
        after += error[i] * error[i];
    }
    e->explained = before > HOP * 1e-9f && after < 0.12f * before ? e->explained + 1 : 0;
    learn(d, e->probe, e->probe_rotation % PARTS, error, step);
    e->probe_rotation = e->probe_rotation % PARTS + 1;
    return e->explained >= 5;
}

static void rescale(Echo *e, int count, float gain)
{
    gain = fmaxf(0.5f, fminf(2, gain));
    for (int m = 0; m < count; ++m)
        for (int c = 0; c < REFS; ++c) {
            if (!e->render.tail[c])
                continue;
            for (int p = 0; p < PARTS; ++p)
                for (int k = 0; k < BINS; ++k) {
                    Complex *w = &e->weights[m][c][p][k];
                    w->re *= gain;
                    w->im *= gain;
                    if (w->re * w->re + w->im * w->im > 64)
                        *w = (Complex){0, 0};
                }
        }
}

// A listening turn or detected near-end onset protects the main filters
// immediately. Return whether to refresh steering on the residual.
bool cancel_echo(Dsp *d, unsigned flags, bool clipped)
{
    Stream *s = &d->stream;
    Echo *e = &s->echo;
    const int count = d->profile->mics;
    bool near = false;
    for (int pos = 0; pos < SAMPLES; pos += HOP) {
        float step[BINS], error[MICS][HOP];
        render(d, pos, step);
        float before = 0, after = 0, predicted = 0, cross = 0;
        for (int m = 0; m < count; ++m) {
            float estimate[HOP];
            predict(d, e->weights[m], estimate);
            for (int i = 0; i < HOP; ++i) {
                float v = s->mic[m][HISTORY + pos + i];
                float diff = v - estimate[i];
                error[m][i] = diff;
                before += v * v;
                after += diff * diff;
                predicted += estimate[i] * estimate[i];
                cross += diff * estimate[i];
            }
        }
        // Estimate the normal residual/echo power ratio in single talk.
        // A rise over that baseline freezes adaptation for 20 ms. An echo
        // model making things substantially worse is bypassed and re-trained.
        float noise = count * HOP * 1e-9f;
        float ratio = after / (predicted + noise);
        bool worse = after > 1.20f * before + noise;
        // A jump in render delay can leave an unrelated but energetic
        // prediction. Learning on top of it can then look like double
        // talk for seconds. Require two consecutive bad predictions
        // with low MIC/estimate correlation and full render history.
        // cross = dot(MIC - estimate, estimate).
        Render *r = &e->render;
        float match = predicted + cross;
        bool displaced = e->locked && !clipped && !(flags & LISTENING) &&
                         r->history > PARTS && !r->steer_hold &&
                         predicted > noise && after > 1.4f * before + noise &&
                         match * match < 0.16f * predicted * before;
        if (displaced) {
            // Bypass both bad predictions. A single bad hop leaves the
            // whole bank intact. Never train on the old residual.
            if (r->suspect) {
                memset(e->weights, 0, sizeof e->weights);
                e->locked = false;
                e->hold = 0;
            }
            r->suspect = e->locked;
            e->suppression = 1;
            e->probe_rotation = 0;
            e->coherent_hops = 0;
            continue;
        }
        r->suspect = false;
        if (worse && !(flags & LISTENING)) {
            e->locked = false;
            e->hold = 0;
        }
        // Do not set the single-talk baseline from a lucky early hop.
        // This used to lock prematurely with a dominant right channel.
        if (after < 0.04f * before && !e->locked) {
            e->locked = true;
            e->leak = ratio;
        }
        bool surge = e->locked && ratio > 4 * e->leak + 0.001f && after > noise;
        // A volume change after the reference tap leaves a scaled copy
        // of the prediction in the error. A plain energy gate can latch
        // forever here. Require three consecutive strongly correlated
        // hops, including inverted residuals when volume drops.
        bool probe = surge && !clipped && !(flags & LISTENING);
        bool coherent = probe && predicted > noise &&
                        cross * cross > 0.70f * predicted * after;
        e->coherent_hops = coherent ? e->coherent_hops + 1 : 0;
        if (!probe)
            e->probe_rotation = 0;
        bool gain_step = e->coherent_hops == 3;
        // Least-squares gain of MIC against the predicted echo. Do not
        // also apply the gradient computed under the old gain this hop.
        if (gain_step)
            rescale(e, count, 1 + cross / predicted);
        if (gain_step ||
            (probe && explains_surge(d, error[d->profile->anchor], step))) {
            e->probe_rotation = 0;
            e->coherent_hops = 0;
            e->locked = false;
            e->hold = 0;
        } else if (surge) {
            e->hold = 5;
        }
        bool protect = gain_step || e->hold || clipped || (flags & LISTENING);
        if (e->hold)
            --e->hold;
        near |= protect;
        float target = 1;
        if (!protect) {
            if (e->locked) {
                e->leak += (ratio < e->leak ? 0.18f : 0.02f) * (ratio - e->leak);
                // Ease in only on a well-predicted far end. Release without
                // smoothing at speech onset to preserve initial consonants.
                if (after < 0.08f * before)
                    target = d->profile->residual_floor;
            }
            for (int m = 0; m < count; ++m)
                learn(d, e->weights[m], e->rotation, error[m], step);
            e->rotation = (e->rotation + 1) % PARTS;
        }
        e->suppression = target == 1 ? 1 : 0.8f * e->suppression + 0.2f * target;
        if (!worse) {
            for (int m = 0; m < count; ++m)
                for (int i = 0; i < HOP; ++i)
                    s->mic[m][HISTORY + pos + i] = error[m][i] * e->suppression;
        }
    }
    return near && !e->render.steer_hold;
}
