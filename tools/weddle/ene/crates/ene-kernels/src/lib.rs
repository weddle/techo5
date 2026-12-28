//! Pluggable zero-dependency inference kernels for `echo-neural-engine`.
//!
//! Supports exact `libpryon.so` `CPUNK` `[0, 127]` `HybridGemm` and Pryon `dnnrt`
//! `pryon_i8` (`[0, 129]` shifted `-65`) quantized arithmetic across `ScalarRefBackend`,
//! `Armv7NeonA53Backend`, and `Aarch64NeonBackend`.

pub mod scalar;

// Note: `armv7_neon` uses NEON `asm!` unconditionally and requires compiling with
// `-C target-cpu=cortex-a53` (or `-C target-feature=+neon`), as configured in `.cargo/config.toml`.
#[cfg(all(target_arch = "arm", target_abi = "eabihf"))]
pub mod armv7_neon;

#[cfg(target_arch = "aarch64")]
pub mod aarch64_neon;

pub use scalar::{scalar_gemm_i16_i32_nr4_k8, scalar_gemm_i32_nr4_k16, ScalarRefBackend};

/// ARMv7 NEON Cortex-A53 backend (requires `-C target-cpu=cortex-a53` / `+neon`).
#[cfg(all(target_arch = "arm", target_abi = "eabihf"))]
pub use armv7_neon::{neon_gemm_i16_i32_nr4_k8, neon_gemm_i32_nr4_k16, Armv7NeonA53Backend};

#[cfg(target_arch = "aarch64")]
pub use aarch64_neon::Aarch64NeonBackend;

/// Output-channel panel width (`NR = 4`).
pub const PANEL_NR: usize = 4;
/// Inner `K` blocking step for `int8` packed panels (`K_STEP = 16`, `64 B` per K-block).
pub const PANEL_K_STEP_I8: usize = 16;
/// Inner `K` blocking step for `int16` packed panels (`K_STEP = 8`, `64 B` per K-block).
pub const PANEL_K_STEP_I16: usize = 8;
/// Inner `K` tile size (`KC = 64` = `8` blocks of `K_STEP = 8`) for `i16` GEMM accumulator flushing.
pub const KC_I16_TILE: usize = 64;

/// Per-row dynamic quantization parameters produced by `CPUNK::DynamicQuantizeLinear` (`[0, 127]` or `i16`).
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct CpunkQuantParams {
    pub scale: f32,
    pub zp: i32,
    pub sum_a: i32,
}

/// Per-row dynamic quantization parameters produced by Pryon `dnnrt` `pryon_i8` (`[0, 129]`).
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct PryonI8QuantParams {
    pub s_x: f32,
    pub off_x: f32,
    pub x_sum: f32,
    pub sum_u8: i32,
}

/// Pluggable hardware kernel backend trait.
pub trait EneBackend: Send + Sync {
    fn name(&self) -> &'static str;

    /// Quantizes `x` using exact `libpryon.so` (`0x01a42bb4`) `[0, 127]` dynamic quantization.
    /// Each output byte in `q_out` holds a value in `0..=127` (sign bit 0).
    fn quantize_cpunk_u8_0_127(&self, x: &[f32], q_out: &mut [i8]) -> CpunkQuantParams;

    /// Quantizes `x` using exact `libpryon.so` (`0x01a42ffc`, `0x01a4d878`) `[-32768, 32767]`
    /// dynamic quantization with `max_q_span = floor(46340 / sqrt(K)) - 1`.
    fn quantize_cpunk_i16(&self, x: &[f32], q_out: &mut [i16]) -> CpunkQuantParams;

    /// Quantizes `x` using exact `dnnrt` (`0x00d9f960`) `pryon_i8` (`[0, 129]`) dynamic quantization,
    /// storing shifted signed values `q_i8 = q_u8 - 65` in `[-65, +64]`.
    fn quantize_pryon_i8_shifted(&self, x: &[f32], q_out: &mut [i8]) -> PryonI8QuantParams;

    /// Runs `CPUNK` `HybridGemm<int8_t>` over `NR=4, K_STEP=16` packed weights with fused
    /// zero-point correction, dequantization, optional bias, optional residual add, and optional ReLU.
    #[allow(clippy::too_many_arguments)]
    fn gemm_cpunk_i8_nr4_k16(
        &self,
        m: usize,
        n: usize,
        k: usize,
        q_a: &[i8],
        a_params: &[CpunkQuantParams],
        w_packed: &[i8],
        w_s: &[f32],
        w_zp: &[i32],
        w_sums: &[i32],
        bias: Option<&[f32]>,
        residual: Option<&[f32]>,
        relu: bool,
        out: &mut [f32],
    );

    /// Runs `CPUNK` `HybridGemm<int16_t>` over `NR=4, K_STEP=8` packed weights with `KC=64` tile
    /// flushing, fused zero-point correction, dequantization, optional bias, optional residual add,
    /// and optional ReLU.
    #[allow(clippy::too_many_arguments)]
    fn gemm_cpunk_i16_nr4_k8(
        &self,
        m: usize,
        n: usize,
        k: usize,
        q_a: &[i16],
        a_params: &[CpunkQuantParams],
        w_packed: &[i16],
        w_s: &[f32],
        w_zp: &[i32],
        w_sums: &[i32],
        bias: Option<&[f32]>,
        residual: Option<&[f32]>,
        relu: bool,
        out: &mut [f32],
    );

    /// Runs Pryon `dnnrt` `pryon_i8` matvec over `NR=4, K_STEP=16` packed weights using shifted
    /// activations (`q_a_shifted = q_u8 - 65`) with exact `65 * w_sums[o]` integer recovery.
    #[allow(clippy::too_many_arguments)]
    fn matvec_pryon_i8_nr4_k16(
        &self,
        n: usize,
        k: usize,
        q_a_shifted: &[i8],
        a_params: PryonI8QuantParams,
        w_packed: &[i8],
        fv1: &[f32],
        fv2: &[f32],
        fv3: &[f32],
        w_sums: &[i32],
        bias: Option<&[f32]>,
        acc_in: Option<&[f32]>,
        out: &mut [f32],
    );

    /// Streaming causal 1D depthwise convolution using a circular `state` ring buffer.
    #[allow(clippy::too_many_arguments)]
    fn depthwise_conv1d_f32(
        &self,
        state: &mut [f32],
        state_head: &mut usize,
        state_rows: usize,
        channels: usize,
        input: &[f32],
        m_in: usize,
        kernel: &[f32],
        k_t: usize,
        stride: usize,
        relu: bool,
        out: &mut [f32],
    );

    fn softmax_f32(&self, x: &mut [f32]);
    fn relu_inplace_f32(&self, x: &mut [f32]);
    fn sigmoid_f32(&self, x: &mut [f32]);
    fn tanh_f32(&self, x: &mut [f32]);

    /// Kaldi `[g, i, f, o]` LSTM cell state update (no cell/hidden clipping).
    fn lstm_gates_kaldi_f32(&self, gates: &[f32], c_state: &mut [f32], h_state: &mut [f32]);
}

/// Returns the fastest compiled backend for the current target architecture.
pub fn default_backend() -> Box<dyn EneBackend> {
    #[cfg(all(target_arch = "arm", target_abi = "eabihf"))]
    {
        return Box::new(Armv7NeonA53Backend::new());
    }
    #[cfg(target_arch = "aarch64")]
    {
        return Box::new(Aarch64NeonBackend::new());
    }
    #[cfg(not(any(all(target_arch = "arm", target_abi = "eabihf"), target_arch = "aarch64")))]
    {
        Box::new(ScalarRefBackend::new())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn pack_nr4_k16_local(w: &[i8], rows: usize, cols: usize) -> Vec<i8> {
        let n_panels = rows.div_ceil(4);
        let k_blocks = cols.div_ceil(16);
        let mut out = vec![0i8; n_panels * k_blocks * 64];
        let mut dst = 0usize;
        for np in 0..n_panels {
            for kb in 0..k_blocks {
                for n_sub in 0..4 {
                    let r = np * 4 + n_sub;
                    if r < rows {
                        let valid_k = cols.saturating_sub(kb * 16).min(16);
                        let src = r * cols + kb * 16;
                        out[dst..dst + valid_k].copy_from_slice(&w[src..src + valid_k]);
                    }
                    dst += 16;
                }
            }
        }
        out
    }

    fn row_sums_local(w: &[i8], rows: usize, cols: usize) -> Vec<i32> {
        (0..rows)
            .map(|r| w[r * cols..(r + 1) * cols].iter().map(|&v| v as i32).sum())
            .collect()
    }

    fn lcg(seed: &mut u64) -> u32 {
        *seed = seed.wrapping_mul(6364136223846793005).wrapping_add(1442695040888963407);
        (*seed >> 32) as u32
    }

    fn rand_f32_vec(seed: &mut u64, len: usize, lo: f32, hi: f32) -> Vec<f32> {
        (0..len)
            .map(|_| {
                let u = (lcg(seed) as f32) / (u32::MAX as f32);
                lo + u * (hi - lo)
            })
            .collect()
    }

    fn rand_i8_vec(seed: &mut u64, len: usize, include_neg128: bool) -> Vec<i8> {
        (0..len)
            .map(|_| {
                if include_neg128 {
                    ((lcg(seed) % 256) as i32 - 128) as i8
                } else {
                    ((lcg(seed) % 255) as i32 - 127) as i8
                }
            })
            .collect()
    }

    #[test]
    fn cpunk_quantize_edge_cases() {
        let backend = ScalarRefBackend;

        // All zeros.
        let zeros = vec![0.0_f32; 32];
        let mut q = vec![0i8; 32];
        let p = backend.quantize_cpunk_u8_0_127(&zeros, &mut q);
        assert_eq!(p.scale, 1.0);
        assert_eq!(p.zp, 0);
        assert_eq!(p.sum_a, 0);
        assert!(q.iter().all(|&v| v == 0));

        // Constant non-zero row.
        let c = vec![3.5_f32; 16];
        let p = backend.quantize_cpunk_u8_0_127(&c, &mut q[..16]);
        assert_eq!(p.scale, -3.5);
        assert_eq!(p.zp, 1);
        assert_eq!(p.sum_a, 0);
        assert!(q[..16].iter().all(|&v| v == 0));

        // General range stays strictly within [0, 127].
        let mut seed = 1;
        let x = rand_f32_vec(&mut seed, 576, -12.0, 27.0);
        let mut q576 = vec![0i8; 576];
        let p = backend.quantize_cpunk_u8_0_127(&x, &mut q576);
        let sum_check: i32 = q576.iter().map(|&v| v as i32).sum();
        assert_eq!(p.sum_a, sum_check);
        assert!(q576.iter().all(|&v| (0..=127).contains(&v)));
    }

    #[test]
    fn pryon_i8_shifted_identity_matches_direct_u8_scalar() {
        let backend = ScalarRefBackend;
        let mut seed = 42;

        for &(n, k) in &[(384, 96), (128, 20), (256, 20), (384, 64), (17, 33)] {
            let x = rand_f32_vec(&mut seed, k, -5.0, 9.0);
            let w = rand_i8_vec(&mut seed, n * k, false);
            let w_packed = pack_nr4_k16_local(&w, n, k);
            let w_sums = row_sums_local(&w, n, k);
            let fv1 = rand_f32_vec(&mut seed, n, 10.0, 50.0);
            let fv2 = rand_f32_vec(&mut seed, n, -0.02, 0.02);
            let fv3 = rand_f32_vec(&mut seed, n, -1.0, 1.0);
            let bias = rand_f32_vec(&mut seed, n, -0.5, 0.5);
            let acc_in = rand_f32_vec(&mut seed, n, -1.0, 1.0);

            // Direct u8 reference (docs/01 §5.1).
            let (mut xmin, mut xmax, mut xsum) = (x[0], x[0], 0.0_f32);
            for &v in &x {
                xmin = xmin.min(v);
                xmax = xmax.max(v);
                xsum += v;
            }
            let diff = xmax - xmin;
            let s_x = if diff == 0.0 { 129.0 } else { 129.0 / diff };
            let off_x = xmin + 1.0 / (s_x + s_x);
            let q_u8: Vec<u8> = x
                .iter()
                .map(|&v| {
                    let s = (v - off_x) * s_x;
                    if s > 255.0 {
                        255
                    } else if s < 0.0 {
                        0
                    } else {
                        s.round_ties_even() as u8
                    }
                })
                .collect();
            let mut ref_out = vec![0.0_f32; n];
            for r in 0..n {
                let mut acc: i32 = 0;
                for j in 0..k {
                    acc += (w[r * k + j] as i32) * (q_u8[j] as i32);
                }
                ref_out[r] = (acc as f32) / (fv1[r] * s_x)
                    + fv3[r] * off_x
                    + fv2[r] * xsum
                    + bias[r]
                    + acc_in[r];
            }

            let mut q_shifted = vec![0i8; k];
            let a_params = backend.quantize_pryon_i8_shifted(&x, &mut q_shifted);
            assert!(q_shifted.iter().all(|&v| (-65..=64).contains(&v)));
            assert_eq!(a_params.sum_u8, q_u8.iter().map(|&v| v as i32).sum::<i32>());

            let mut out = vec![0.0_f32; n];
            backend.matvec_pryon_i8_nr4_k16(
                n,
                k,
                &q_shifted,
                a_params,
                &w_packed,
                &fv1,
                &fv2,
                &fv3,
                &w_sums,
                Some(&bias),
                Some(&acc_in),
                &mut out,
            );

            for r in 0..n {
                let err = (out[r] - ref_out[r]).abs();
                assert!(
                    err <= 1e-6,
                    "shape ({n},{k}) row {r}: got {} vs ref {} (err={err})",
                    out[r],
                    ref_out[r]
                );
            }
        }
    }

    #[test]
    fn activations_and_kaldi_lstm_sanity() {
        let b = ScalarRefBackend;

        let mut sm = vec![1.0_f32, 2.0, 3.0, 4.0];
        b.softmax_f32(&mut sm);
        let sum: f32 = sm.iter().sum();
        assert!((sum - 1.0).abs() < 1e-6);
        assert!(sm[3] > sm[2] && sm[2] > sm[1] && sm[1] > sm[0]);

        let mut r = vec![-2.0_f32, 0.0, 3.5];
        b.relu_inplace_f32(&mut r);
        assert_eq!(r, vec![0.0, 0.0, 3.5]);

        let mut s = vec![0.0_f32];
        b.sigmoid_f32(&mut s);
        assert!((s[0] - 0.5).abs() < 1e-7);

        let mut t = vec![0.0_f32];
        b.tanh_f32(&mut t);
        assert!(t[0].abs() < 1e-7);

        // Kaldi [g, i, f, o] with zero gates: g=0, i=0.5, f=0.5, o=0.5 -> c' = 0.5*c, h' = 0.5*tanh(c').
        let gates = vec![0.0_f32; 8];
        let mut c = vec![2.0_f32, -1.0];
        let mut h = vec![0.0_f32; 2];
        b.lstm_gates_kaldi_f32(&gates, &mut c, &mut h);
        assert!((c[0] - 1.0).abs() < 1e-6);
        assert!((c[1] + 0.5).abs() < 1e-6);
        assert!((h[0] - 0.5 * 1.0_f32.tanh()).abs() < 1e-6);
        assert!((h[1] - 0.5 * (-0.5_f32).tanh()).abs() < 1e-6);
    }

    #[test]
    fn dwconv1d_ring_buffer_matches_naive_sequence() {
        let b = ScalarRefBackend;
        // Test stem (k=4, s=2, state=2, m_in=8), body (k=2, s=1, state=1, m_in=2), and MSWW (k=3, s=1, state=2, m_in=1).
        for &(state_rows, channels, m_in, k_t, stride, steps) in &[
            (2usize, 64usize, 8usize, 4usize, 2usize, 3usize),
            (1, 13, 2, 2, 1, 4),
            (2, 19, 1, 3, 1, 5),
        ] {
            let mut seed = 100 + k_t as u64;
            let init_state = rand_f32_vec(&mut seed, state_rows * channels, -1.0, 1.0);
            let kernel = rand_f32_vec(&mut seed, k_t * channels, -0.5, 0.5);
            let mut history = init_state.clone();
            let mut state = init_state;
            let mut head = 0usize;

            for step in 0..steps {
                let input = rand_f32_vec(&mut seed, m_in * channels, -1.0, 1.0);
                history.extend_from_slice(&input);
                let base_row = step * m_in;
                let m_out = (state_rows + m_in - k_t) / stride + 1;
                let mut out = vec![0.0_f32; m_out * channels];
                b.depthwise_conv1d_f32(
                    &mut state, &mut head, state_rows, channels, &input, m_in, &kernel, k_t,
                    stride, true, &mut out,
                );

                for o in 0..m_out {
                    for c in 0..channels {
                        let mut acc = 0.0_f32;
                        for tap in 0..k_t {
                            let r = base_row + o * stride + tap;
                            acc += history[r * channels + c] * kernel[tap * channels + c];
                        }
                        let exp = acc.max(0.0);
                        assert!(
                            (out[o * channels + c] - exp).abs() <= 1e-6,
                            "step {step} o {o} c {c}: {} vs {exp}",
                            out[o * channels + c]
                        );
                    }
                }
            }
        }
    }

    #[cfg(all(target_arch = "arm", target_abi = "eabihf"))]
    #[test]
    fn armv7_neon_matches_scalar_bit_exact() {
        assert_eq!(default_backend().name(), "armv7-neon-a53");
        let scalar = ScalarRefBackend;
        let neon = Armv7NeonA53Backend;
        let mut seed = 0x5EED_CAFE_u64;

        // Odyssey CPUNK HybridGemm shapes + odd tail shapes.
        let cpunk_shapes: &[(usize, usize, usize)] = &[
            (4, 64, 576),
            (2, 576, 576),
            (1, 384, 512),
            (1, 512, 15),
            (3, 100, 19),
            (1, 20, 7),
            (5, 17, 13),
        ];

        for &(m, k, n) in cpunk_shapes {
            let x = rand_f32_vec(&mut seed, m * k, -8.0, 15.0);
            let w = rand_i8_vec(&mut seed, n * k, false);
            let w_packed = pack_nr4_k16_local(&w, n, k);
            let w_sums = row_sums_local(&w, n, k);
            let w_s = rand_f32_vec(&mut seed, n, 0.001, 0.05);
            let w_zp: Vec<i32> = (0..n).map(|_| (lcg(&mut seed) % 120) as i32 - 60).collect();
            let bias = rand_f32_vec(&mut seed, n, -0.5, 0.5);
            let residual = rand_f32_vec(&mut seed, m * n, -2.0, 2.0);

            // Compare quantization byte-for-byte.
            let mut q_scalar = vec![0i8; m * k];
            let mut q_neon = vec![0i8; m * k];
            let mut p_scalar = Vec::with_capacity(m);
            let mut p_neon = Vec::with_capacity(m);
            for row in 0..m {
                let ps = scalar.quantize_cpunk_u8_0_127(
                    &x[row * k..(row + 1) * k],
                    &mut q_scalar[row * k..(row + 1) * k],
                );
                let pn = neon.quantize_cpunk_u8_0_127(
                    &x[row * k..(row + 1) * k],
                    &mut q_neon[row * k..(row + 1) * k],
                );
                assert_eq!(ps.scale, pn.scale, "scale mismatch for ({m},{k},{n}) row {row}");
                assert_eq!(ps.zp, pn.zp, "zp mismatch for ({m},{k},{n}) row {row}");
                assert_eq!(ps.sum_a, pn.sum_a, "sum_a mismatch for ({m},{k},{n}) row {row}");
                p_scalar.push(ps);
                p_neon.push(pn);
            }
            assert_eq!(q_scalar, q_neon, "q_a mismatch for ({m},{k},{n})");

            // Compare raw i32 accumulators (must be EXACT 0 diff!).
            let mut acc_scalar = vec![0i32; m * n];
            let mut acc_neon = vec![0i32; m * n];
            scalar_gemm_i32_nr4_k16(m, n, k, &q_scalar, &w_packed, &mut acc_scalar);
            neon_gemm_i32_nr4_k16(m, n, k, &q_neon, &w_packed, &mut acc_neon);
            assert_eq!(acc_scalar, acc_neon, "i32 accumulator mismatch for ({m},{k},{n})");

            // Compare fused f32 outputs with bias + residual + ReLU.
            let mut out_scalar = vec![0.0_f32; m * n];
            let mut out_neon = vec![0.0_f32; m * n];
            scalar.gemm_cpunk_i8_nr4_k16(
                m, n, k, &q_scalar, &p_scalar, &w_packed, &w_s, &w_zp, &w_sums,
                Some(&bias), Some(&residual), true, &mut out_scalar,
            );
            neon.gemm_cpunk_i8_nr4_k16(
                m, n, k, &q_neon, &p_neon, &w_packed, &w_s, &w_zp, &w_sums,
                Some(&bias), Some(&residual), true, &mut out_neon,
            );
            for i in 0..m * n {
                let err = (out_scalar[i] - out_neon[i]).abs();
                assert!(
                    err <= 1e-6,
                    "CPUNK f32 mismatch for ({m},{k},{n}) idx {i}: {} vs {} (err={err})",
                    out_scalar[i],
                    out_neon[i]
                );
            }
        }

        // AED pryon_i8 shapes.
        let pryon_shapes: &[(usize, usize)] = &[(96, 384), (20, 128), (64, 384), (20, 256), (33, 13)];
        for &(k, n) in pryon_shapes {
            let x = rand_f32_vec(&mut seed, k, -4.0, 6.0);
            let w = rand_i8_vec(&mut seed, n * k, false);
            let w_packed = pack_nr4_k16_local(&w, n, k);
            let w_sums = row_sums_local(&w, n, k);
            let fv1 = rand_f32_vec(&mut seed, n, 10.0, 40.0);
            let fv2 = rand_f32_vec(&mut seed, n, -0.02, 0.02);
            let fv3 = rand_f32_vec(&mut seed, n, -1.0, 1.0);
            let bias = rand_f32_vec(&mut seed, n, -0.5, 0.5);
            let acc_in = rand_f32_vec(&mut seed, n, -0.5, 0.5);

            let mut q_a = vec![0i8; k];
            let a_params = scalar.quantize_pryon_i8_shifted(&x, &mut q_a);
            let mut out_scalar = vec![0.0_f32; n];
            let mut out_neon = vec![0.0_f32; n];

            scalar.matvec_pryon_i8_nr4_k16(
                n, k, &q_a, a_params, &w_packed, &fv1, &fv2, &fv3, &w_sums,
                Some(&bias), Some(&acc_in), &mut out_scalar,
            );
            neon.matvec_pryon_i8_nr4_k16(
                n, k, &q_a, a_params, &w_packed, &fv1, &fv2, &fv3, &w_sums,
                Some(&bias), Some(&acc_in), &mut out_neon,
            );

            for i in 0..n {
                let err = (out_scalar[i] - out_neon[i]).abs();
                assert!(
                    err <= 1e-6,
                    "pryon_i8 mismatch for ({k},{n}) idx {i}: {} vs {} (err={err})",
                    out_scalar[i],
                    out_neon[i]
                );
            }
        }

        // Depthwise conv1d + ReLU NEON vs Scalar.
        for &(state_rows, channels, m_in, k_t, stride) in
            &[(2, 64, 8, 4, 2), (1, 576, 2, 2, 1), (2, 19, 1, 3, 1)]
        {
            let init_state = rand_f32_vec(&mut seed, state_rows * channels, -2.0, 2.0);
            let input = rand_f32_vec(&mut seed, m_in * channels, -2.0, 2.0);
            let kernel = rand_f32_vec(&mut seed, k_t * channels, -1.0, 1.0);
            let m_out = (state_rows + m_in - k_t) / stride + 1;

            let (mut s_state, mut n_state) = (init_state.clone(), init_state);
            let (mut s_head, mut n_head) = (0usize, 0usize);
            let (mut s_out, mut n_out) = (vec![0.0; m_out * channels], vec![0.0; m_out * channels]);

            scalar.depthwise_conv1d_f32(
                &mut s_state, &mut s_head, state_rows, channels, &input, m_in, &kernel, k_t,
                stride, true, &mut s_out,
            );
            neon.depthwise_conv1d_f32(
                &mut n_state, &mut n_head, state_rows, channels, &input, m_in, &kernel, k_t,
                stride, true, &mut n_out,
            );

            assert_eq!(s_head, n_head);
            assert_eq!(s_state, n_state);
            for i in 0..s_out.len() {
                assert!((s_out[i] - n_out[i]).abs() <= 1e-6);
            }
        }

        // ReLU NEON vs Scalar.
        let base = rand_f32_vec(&mut seed, 131, -5.0, 5.0);
        let (mut rs, mut rn) = (base.clone(), base);
        scalar.relu_inplace_f32(&mut rs);
        neon.relu_inplace_f32(&mut rn);
        assert_eq!(rs, rn);

        // Edge case: extreme offset falls back safely to exact scalar rounding.
        let ext: Vec<f32> = (0..17).map(|i| 1.0e8 + i as f32 * 0.5).collect();
        let (mut qs, mut qn) = (vec![0i8; 17], vec![0i8; 17]);
        let ps = scalar.quantize_cpunk_u8_0_127(&ext, &mut qs);
        let pn = neon.quantize_cpunk_u8_0_127(&ext, &mut qn);
        assert_eq!(ps, pn);
        assert_eq!(qs, qn);

        // Edge case: worst-case signed i8=-128 weights * max activation (127 or -65) -> zero i16 overflow.
        let qa_max = vec![127i8; 2 * 64];
        let w_min = vec![-128i8; 8 * 64];
        let w_min_packed = pack_nr4_k16_local(&w_min, 8, 64);
        let (mut acc_s, mut acc_n) = (vec![0i32; 2 * 8], vec![0i32; 2 * 8]);
        scalar_gemm_i32_nr4_k16(2, 8, 64, &qa_max, &w_min_packed, &mut acc_s);
        neon_gemm_i32_nr4_k16(2, 8, 64, &qa_max, &w_min_packed, &mut acc_n);
        assert_eq!(acc_s, acc_n);
        assert!(acc_n.iter().all(|&v| v == 64 * 127 * -128));
    }

    #[cfg(all(target_arch = "arm", target_abi = "eabihf"))]
    #[test]
    fn armv7_neon_i16_matches_scalar_bit_exact() {
        fn pack_nr4_k8_local(w: &[i16], rows: usize, cols: usize) -> Vec<i16> {
            let n_panels = rows.div_ceil(4);
            let k_blocks = cols.div_ceil(8);
            let mut out = vec![0i16; n_panels * k_blocks * 32];
            let mut dst = 0usize;
            for np in 0..n_panels {
                for kb in 0..k_blocks {
                    for n_sub in 0..4 {
                        let r = np * 4 + n_sub;
                        if r < rows {
                            let valid_k = cols.saturating_sub(kb * 8).min(8);
                            let src = r * cols + kb * 8;
                            out[dst..dst + valid_k].copy_from_slice(&w[src..src + valid_k]);
                        }
                        dst += 8;
                    }
                }
            }
            out
        }

        let scalar = ScalarRefBackend;
        let neon = Armv7NeonA53Backend;
        let mut seed = 0x1616_C0DE_u64;

        // Standalone COMPUTER shapes + KC=64 boundary + odd tails.
        let shapes: &[(usize, usize, usize)] = &[
            (18, 1440, 128),
            (4, 35, 96),
            (6, 1024, 128),
            (1, 1400, 200),
            (1, 200, 15),
            (1, 20, 2),
            (3, 64, 13),
            (5, 71, 9),
        ];

        for &(m, k, n) in shapes {
            let max_span = ((46340.0_f32 / (k as f32).sqrt()).floor() as i32 - 1).min(10362);
            let x = rand_f32_vec(&mut seed, m * k, -10.0, 18.0);
            let w: Vec<i16> = (0..n * k)
                .map(|_| ((lcg(&mut seed) % (2 * max_span as u32 + 1)) as i32 - max_span) as i16)
                .collect();
            let w_packed = pack_nr4_k8_local(&w, n, k);
            let w_sums: Vec<i32> = (0..n)
                .map(|r| w[r * k..(r + 1) * k].iter().map(|&v| v as i32).sum())
                .collect();
            let w_s = rand_f32_vec(&mut seed, n, 1e-5, 1e-3);
            let w_zp: Vec<i32> = (0..n).map(|_| (lcg(&mut seed) % 2000) as i32 - 1000).collect();
            let bias = rand_f32_vec(&mut seed, n, -0.5, 0.5);
            let residual = rand_f32_vec(&mut seed, m * n, -1.0, 1.0);

            let mut q_scalar = vec![0i16; m * k];
            let mut q_neon = vec![0i16; m * k];
            let mut p_scalar = Vec::with_capacity(m);
            let mut p_neon = Vec::with_capacity(m);
            for row in 0..m {
                let ps = scalar.quantize_cpunk_i16(
                    &x[row * k..(row + 1) * k],
                    &mut q_scalar[row * k..(row + 1) * k],
                );
                let pn = neon.quantize_cpunk_i16(
                    &x[row * k..(row + 1) * k],
                    &mut q_neon[row * k..(row + 1) * k],
                );
                assert_eq!(ps.scale, pn.scale, "i16 scale mismatch ({m},{k},{n}) row {row}");
                assert_eq!(ps.zp, pn.zp, "i16 zp mismatch ({m},{k},{n}) row {row}");
                assert_eq!(ps.sum_a, pn.sum_a, "i16 sum_a mismatch ({m},{k},{n}) row {row}");
                p_scalar.push(ps);
                p_neon.push(pn);
            }
            assert_eq!(q_scalar, q_neon, "i16 q_a mismatch ({m},{k},{n})");

            // Raw i32 accumulators MUST match bit-exact (0 diff).
            let mut acc_s = vec![0i32; m * n];
            let mut acc_n = vec![0i32; m * n];
            scalar_gemm_i16_i32_nr4_k8(m, n, k, &q_scalar, &w_packed, &mut acc_s);
            neon_gemm_i16_i32_nr4_k8(m, n, k, &q_neon, &w_packed, &mut acc_n);
            assert_eq!(acc_s, acc_n, "i16 raw i32 accumulator mismatch ({m},{k},{n})");

            let mut out_s = vec![0.0_f32; m * n];
            let mut out_n = vec![0.0_f32; m * n];
            scalar.gemm_cpunk_i16_nr4_k8(
                m, n, k, &q_scalar, &p_scalar, &w_packed, &w_s, &w_zp, &w_sums,
                Some(&bias), Some(&residual), true, &mut out_s,
            );
            neon.gemm_cpunk_i16_nr4_k8(
                m, n, k, &q_neon, &p_neon, &w_packed, &w_s, &w_zp, &w_sums,
                Some(&bias), Some(&residual), true, &mut out_n,
            );
            for i in 0..m * n {
                assert!(
                    (out_s[i] - out_n[i]).abs() <= 1e-6,
                    "i16 f32 mismatch ({m},{k},{n}) idx {i}: {} vs {}",
                    out_s[i],
                    out_n[i]
                );
            }
        }

        // Worst-case COMPUTER K=20 and K=1440 bounds (near i32::MAX, zero overflow).
        let qa20 = vec![10361i16; 2 * 20];
        let w20 = vec![-10362i16; 8 * 20];
        let wp20 = pack_nr4_k8_local(&w20, 8, 20);
        let (mut as20, mut an20) = (vec![0i32; 16], vec![0i32; 16]);
        scalar_gemm_i16_i32_nr4_k8(2, 8, 20, &qa20, &wp20, &mut as20);
        neon_gemm_i16_i32_nr4_k8(2, 8, 20, &qa20, &wp20, &mut an20);
        assert_eq!(as20, an20);
        assert!(an20.iter().all(|&v| v == 20 * 10361 * -10362));

        let qa1440 = vec![1220i16; 2 * 1440];
        let w1440 = vec![1221i16; 8 * 1440];
        let wp1440 = pack_nr4_k8_local(&w1440, 8, 1440);
        let (mut as1440, mut an1440) = (vec![0i32; 16], vec![0i32; 16]);
        scalar_gemm_i16_i32_nr4_k8(2, 8, 1440, &qa1440, &wp1440, &mut as1440);
        neon_gemm_i16_i32_nr4_k8(2, 8, 1440, &qa1440, &wp1440, &mut an1440);
        assert_eq!(as1440, an1440);
        assert!(an1440.iter().all(|&v| v == 1440 * 1220 * 1221));

        // Extreme offset falls back safely to scalar rounding.
        let ext: Vec<f32> = (0..17).map(|i| 1.0e8 + i as f32 * 0.5).collect();
        let (mut qs, mut qn) = (vec![0i16; 17], vec![0i16; 17]);
        let ps = scalar.quantize_cpunk_i16(&ext, &mut qs);
        let pn = neon.quantize_cpunk_i16(&ext, &mut qn);
        assert_eq!(ps, pn);
        assert_eq!(qs, qn);
    }

    #[test]
    fn default_backend_runs_end_to_end() {
        let backend = default_backend();
        let mut seed = 7;
        let x = rand_f32_vec(&mut seed, 64, -1.0, 1.0);
        let mut q = vec![0i8; 64];
        let p = backend.quantize_cpunk_u8_0_127(&x, &mut q);
        assert!(p.scale > 0.0);
        assert!(!backend.name().is_empty());
    }
}
