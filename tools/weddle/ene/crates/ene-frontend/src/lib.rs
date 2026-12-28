//! Zero-dependency, zero-allocation-in-hot-loop shared audio front-end matching `libpryon.so`.
//!
//! Computes a single `512`-point Povey-windowed real FFT power spectrum (`|X[k]|^2`, no `sqrt`)
//! on **`int16`-scale PCM** (`[-32768.0, 32767.0]`) and projects it through both:
//! - `64`-bin Odyssey / ALEXA / COMPUTER Mel filterbank (`80–7200 Hz`, `ln(max(e, eps))`)
//! - `20`-bin AED Mel filterbank (`100–6000 Hz`, `ln(max(e, eps))`, optional decaying CMN)

pub mod fft;
pub mod lfbe;

pub use fft::{Radix2Fft512, FFT_SIZE, POWER_SPECTRUM_BINS};
pub use lfbe::{
    inverse_mel_scale_kaldi, mel_scale_kaldi, povey_window_400, CmnState, CmvnError, CmvnMat,
    SparseMelBank, AED_HIGH_HZ, AED_LOW_HZ, AED_NUM_BINS, DEFAULT_LOG_FLOOR, FRAME_LEN,
    FRAME_SHIFT, ODYSSEY_HIGH_HZ, ODYSSEY_LOW_HZ, ODYSSEY_NUM_BINS, POVEY_EXPONENT,
    PREEMPH_COEFF, SAMPLE_RATE,
};

/// Shared dual-filterbank LFBE extractor reusing one `512`-pt FFT power spectrum per frame.
#[derive(Clone, Debug)]
pub struct SharedAudioFrontEnd {
    fft: Radix2Fft512,
    window: [f32; FRAME_LEN],
    fbank_64: SparseMelBank<ODYSSEY_NUM_BINS>,
    fbank_20: SparseMelBank<AED_NUM_BINS>,
    cmn_20: CmnState<AED_NUM_BINS>,
    aed_cmn_enabled: bool,
    log_floor: f32,
    // Preallocated scratch buffers ensuring zero heap allocation in hot loop.
    pcm_f32_buf: [f32; FRAME_LEN],
    windowed_buf: [f32; FFT_SIZE],
    re_buf: [f32; FFT_SIZE],
    im_buf: [f32; FFT_SIZE],
    power_buf: [f32; POWER_SPECTRUM_BINS],
}

impl Default for SharedAudioFrontEnd {
    fn default() -> Self {
        Self::new()
    }
}

impl SharedAudioFrontEnd {
    /// Creates a new shared front-end configured with exact `libpryon.so` parameters.
    /// By default emits raw log-Mel energies for both `64`-bin and `20`-bin outputs; call
    /// [`set_aed_cmn_enabled`](Self::set_aed_cmn_enabled) to apply decaying CMN to the 20-bin output.
    pub fn new() -> Self {
        Self {
            fft: Radix2Fft512::new(),
            window: povey_window_400(),
            fbank_64: SparseMelBank::new(SAMPLE_RATE, ODYSSEY_LOW_HZ, ODYSSEY_HIGH_HZ),
            fbank_20: SparseMelBank::new(SAMPLE_RATE, AED_LOW_HZ, AED_HIGH_HZ),
            cmn_20: CmnState::aed_default(),
            aed_cmn_enabled: false,
            log_floor: DEFAULT_LOG_FLOOR,
            pcm_f32_buf: [0.0; FRAME_LEN],
            windowed_buf: [0.0; FFT_SIZE],
            re_buf: [0.0; FFT_SIZE],
            im_buf: [0.0; FFT_SIZE],
            power_buf: [0.0; POWER_SPECTRUM_BINS],
        }
    }

    /// Enables or disables decaying mean subtraction on the 20-bin AED output.
    pub fn set_aed_cmn_enabled(&mut self, enabled: bool) {
        self.aed_cmn_enabled = enabled;
    }

    /// Sets the log-energy floor (defaults to `f32::EPSILON`).
    pub fn set_log_floor(&mut self, floor: f32) {
        self.log_floor = floor;
    }

    /// Resets the internal 20-bin AED decaying CMN state.
    pub fn reset_cmn(&mut self) {
        self.cmn_20.reset();
    }

    /// Returns a reference to the 20-bin decaying CMN state.
    pub fn cmn_state(&self) -> &CmnState<AED_NUM_BINS> {
        &self.cmn_20
    }

    /// Returns a mutable reference to the 20-bin decaying CMN state.
    pub fn cmn_state_mut(&mut self) -> &mut CmnState<AED_NUM_BINS> {
        &mut self.cmn_20
    }

    /// Returns the most recently computed 257-bin power spectrum (`|X[k]|^2`).
    pub fn last_power_spectrum(&self) -> &[f32; POWER_SPECTRUM_BINS] {
        &self.power_buf
    }

    /// Processes a 400-sample `i16` PCM frame (`int16` scale, **not** divided by `32768.0`!)
    /// with zero heap allocation, sharing one `512`-pt power spectrum across both filterbanks.
    pub fn process_frame_i16(
        &mut self,
        frame_400: &[i16],
        out_64: &mut [f32; ODYSSEY_NUM_BINS],
        out_20: &mut [f32; AED_NUM_BINS],
    ) {
        assert_eq!(frame_400.len(), FRAME_LEN);
        for (dst, &sample) in self.pcm_f32_buf.iter_mut().zip(frame_400.iter()) {
            // Exact int16-scale PCM required by stock Odyssey/ALEXA/AED (`docs/01` §3.2).
            *dst = sample as f32;
        }
        lfbe::preprocess_frame_int16_scale(&self.pcm_f32_buf, &self.window, &mut self.windowed_buf);
        self.project_shared(out_64, out_20);
    }

    /// Processes a 400-sample `f32` frame already scaled to `[-32768.0, 32767.0]`
    /// with zero heap allocation.
    pub fn process_frame_f32(
        &mut self,
        frame_400: &[f32],
        out_64: &mut [f32; ODYSSEY_NUM_BINS],
        out_20: &mut [f32; AED_NUM_BINS],
    ) {
        assert_eq!(frame_400.len(), FRAME_LEN);
        lfbe::preprocess_frame_int16_scale(frame_400, &self.window, &mut self.windowed_buf);
        self.project_shared(out_64, out_20);
    }

    #[inline]
    fn project_shared(
        &mut self,
        out_64: &mut [f32; ODYSSEY_NUM_BINS],
        out_20: &mut [f32; AED_NUM_BINS],
    ) {
        self.fft.compute_power_spectrum(
            &self.windowed_buf,
            &mut self.re_buf,
            &mut self.im_buf,
            &mut self.power_buf,
        );
        self.fbank_64
            .project_log(&self.power_buf, self.log_floor, out_64);
        self.fbank_20
            .project_log(&self.power_buf, self.log_floor, out_20);
        if self.aed_cmn_enabled {
            self.cmn_20.apply_inplace(out_20);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use core::f32::consts::PI;

    #[test]
    fn fft_parseval_energy_conservation() {
        let fft = Radix2Fft512::new();
        let mut x = [0.0_f32; FFT_SIZE];
        let mut time_energy = 0.0_f64;
        for (n, dst) in x.iter_mut().enumerate() {
            let t = n as f32 / SAMPLE_RATE;
            let v = 1200.0 * (2.0 * PI * 440.0 * t).sin()
                + 650.0 * (2.0 * PI * 2137.0 * t).cos()
                + 120.0;
            *dst = v;
            time_energy += (v as f64) * (v as f64);
        }

        let mut re = [0.0_f32; FFT_SIZE];
        let mut im = [0.0_f32; FFT_SIZE];
        let mut power = [0.0_f32; POWER_SPECTRUM_BINS];
        fft.compute_power_spectrum(&x, &mut re, &mut im, &mut power);

        let mut freq_energy = power[0] as f64 + power[FFT_SIZE / 2] as f64;
        for &p in &power[1..FFT_SIZE / 2] {
            freq_energy += 2.0 * (p as f64);
        }
        freq_energy /= FFT_SIZE as f64;

        let rel_err = (time_energy - freq_energy).abs() / time_energy;
        assert!(
            rel_err < 1e-5,
            "Parseval mismatch: time={time_energy}, freq={freq_energy}, rel_err={rel_err}"
        );
    }

    #[test]
    fn povey_window_endpoints_and_symmetry() {
        let w = povey_window_400();
        assert_eq!(w[0], 0.0);
        assert_eq!(w[FRAME_LEN - 1], 0.0);
        assert!((w[FRAME_LEN / 2] - 1.0).abs() < 1e-4);
        for i in 0..FRAME_LEN / 2 {
            assert!(
                (w[i] - w[FRAME_LEN - 1 - i]).abs() <= 1e-6,
                "asymmetry at {i}: {} vs {}",
                w[i],
                w[FRAME_LEN - 1 - i]
            );
        }
    }

    #[test]
    fn kaldi_mel_scale_roundtrip_and_filterbank_parity() {
        for &hz in &[0.0_f32, 80.0, 100.0, 700.0, 1000.0, 6000.0, 7200.0] {
            let m = mel_scale_kaldi(hz);
            let back = inverse_mel_scale_kaldi(m);
            assert!(
                (back - hz).abs() <= 1e-3,
                "mel roundtrip failed for {hz}: mel={m}, back={back}"
            );
        }

        // Verify sparse 64-bin and 20-bin filterbanks match dense Kaldi triangle math identically.
        let fb64 = SparseMelBank::<64>::new(SAMPLE_RATE, ODYSSEY_LOW_HZ, ODYSSEY_HIGH_HZ);
        let fb20 = SparseMelBank::<20>::new(SAMPLE_RATE, AED_LOW_HZ, AED_HIGH_HZ);
        assert!(fb64.nnz_weights() > 64 && fb64.nnz_weights() < 2000);
        assert!(fb20.nnz_weights() > 20 && fb20.nnz_weights() < 1000);

        let power = [2.5_f32; POWER_SPECTRUM_BINS];
        let mut out64 = [0.0_f32; 64];
        fb64.project_log(&power, DEFAULT_LOG_FLOOR, &mut out64);

        let mel_lo = mel_scale_kaldi(ODYSSEY_LOW_HZ);
        let mel_hi = mel_scale_kaldi(ODYSSEY_HIGH_HZ);
        let mel_delta = (mel_hi - mel_lo) / 65.0;
        let bin_hz = SAMPLE_RATE / FFT_SIZE as f32;
        for (b, &got) in out64.iter().enumerate() {
            let left = mel_lo + b as f32 * mel_delta;
            let center = mel_lo + (b + 1) as f32 * mel_delta;
            let right = mel_lo + (b + 2) as f32 * mel_delta;
            let mut e = 0.0_f32;
            for (k, &p) in power.iter().enumerate() {
                let mel = mel_scale_kaldi(k as f32 * bin_hz);
                let w = ((mel - left) / (center - left))
                    .min((right - mel) / (right - center));
                if w > 0.0 {
                    e += p * w;
                }
            }
            let expected = e.max(DEFAULT_LOG_FLOOR).ln();
            assert!((got - expected).abs() <= 1e-6);
        }
    }

    #[test]
    fn shared_frontend_int16_scale_and_cmvn_parser() {
        let mut fe = SharedAudioFrontEnd::new();
        let frame_i16: Vec<i16> = (0..FRAME_LEN)
            .map(|n| {
                let t = n as f32 / SAMPLE_RATE;
                let s = 1500.0 * (2.0 * PI * 1000.0 * t).sin();
                s.round() as i16
            })
            .collect();
        let frame_f32: Vec<f32> = frame_i16.iter().map(|&v| v as f32).collect();

        let (mut o64_a, mut o20_a) = ([0.0_f32; 64], [0.0_f32; 20]);
        let (mut o64_b, mut o20_b) = ([0.0_f32; 64], [0.0_f32; 20]);
        fe.process_frame_i16(&frame_i16, &mut o64_a, &mut o20_a);
        fe.process_frame_f32(&frame_f32, &mut o64_b, &mut o20_b);
        assert_eq!(o64_a, o64_b);
        assert_eq!(o20_a, o20_b);

        // Peak bin near 1000 Hz should have high int16-scale log power (> 10.0, matching BatchNorm mean ~10.04).
        let max_64 = o64_a.iter().copied().fold(f32::NEG_INFINITY, f32::max);
        assert!(max_64 > 10.0, "expected int16-scale log power > 10, got {max_64}");

        // Verify decaying CMN subtracts running mean.
        fe.set_aed_cmn_enabled(true);
        let mut cmn_out = [0.0_f32; 20];
        fe.process_frame_i16(&frame_i16, &mut o64_a, &mut cmn_out);
        assert!(cmn_out.iter().all(|&v| v.abs() <= 1e-5));

        // Verify Kaldi BFM (float32) cmvn.6khz.mat parser round-trip.
        let mut raw = Vec::new();
        raw.extend_from_slice(b"\x00BFM \x04");
        raw.extend_from_slice(&2i32.to_le_bytes());
        raw.push(0x04);
        raw.extend_from_slice(&21i32.to_le_bytes());
        let count = 1000.0_f32;
        for b in 0..20 {
            raw.extend_from_slice(((10.0 + b as f32 * 0.1) * count).to_le_bytes().as_slice());
        }
        raw.extend_from_slice(&count.to_le_bytes());
        for b in 0..20 {
            let m = 10.0 + b as f32 * 0.1;
            let var = 4.0;
            raw.extend_from_slice(((var + m * m) * count).to_le_bytes().as_slice());
        }
        raw.extend_from_slice(&0.0_f32.to_le_bytes());

        let cmvn = CmvnMat::parse_kaldi_binary(&raw).expect("parse BFM");
        assert_eq!(cmvn.num_bins, 20);
        assert!((cmvn.mean[0] - 10.0).abs() <= 1e-5);
        assert!((cmvn.inv_std[0] - 0.5).abs() <= 1e-4);

        let mut feat = [12.0_f32; 20];
        cmvn.apply(&mut feat, true);
        assert!((feat[0] - 1.0).abs() <= 1e-4);
    }

    #[test]
    fn cmn_continuous_2500_frames_no_reset_spike() {
        let mut cmn = CmnState::<20>::aed_default();
        let mut prev_out = [0.0_f32; 20];
        for step in 0..2500u64 {
            let delta = 0.5 * ((step as f32) * 0.05).sin();
            let mut feat = [0.0_f32; 20];
            for (b, slot) in feat.iter_mut().enumerate() {
                *slot = 10.0 + (b as f32) * 0.1 + delta;
            }
            cmn.apply_inplace(&mut feat);
            if step > 150 {
                for b in 0..20 {
                    let jump = (feat[b] - prev_out[b]).abs();
                    assert!(
                        jump < 0.05,
                        "CMN discontinuity at frame {step}, bin {b}: prev={} cur={} (jump={jump})",
                        prev_out[b],
                        feat[b]
                    );
                }
            }
            prev_out = feat;
        }
        assert!(
            (cmn.mean[0] - 10.0).abs() < 0.25,
            "mean drifted: {}",
            cmn.mean[0]
        );
    }
}
