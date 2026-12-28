//! Kaldi/Pryon-compatible LFBE filterbanks, Povey window, `cmvn.6khz.mat` parser,
//! and decaying CMN state matching `libpryon.so` (`docs/01-rea-libpryon-and-runners.md` §3).

use core::f32::consts::PI;

use crate::fft::{FFT_SIZE, POWER_SPECTRUM_BINS};

/// Audio sample rate expected by Odyssey, ALEXA, COMPUTER, and AED.
pub const SAMPLE_RATE: f32 = 16_000.0;
/// Analysis frame length (`25 ms @ 16 kHz`).
pub const FRAME_LEN: usize = 400;
/// Frame hop / shift (`10 ms @ 16 kHz`).
pub const FRAME_SHIFT: usize = 160;
/// Pre-emphasis coefficient (`1 - 1/32`, `libpryon.so 0x008095b4`, `0x00868a98`).
pub const PREEMPH_COEFF: f32 = 0.96875;
/// Povey window exponent (`libpryon.so 0x018419ec`, `0x0184d7c8`).
pub const POVEY_EXPONENT: f32 = 0.85;

/// Odyssey / ALEXA / standalone COMPUTER filterbank settings.
pub const ODYSSEY_NUM_BINS: usize = 64;
pub const ODYSSEY_LOW_HZ: f32 = 80.0;
pub const ODYSSEY_HIGH_HZ: f32 = 7_200.0;

/// AED (`.q.mlp` and `quantized.onnx`) filterbank settings.
pub const AED_NUM_BINS: usize = 20;
pub const AED_LOW_HZ: f32 = 100.0;
pub const AED_HIGH_HZ: f32 = 6_000.0;

/// Default log-energy floor (`FLT_EPSILON`, matching Kaldi `ApplyFloor`).
pub const DEFAULT_LOG_FLOOR: f32 = f32::EPSILON;

/// Kaldi Mel scale (`libpryon.so 0x00cfa810`): `1127 * ln(1 + f / 700)`.
#[inline]
pub fn mel_scale_kaldi(freq_hz: f32) -> f32 {
    1127.0_f32 * (1.0_f32 + freq_hz / 700.0_f32).ln()
}

/// Inverse Kaldi Mel scale: `700 * (exp(m / 1127) - 1)`.
#[inline]
pub fn inverse_mel_scale_kaldi(mel: f32) -> f32 {
    700.0_f32 * ((mel / 1127.0_f32).exp() - 1.0_f32)
}

/// Generates the 400-sample Povey window (`Hann^0.85`) matching Kaldi/Pryon.
pub fn povey_window_400() -> [f32; FRAME_LEN] {
    let mut win = [0.0_f32; FRAME_LEN];
    let denom = (FRAME_LEN - 1) as f32;
    let two_pi = 2.0_f32 * PI;
    for (n, dst) in win.iter_mut().enumerate() {
        let hann = 0.5_f32 - 0.5_f32 * (two_pi * (n as f32) / denom).cos();
        // Clamp against tiny negative values from cosine rounding at endpoints.
        *dst = hann.max(0.0_f32).powf(POVEY_EXPONENT);
    }
    win
}

/// Compact sparse triangular Mel filterbank fitting inside L1d with zero runtime allocations.
#[derive(Clone, Debug)]
pub struct SparseMelBank<const BINS: usize> {
    start_bin: [u16; BINS],
    weight_offset: [u16; BINS],
    weight_len: [u16; BINS],
    weights: Vec<f32>,
}

impl<const BINS: usize> SparseMelBank<BINS> {
    /// Builds a Kaldi triangular Mel filterbank for `FFT_SIZE = 512` power spectra.
    pub fn new(sample_rate: f32, low_hz: f32, high_hz: f32) -> Self {
        assert!(BINS > 0);
        assert!(high_hz > low_hz && high_hz <= sample_rate * 0.5);

        let fft_bin_width = sample_rate / (FFT_SIZE as f32);
        let mel_low = mel_scale_kaldi(low_hz);
        let mel_high = mel_scale_kaldi(high_hz);
        let mel_delta = (mel_high - mel_low) / ((BINS + 1) as f32);

        let mut start_bin = [0u16; BINS];
        let mut weight_offset = [0u16; BINS];
        let mut weight_len = [0u16; BINS];
        let mut weights = Vec::new();

        for b in 0..BINS {
            let left_mel = mel_low + (b as f32) * mel_delta;
            let center_mel = mel_low + ((b + 1) as f32) * mel_delta;
            let right_mel = mel_low + ((b + 2) as f32) * mel_delta;

            let mut first: Option<usize> = None;
            let off = weights.len();

            for k in 0..POWER_SPECTRUM_BINS {
                let freq = (k as f32) * fft_bin_width;
                let mel = mel_scale_kaldi(freq);
                let up = (mel - left_mel) / (center_mel - left_mel);
                let down = (right_mel - mel) / (right_mel - center_mel);
                let w = up.min(down);
                if w > 0.0_f32 {
                    if first.is_none() {
                        first = Some(k);
                    }
                    weights.push(w);
                }
            }

            start_bin[b] = first.unwrap_or(0) as u16;
            weight_offset[b] = off as u16;
            weight_len[b] = (weights.len() - off) as u16;
        }

        Self {
            start_bin,
            weight_offset,
            weight_len,
            weights,
        }
    }

    /// Projects a 257-bin power spectrum into `ln(max(energy, log_floor))` Mel features.
    #[inline]
    pub fn project_log(
        &self,
        power: &[f32; POWER_SPECTRUM_BINS],
        log_floor: f32,
        out: &mut [f32; BINS],
    ) {
        for b in 0..BINS {
            let start = self.start_bin[b] as usize;
            let off = self.weight_offset[b] as usize;
            let len = self.weight_len[b] as usize;
            let w_slice = &self.weights[off..off + len];
            let p_slice = &power[start..start + len];
            let mut energy = 0.0_f32;
            for j in 0..len {
                energy += p_slice[j] * w_slice[j];
            }
            out[b] = energy.max(log_floor).ln();
        }
    }

    /// Returns total stored non-zero triangular filter weights.
    pub fn nnz_weights(&self) -> usize {
        self.weights.len()
    }
}

/// Decaying cepstral/filterbank mean normalization state (`AED/pryon.config`:
/// `do_mean = 1, do_var = 0, decay = 0.003, min_frames = 100, reset_frames = 1000`).
#[derive(Clone, Debug)]
pub struct CmnState<const BINS: usize> {
    pub mean: [f32; BINS],
    pub count: u64,
    pub decay: f32,
    pub min_frames: u64,
    pub reset_frames: u64,
}

impl<const BINS: usize> CmnState<BINS> {
    pub fn new(decay: f32, min_frames: u64, reset_frames: u64) -> Self {
        Self {
            mean: [0.0; BINS],
            count: 0,
            decay,
            min_frames,
            reset_frames,
        }
    }

    /// Standard AED `.q.mlp` decaying CMN configuration (`10 s` = `1000` frames).
    pub fn aed_default() -> Self {
        Self::new(0.003, 100, 1000)
    }

    pub fn reset(&mut self) {
        self.mean = [0.0; BINS];
        self.count = 0;
    }

    /// Initializes the running mean from a precomputed global CMVN vector.
    pub fn seed_mean(&mut self, seed: &[f32; BINS], initial_count: u64) {
        self.mean = *seed;
        self.count = initial_count;
    }

    /// Updates running mean and subtracts it from `feat` in place (zero allocation).
    ///
    /// Runs `1/N` warmup for the first `min_frames` frames, then transitions to continuous
    /// exponential moving average (`decay`, e.g. `0.003`) without mid-stream resets.
    /// Call [`Self::reset`] explicitly at utterance boundaries if a hard reset is desired.
    pub fn apply_inplace(&mut self, feat: &mut [f32; BINS]) {
        let next_count = self.count.saturating_add(1);
        if next_count <= self.min_frames {
            let alpha = 1.0_f32 / (next_count as f32);
            for (m, x) in self.mean.iter_mut().zip(feat.iter_mut()) {
                *m += (*x - *m) * alpha;
                *x -= *m;
            }
        } else {
            let keep = 1.0_f32 - self.decay;
            for (m, x) in self.mean.iter_mut().zip(feat.iter_mut()) {
                *m = keep * (*m) + self.decay * (*x);
                *x -= *m;
            }
        }
        self.count = next_count;
    }
}

/// Errors returned while parsing a Kaldi binary `cmvn.6khz.mat` matrix.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum CmvnError {
    InvalidHeader,
    UnexpectedShape { rows: i32, cols: i32 },
    Truncated { expected: usize, actual: usize },
    InvalidFrameCount,
}

/// Parsed Kaldi binary global CMVN matrix (`\x00BFM \x04` float32 or `\x00BDM \x04` float64).
#[derive(Clone, Debug, PartialEq)]
pub struct CmvnMat {
    pub num_bins: usize,
    pub frame_count: f64,
    pub mean: Vec<f32>,
    pub inv_std: Vec<f32>,
}

impl CmvnMat {
    /// Parses a Kaldi binary matrix (`\x00BFM ` or `\x00BDM `) with shape `(2, num_bins + 1)`.
    pub fn parse_kaldi_binary(bytes: &[u8]) -> Result<Self, CmvnError> {
        if bytes.len() < 15 {
            return Err(CmvnError::Truncated {
                expected: 15,
                actual: bytes.len(),
            });
        }
        let is_f64 = if bytes.starts_with(b"\x00BFM \x04") {
            false
        } else if bytes.starts_with(b"\x00BDM \x04") {
            true
        } else {
            return Err(CmvnError::InvalidHeader);
        };

        let rows = i32::from_le_bytes([bytes[6], bytes[7], bytes[8], bytes[9]]);
        if bytes[10] != 0x04 {
            return Err(CmvnError::InvalidHeader);
        }
        let cols = i32::from_le_bytes([bytes[11], bytes[12], bytes[13], bytes[14]]);
        if rows != 2 || cols < 2 {
            return Err(CmvnError::UnexpectedShape { rows, cols });
        }

        let rows_u = rows as usize;
        let cols_u = cols as usize;
        let num_bins = cols_u - 1;
        let elem_bytes = if is_f64 { 8 } else { 4 };
        let data_bytes = rows_u
            .checked_mul(cols_u)
            .and_then(|n| n.checked_mul(elem_bytes))
            .ok_or(CmvnError::InvalidHeader)?;
        let expected = 15 + data_bytes;
        if bytes.len() < expected {
            return Err(CmvnError::Truncated {
                expected,
                actual: bytes.len(),
            });
        }

        let read_val = |r: usize, c: usize| -> f64 {
            let off = 15 + (r * cols_u + c) * elem_bytes;
            if is_f64 {
                f64::from_le_bytes([
                    bytes[off],
                    bytes[off + 1],
                    bytes[off + 2],
                    bytes[off + 3],
                    bytes[off + 4],
                    bytes[off + 5],
                    bytes[off + 6],
                    bytes[off + 7],
                ])
            } else {
                f32::from_le_bytes([bytes[off], bytes[off + 1], bytes[off + 2], bytes[off + 3]])
                    as f64
            }
        };

        let frame_count = read_val(0, num_bins);
        if !(frame_count.is_finite() && frame_count > 0.0) {
            return Err(CmvnError::InvalidFrameCount);
        }

        let mut mean = Vec::with_capacity(num_bins);
        let mut inv_std = Vec::with_capacity(num_bins);
        for b in 0..num_bins {
            let m = read_val(0, b) / frame_count;
            let var = (read_val(1, b) / frame_count - m * m).max(1e-10);
            mean.push(m as f32);
            inv_std.push((1.0 / var.sqrt()) as f32);
        }

        Ok(Self {
            num_bins,
            frame_count,
            mean,
            inv_std,
        })
    }

    /// Applies mean subtraction (and optional variance scaling) in place.
    pub fn apply(&self, feat: &mut [f32], apply_var: bool) {
        assert_eq!(feat.len(), self.num_bins);
        if apply_var {
            for i in 0..self.num_bins {
                feat[i] = (feat[i] - self.mean[i]) * self.inv_std[i];
            }
        } else {
            for i in 0..self.num_bins {
                feat[i] -= self.mean[i];
            }
        }
    }
}

/// Applies DC removal, Kaldi pre-emphasis (`0.96875`), Povey windowing, and zero-padding to 512.
#[inline]
pub(crate) fn preprocess_frame_int16_scale(
    src_400: &[f32],
    window: &[f32; FRAME_LEN],
    dst_512: &mut [f32; FFT_SIZE],
) {
    debug_assert_eq!(src_400.len(), FRAME_LEN);

    let mut sum = 0.0_f32;
    for &s in src_400 {
        sum += s;
    }
    let dc = sum / (FRAME_LEN as f32);

    // Pre-emphasize using Kaldi replicated left boundary: `y[0] = (1 - a) * x[0]`.
    let mut prev = src_400[0] - dc;
    dst_512[0] = (prev - PREEMPH_COEFF * prev) * window[0];
    for i in 1..FRAME_LEN {
        let cur = src_400[i] - dc;
        dst_512[i] = (cur - PREEMPH_COEFF * prev) * window[i];
        prev = cur;
    }
    dst_512[FRAME_LEN..FFT_SIZE].fill(0.0);
}
