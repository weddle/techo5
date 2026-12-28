//! Kaldi-style 16 kHz log mel energy. Compute all filters and twiddles locally.
use std::f64::consts::TAU;

pub const WINDOW: usize = 400;
pub const HOP: usize = 160;
pub const BINS: usize = 64;
const N: usize = 512;

pub struct Frontend {
    window: [f64; WINDOW],
    roots: [(f64, f64); N / 2],
    filters: [Vec<(usize, f64)>; BINS],
}

impl Default for Frontend {
    fn default() -> Self {
        let mel = |hz: f64| (hz / 700.).ln_1p();
        let lo = mel(80.);
        let spacing = (mel(7200.) - lo) / (BINS + 1) as f64;
        let mut filters: [Vec<_>; BINS] = std::array::from_fn(|_| Vec::new());
        for k in 0..=N / 2 {
            let position = (mel(k as f64 * 16000. / N as f64) - lo) / spacing;
            for (i, filter) in filters.iter_mut().enumerate() {
                let weight = 1. - (position - (i + 1) as f64).abs();
                if weight > 0. {
                    filter.push((k, weight));
                }
            }
        }
        Self {
            window: std::array::from_fn(|i| {
                (0.5 - 0.5 * (TAU * i as f64 / (WINDOW - 1) as f64).cos()).powf(0.85)
            }),
            roots: std::array::from_fn(|i| (-TAU * i as f64 / N as f64).sin_cos()),
            filters,
        }
    }
}

impl Frontend {
    pub fn extract(&self, samples: &[i16; WINDOW]) -> [f32; BINS] {
        let mean = samples.iter().map(|&x| x as i32).sum::<i32>() as f64 / WINDOW as f64;
        let mut work = [(0., 0.); N];
        let mut prev = samples[0] as f64 - mean;
        for (i, &sample) in samples.iter().enumerate() {
            let x = sample as f64 - mean;
            let reversed = i.reverse_bits() >> (usize::BITS - N.ilog2());
            work[reversed].0 = (x - 0.96875 * prev) * self.window[i];
            prev = x;
        }
        let mut half = 1;
        while half < N {
            for group in work.chunks_exact_mut(half * 2) {
                let (left, right) = group.split_at_mut(half);
                for (i, (a, b)) in left.iter_mut().zip(right).enumerate() {
                    let (sin, cos) = self.roots[i * (N / 2 / half)];
                    let re = b.0 * cos - b.1 * sin;
                    let im = b.0 * sin + b.1 * cos;
                    *b = (a.0 - re, a.1 - im);
                    *a = (a.0 + re, a.1 + im);
                }
            }
            half *= 2;
        }
        std::array::from_fn(|band| {
            let power: f64 = self.filters[band]
                .iter()
                .map(|&(k, weight)| {
                    let (re, im) = work[k];
                    weight * (re * re + im * im)
                })
                .sum();
            power.max(f32::EPSILON as f64).ln() as f32
        })
    }
}
