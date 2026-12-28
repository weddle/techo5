//! Two-input partitioned block NLMS. Keep the C owner's storage and the
//! sample, partition and floating-point reduction order of asp/echo.c.
use std::f32::consts::{FRAC_1_SQRT_2, TAU};

const RATE: usize = 16000;
const SAMPLES: usize = 320;
const HISTORY: usize = 20;
const MICS: usize = 7;
const REFS: usize = 2;
const HOP: usize = 64;
const BINS: usize = HOP + 1;
const PARTS: usize = 16;
const LISTENING: u32 = 4;

type Block = [f32; HOP];
type Spectrum = [Complex; BINS];
type Paths = [[Spectrum; PARTS]; REFS];

// asp/dsp.h. Only borrow the fields initialized by the C owner: dsp_init
// calls into us before resetting Stream, and may leave x/y uninitialized.
#[repr(C)]
struct Profile {
    board: i32,
    reference: i32,
    mics: i32,
    anchor: i32,
    lag: i32,
    radius_mm: f32,
    bearing: f32,
    trim: [f32; MICS],
    step: f32,
    residual_floor: f32,
    gain: f32,
}

#[repr(C)]
#[derive(Clone, Copy)]
struct Complex {
    re: f32,
    im: f32,
}

#[repr(C)]
struct Render {
    x: Paths,
    gradient: Paths,
    tail: [i32; REFS],
    steer_hold: i32,
    rank_one: bool,
    suspect: bool,
    history: u8,
    previous: [Block; REFS],
    head: i32,
}

#[repr(C)]
struct Echo {
    render: Render,
    weights: [Paths; MICS],
    probe: Paths,
    probe_rotation: i32,
    explained: i32,
    leak: f32,
    suppression: f32,
    hold: i32,
    rotation: i32,
    coherent_hops: i32,
    locked: bool,
}

#[repr(C)]
struct Stream {
    mic: [[f32; HISTORY + SAMPLES]; MICS],
    refs: [[f32; SAMPLES]; REFS],
    offset: [f32; MICS],
    ref_hold: i32,
    balance: [f32; MICS],
    lead: [f32; MICS],
    level: f32,
    echo: Echo,
}

#[repr(C)]
struct Fft {
    twiddle: [Complex; HOP],
    reverse: [i32; HOP],
}

#[repr(C)]
struct Dsp {
    profile: *const Profile,
    mic_only: bool,
    fft: Fft,
    x: [f32; MICS],
    y: [f32; MICS],
    stream: Stream,
}

const ZERO: Complex = Complex { re: 0.0, im: 0.0 };

impl Complex {
    #[inline]
    fn mul(self, y: Self) -> Self {
        Self {
            re: self.re * y.re - self.im * y.im,
            im: self.re * y.im + self.im * y.re,
        }
    }

    #[inline]
    fn energy(self) -> f32 {
        self.re * self.re + self.im * self.im
    }

    // Bound the response even for tiny, unrelated reference signals.
    #[inline]
    fn bounded(self) -> Self {
        if self.energy() > 64.0 {
            ZERO
        } else {
            self
        }
    }
}

#[no_mangle]
unsafe extern "C" fn owner_echo_init(d: *mut Dsp) {
    // Like the C compiler, lower to sinf/cosf on ARM and paired sincosf
    // on Darwin. Separate libm calls on Darwin differ by a ULP in some bins.
    let twiddle = (&raw mut (*d).fft.twiddle).cast::<Complex>();
    let reverse = (&raw mut (*d).fft.reverse).cast::<i32>();
    for i in 0..HOP {
        let a = -TAU * i as f32 / (2 * HOP) as f32;
        let (im, re) = a.sin_cos();
        twiddle.add(i).write(Complex { re, im });
        reverse
            .add(i)
            .write((i.reverse_bits() >> (usize::BITS - HOP.ilog2())) as i32);
    }
}

impl Fft {
    // Constant stage sizes let the compiler fold the twiddle strides and
    // remove inner-loop bounds checks. Input is already bit reversed.
    #[inline(always)]
    fn stage<const N: usize>(&self, a: &mut [Complex; HOP]) {
        for block in a.as_chunks_mut::<N>().0 {
            for j in 0..N / 2 {
                let x = block[j];
                let y = self.twiddle[j * (2 * HOP / N)].mul(block[j + N / 2]);
                block[j] = Complex {
                    re: x.re + y.re,
                    im: x.im + y.im,
                };
                block[j + N / 2] = Complex {
                    re: x.re - y.re,
                    im: x.im - y.im,
                };
            }
        }
    }

    fn transform(&self, a: &mut [Complex; HOP]) {
        self.stage::<2>(a);
        self.stage::<4>(a);
        self.stage::<8>(a);
        self.stage::<16>(a);
        self.stage::<32>(a);
        self.stage::<64>(a);
    }

    fn forward(&self, first: &Block, last: &Block, out: &mut Spectrum) {
        // Pack even/odd samples of the two halves into one complex FFT.
        let mut a = std::array::from_fn(|i| {
            let j = (self.reverse[i] as usize * 2) % HOP;
            let v = if i % 2 == 0 { first } else { last };
            Complex {
                re: v[j],
                im: v[j + 1],
            }
        });
        self.transform(&mut a);
        out[0] = Complex {
            re: a[0].re + a[0].im,
            im: 0.0,
        };
        out[HOP] = Complex {
            re: a[0].re - a[0].im,
            im: 0.0,
        };
        // Reconstruct E[k] + W[k]*O[k] from A[k] and conjugate(A[-k]).
        for k in 1..HOP {
            let (u, v, w) = (a[k], a[HOP - k], self.twiddle[k]);
            let (dr, di) = (u.re - v.re, u.im + v.im);
            out[k].re = 0.5 * (u.re + v.re + w.re * di + w.im * dr);
            out[k].im = 0.5 * (u.im - v.im - w.re * dr + w.im * di);
        }
    }

    fn inverse<const LAST: bool>(&self, input: &Spectrum, out: &mut Block) {
        // Recombine as conjugate(E + i*O); reuse the forward butterflies.
        let mut a = std::array::from_fn(|i| {
            let k = self.reverse[i] as usize % HOP;
            let (u, v, w) = (input[k], input[HOP - k], self.twiddle[k]);
            let (dr, di) = (u.re - v.re, u.im + v.im);
            Complex {
                re: 0.5 * (u.re + v.re - w.re * di + w.im * dr),
                im: -0.5 * (u.im - v.im + w.re * dr + w.im * di),
            }
        });
        self.transform(&mut a);
        // Overlap-save uses the second half; causal projection the first.
        let start = if LAST { HOP / 2 } else { 0 };
        for (pair, x) in out.as_chunks_mut::<2>().0.iter_mut().zip(&a[start..]) {
            *pair = [x.re / HOP as f32, -x.im / HOP as f32];
        }
    }
}

impl Render {
    // Cache a regularized inverse of the render covariance in the gradient
    // only. Mono needs neither a matrix nor a gradient copy.
    fn condition(&mut self, power: &mut [f32; BINS], locked: bool) -> f32 {
        if self.steer_hold != 0 {
            self.steer_hold -= 1;
        }
        if self.tail.contains(&0) {
            let c = usize::from(self.tail[0] == 0);
            let mut sum = 0.0;
            for part in &self.x[c] {
                for (p, x) in power.iter_mut().zip(part) {
                    let energy = x.energy();
                    *p += energy;
                    sum += energy;
                }
            }
            self.rank_one = sum > 0.0;
            return sum;
        }
        let [a, b] = &self.x;
        let (mut mid, mut side, mut cross) = (0.0, 0.0, 0.0);
        for (x, y) in a.as_flattened().iter().zip(b.as_flattened()) {
            mid += x.energy();
            side += y.energy();
            cross += x.re * y.re + x.im * y.im;
        }
        let sum = mid + side + 1e-8;
        let eps = 0.04 * sum;
        let weak = (mid * side - cross * cross).max(0.0) / sum;
        // Keep steering fixed while a formerly hidden path becomes audible.
        if weak < 0.005 * sum {
            self.rank_one = true;
        }
        if self.rank_one && weak > 0.03 * sum {
            self.rank_one = false;
            if locked {
                self.steer_hold = (RATE / (2 * HOP)) as i32;
            }
        }
        let norm = eps + 2.0 * weak;
        let (g0, g1, g2) = ((side + eps) / norm, (mid + eps) / norm, cross / norm);
        let [u, v] = &mut self.gradient;
        for p in 0..PARTS {
            for k in 0..BINS {
                let (x, y) = (a[p][k], b[p][k]);
                let l = Complex {
                    re: g0 * x.re - g2 * y.re,
                    im: g0 * x.im - g2 * y.im,
                };
                let r = Complex {
                    re: g1 * y.re - g2 * x.re,
                    im: g1 * y.im - g2 * x.im,
                };
                u[p][k] = l;
                v[p][k] = r;
                power[k] += x.re * l.re + x.im * l.im + y.re * r.re + y.im * r.im;
            }
        }
        sum
    }

    fn advance(
        &mut self,
        fft: &Fft,
        refs: &[[f32; SAMPLES]; REFS],
        pos: usize,
        locked: bool,
        step: f32,
    ) -> [f32; BINS] {
        if self.history <= PARTS as u8 {
            self.history += 1;
        }
        let head = (self.head as usize + PARTS - 1) % PARTS;
        self.head = head as i32;
        let [left, right] = refs.each_ref().map(|v| &v[pos..pos + HOP]);
        for c in 0..REFS {
            // Orthonormal mid/side. Preserve a silent component's weights
            // after its last nonzero overlap has left the history.
            let mut active = false;
            let input = std::array::from_fn(|i| {
                let x = if c == 0 {
                    left[i] + right[i]
                } else {
                    left[i] - right[i]
                };
                let x = x * FRAC_1_SQRT_2;
                active |= x != 0.0;
                x
            });
            if !active && self.tail[c] == 0 {
                continue;
            }
            self.tail[c] = if active {
                (PARTS + 1) as i32
            } else {
                self.tail[c] - 1
            };
            fft.forward(&self.previous[c], &input, &mut self.x[c][head]);
            self.previous[c] = input;
        }
        let mut power = [0.0; BINS];
        let sum = self.condition(&mut power, locked);
        // Broadband blend and floors keep spectral peaks and weak signals stable.
        let floor = 0.0001 + 0.47 * sum / BINS as f32;
        power.map(|p| step / (0.55 * p + floor))
    }

    fn predict(&self, fft: &Fft, weights: &Paths, estimate: &mut Block) {
        let mut y = [ZERO; BINS];
        for (c, path) in weights.iter().enumerate() {
            if self.tail[c] == 0 {
                continue;
            }
            for (p, w) in path.iter().enumerate() {
                let x = &self.x[c][(self.head as usize + p) % PARTS];
                combine(&mut y, w, x, |y, w, x| {
                    let v = w.mul(x);
                    Complex {
                        re: y.re + v.re,
                        im: y.im + v.im,
                    }
                });
            }
        }
        fft.inverse::<true>(&y, estimate);
    }

    fn learn(
        &self,
        fft: &Fft,
        weights: &mut Paths,
        rotation: usize,
        error: &Block,
        step: &[f32; BINS],
    ) {
        let mut g = [ZERO; BINS];
        fft.forward(&[0.0; HOP], error, &mut g);
        for (v, s) in g.iter_mut().zip(step) {
            v.re *= s;
            v.im *= s;
        }
        for (c, path) in weights.iter_mut().enumerate() {
            if self.tail[c] == 0 {
                continue;
            }
            let source = if self.tail[1 - c] != 0 {
                &self.gradient
            } else {
                &self.x
            };
            for (p, w) in path.iter_mut().enumerate() {
                let x = &source[c][(self.head as usize + p) % PARTS];
                combine(w, &g, x, |w, g, x| {
                    Complex {
                        re: w.re + (g.re * x.re + g.im * x.im),
                        im: w.im + (g.im * x.re - g.re * x.im),
                    }
                    .bounded()
                });
            }
            // Project one partition each hop onto causal 64-tap filters.
            let mut causal = [0.0; HOP];
            fft.inverse::<false>(&path[rotation], &mut causal);
            fft.forward(&causal, &[0.0; HOP], &mut path[rotation]);
        }
    }
}

// Expose independent bins to the in-order ARM pipeline. Do not reassociate
// sums across partitions or use ARMv7 NEON arithmetic (flushes subnormals).
#[inline(always)]
fn combine(
    out: &mut Spectrum,
    a: &Spectrum,
    b: &Spectrum,
    f: impl Fn(Complex, Complex, Complex) -> Complex,
) {
    for i in (0..HOP).step_by(4) {
        for k in i..i + 4 {
            out[k] = f(out[k], a[k], b[k]);
        }
    }
    out[HOP] = f(out[HOP], a[HOP], b[HOP]);
}

impl Echo {
    // Score the shadow filter before learning. Only sustained out-of-sample
    // improvement can release the main bank during an unexplained surge.
    fn explains_surge(&mut self, fft: &Fft, residual: &Block, step: &[f32; BINS]) -> bool {
        if self.probe_rotation == 0 {
            self.probe.as_flattened_mut().as_flattened_mut().fill(ZERO);
            self.explained = 0;
        }
        let mut error = [0.0; HOP];
        self.render.predict(fft, &self.probe, &mut error);
        let (mut before, mut after) = (0.0, 0.0);
        for (x, &v) in error.iter_mut().zip(residual) {
            *x = v - *x;
            before += v * v;
            after += *x * *x;
        }
        self.explained = if before > HOP as f32 * 1e-9 && after < 0.12 * before {
            self.explained + 1
        } else {
            0
        };
        let rotation = self.probe_rotation as usize % PARTS;
        self.render
            .learn(fft, &mut self.probe, rotation, &error, step);
        self.probe_rotation = rotation as i32 + 1;
        self.explained >= 5
    }

    fn rescale(&mut self, count: usize, gain: f32) {
        let gain = gain.min(2.0).max(0.5);
        for weights in &mut self.weights[..count] {
            for (path, tail) in weights.iter_mut().zip(self.render.tail) {
                if tail != 0 {
                    for w in path.as_flattened_mut() {
                        w.re *= gain;
                        w.im *= gain;
                        *w = w.bounded();
                    }
                }
            }
        }
    }
}

// One serialized 20 ms frame. Return whether to refresh steering from the residual.
#[no_mangle]
unsafe extern "C" fn owner_cancel_echo(d: *mut Dsp, flags: u32, clipped: bool) -> bool {
    let (profile, fft, s) = (&*(*d).profile, &(*d).fft, &mut (*d).stream);
    let count = profile.mics as usize;
    let listening = flags & LISTENING != 0;
    let noise = (count * HOP) as f32 * 1e-9;
    let e = &mut s.echo;
    let mic = &mut s.mic[..count];
    let mut errors = [[0.0; HOP]; MICS];
    let errors = &mut errors[..count];
    let mut near = false;
    for pos in (0..SAMPLES).step_by(HOP) {
        let step = e.render.advance(fft, &s.refs, pos, e.locked, profile.step);
        let (mut before, mut after, mut predicted, mut cross) = (0.0, 0.0, 0.0, 0.0);
        let start = HISTORY + pos;
        for ((v, error), path) in mic.iter().zip(&mut *errors).zip(&e.weights) {
            e.render.predict(fft, path, error);
            for (&x, y) in v[start..start + HOP].iter().zip(error) {
                let diff = x - *y;
                before += x * x;
                after += diff * diff;
                predicted += *y * *y;
                cross += diff * *y;
                *y = diff;
            }
        }
        let ratio = after / (predicted + noise);
        let worse = after > 1.20 * before + noise;
        let matched = predicted + cross;
        let r = &mut e.render;
        // Bypass a displaced prediction, but only discard learned paths
        // after two consecutive bad, uncorrelated hops with full history.
        if e.locked
            && !clipped
            && !listening
            && r.history > PARTS as u8
            && r.steer_hold == 0
            && predicted > noise
            && after > 1.4 * before + noise
            && matched * matched < 0.16 * predicted * before
        {
            if r.suspect {
                e.weights
                    .as_flattened_mut()
                    .as_flattened_mut()
                    .as_flattened_mut()
                    .fill(ZERO);
                e.locked = false;
                e.hold = 0;
            }
            r.suspect = e.locked;
            e.suppression = 1.0;
            e.probe_rotation = 0;
            e.coherent_hops = 0;
            continue;
        }
        r.suspect = false;
        if worse && !listening {
            e.locked = false;
            e.hold = 0;
        }
        if after < 0.04 * before && !e.locked {
            e.locked = true;
            e.leak = ratio;
        }
        let surge = e.locked && ratio > 4.0 * e.leak + 0.001 && after > noise;
        let probe = surge && !clipped && !listening;
        let coherent = probe && predicted > noise && cross * cross > 0.70 * predicted * after;
        e.coherent_hops = if coherent { e.coherent_hops + 1 } else { 0 };
        if !probe {
            e.probe_rotation = 0;
        }
        // Three coherent residuals indicate a volume step. Do not also
        // apply a gradient computed under the old gain on this hop.
        let gain_step = e.coherent_hops == 3;
        if gain_step {
            e.rescale(count, 1.0 + cross / predicted);
        }
        if gain_step || (probe && e.explains_surge(fft, &errors[profile.anchor as usize], &step)) {
            e.probe_rotation = 0;
            e.coherent_hops = 0;
            e.locked = false;
            e.hold = 0;
        } else if surge {
            e.hold = 5;
        }
        let protect = gain_step || e.hold != 0 || clipped || listening;
        if e.hold != 0 {
            e.hold -= 1;
        }
        near |= protect;
        let mut target = 1.0;
        if !protect {
            if e.locked {
                let rate = if ratio < e.leak { 0.18 } else { 0.02 };
                e.leak += rate * (ratio - e.leak);
                if after < 0.08 * before {
                    target = profile.residual_floor;
                }
            }
            for (weights, error) in e.weights.iter_mut().zip(&*errors) {
                e.render
                    .learn(fft, weights, e.rotation as usize, error, &step);
            }
            e.rotation = (e.rotation + 1) % PARTS as i32;
        }
        // Release suppression immediately at speech onset.
        e.suppression = if target == 1.0 {
            1.0
        } else {
            0.8 * e.suppression + 0.2 * target
        };
        if !worse {
            for (v, error) in mic.iter_mut().zip(&*errors) {
                for (x, diff) in v[start..start + HOP].iter_mut().zip(error) {
                    *x = diff * e.suppression;
                }
            }
        }
    }
    near && e.render.steer_hold == 0
}
