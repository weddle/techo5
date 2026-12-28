#ifndef TECHO5_VOICE_FFT_H
#define TECHO5_VOICE_FFT_H

#include "dsp.h"

// Pack even and odd time samples into one complex transform of half the
// length. Callers write in bit-reversed order and read in frequency order.
static inline void transform(const Dsp *d, Complex a[HOP])
{
    for (int half = 1; half < HOP; half *= 2) {
        int step = FFT / (2 * half);
        for (int i = 0; i < HOP; i += 2 * half) {
            for (int j = 0; j < half; ++j) {
                Complex w = d->twiddle[j * step];
                Complex x = a[i + j], y = a[i + j + half];
                float re = w.re * y.re - w.im * y.im;
                float im = w.re * y.im + w.im * y.re;
                a[i + j] = (Complex){x.re + re, x.im + im};
                a[i + j + half] = (Complex){x.re - re, x.im - im};
            }
        }
    }
}

static inline void forward(const Dsp *d, const float *first, const float *last, Spectrum out)
{
    Complex a[HOP];
    for (int i = 0; i < HOP; ++i) {
        const float *v = i < HOP / 2 ? first : last;
        int j = 2 * i % HOP;
        a[d->reverse[i]] = v ? (Complex){v[j], v[j + 1]} : (Complex){0, 0};
    }
    transform(d, a);
    out[0] = (Complex){a[0].re + a[0].im, 0};
    out[HOP] = (Complex){a[0].re - a[0].im, 0};
    // E and O are the spectra of the even and odd samples. Recover
    // X[k] = E[k] + W[k]*O[k] from A[k] and conjugate(A[-k]).
    for (int k = 1; k < HOP; ++k) {
        Complex u = a[k], v = a[HOP - k], w = d->twiddle[k];
        float dr = u.re - v.re, di = u.im + v.im;
        out[k].re = 0.5f * (u.re + v.re + w.re * di + w.im * dr);
        out[k].im = 0.5f * (u.im - v.im - w.re * dr + w.im * di);
    }
}

static inline void inverse(const Dsp *d, const Spectrum in, int start, float out[HOP])
{
    // Recombine as conjugate(E + i*O) and reuse the forward butterflies.
    // Overlap-save prediction and causal projection need opposite halves.
    Complex a[HOP];
    for (int k = 0; k < HOP; ++k) {
        Complex u = in[k], v = in[HOP - k], w = d->twiddle[k];
        float dr = u.re - v.re, di = u.im + v.im;
        a[d->reverse[k]] = (Complex){
            0.5f * (u.re + v.re - w.re * di + w.im * dr),
           -0.5f * (u.im - v.im + w.re * dr + w.im * di)
        };
    }
    transform(d, a);
    for (int i = 0; i < HOP; i += 2) {
        Complex v = a[(start + i) / 2];
        out[i] = v.re / HOP;
        out[i + 1] = -v.im / HOP;
    }
}

#endif
