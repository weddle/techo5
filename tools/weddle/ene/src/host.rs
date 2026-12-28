//! Host-only dispatch for local synthetic replay. Keep the ENE runtime,
//! quantizers and all non-specialized operations as the scalar reference.
use ene_kernels::{
    CpunkQuantParams as Q, EneBackend, PryonI8QuantParams as P, ScalarRefBackend as Ref,
};

#[derive(Clone, Copy)]
pub struct Host;

macro_rules! reference {
    ($fn:ident($($arg:ident : $ty:ty),* $(,)?) $(-> $ret:ty)?) => {
        fn $fn(&self, $($arg:$ty),*) $(-> $ret)? {
            Ref.$fn($($arg),*)
        }
    }
}

impl EneBackend for Host {
    fn name(&self) -> &'static str {
        "wake-host"
    }
    reference!(quantize_cpunk_u8_0_127(x: &[f32], y: &mut [i8]) -> Q);
    reference!(quantize_cpunk_i16(x: &[f32], y: &mut [i16]) -> Q);
    reference!(quantize_pryon_i8_shifted(x: &[f32], y: &mut [i8]) -> P);
    reference!(
        gemm_cpunk_i16_nr4_k8(
            m: usize,
            n: usize,
            k: usize,
            x: &[i16],
            q: &[Q],
            w: &[i16],
            s: &[f32],
            z: &[i32],
            sums: &[i32],
            b: Option<&[f32]>,
            res: Option<&[f32]>,
            relu: bool,
            dst: &mut [f32],
        )
    );
    reference!(
        matvec_pryon_i8_nr4_k16(
            n: usize,
            k: usize,
            x: &[i8],
            q: P,
            w: &[i8],
            a: &[f32],
            b: &[f32],
            c: &[f32],
            sums: &[i32],
            bias: Option<&[f32]>,
            r: Option<&[f32]>,
            dst: &mut [f32],
        )
    );
    reference!(
        depthwise_conv1d_f32(
            state: &mut [f32],
            p: &mut usize,
            a: usize,
            b: usize,
            x: &[f32],
            k: usize,
            w: &[f32],
            c: usize,
            d: usize,
            activation: bool,
            dst: &mut [f32],
        )
    );
    reference!(softmax_f32(x: &mut [f32]));
    reference!(relu_inplace_f32(x: &mut [f32]));
    reference!(sigmoid_f32(x: &mut [f32]));
    reference!(tanh_f32(x: &mut [f32]));
    reference!(lstm_gates_kaldi_f32(x: &[f32], a: &mut [f32], b: &mut [f32]));

    fn gemm_cpunk_i8_nr4_k16(
        &self,
        m: usize,
        n: usize,
        k: usize,
        x: &[i8],
        q: &[Q],
        w: &[i8],
        s: &[f32],
        z: &[i32],
        sums: &[i32],
        b: Option<&[f32]>,
        res: Option<&[f32]>,
        relu: bool,
        dst: &mut [f32],
    ) {
        if !is_x86_feature_detected!("avx2")
            || !n.is_multiple_of(4)
            || !k.is_multiple_of(16)
            || k == 0
            || n == 0
            || x.iter().any(|&v| v < 0)
        {
            return Ref.gemm_cpunk_i8_nr4_k16(m, n, k, x, q, w, s, z, sums, b, res, relu, dst);
        }
        // SAFETY: AVX2 checked above. Activation pairs are unsigned 7-bit.
        unsafe {
            multiply(m, n, k, x, q, w, s, z, sums, b, res, relu, dst);
        }
    }
}

use std::arch::x86_64::*;

#[target_feature(enable = "avx2")]
#[allow(clippy::too_many_arguments)]
unsafe fn multiply(
    m: usize,
    n: usize,
    k: usize,
    x: &[i8],
    q: &[Q],
    w: &[i8],
    s: &[f32],
    z: &[i32],
    sums: &[i32],
    b: Option<&[f32]>,
    res: Option<&[f32]>,
    relu: bool,
    dst: &mut [f32],
) {
    for i in 0..m {
        let row = &x[i * k..][..k];
        let a = &q[i];
        for col in (0..n).step_by(4) {
            let block = &w[col * k..][..4 * k];
            let mut low = _mm256_setzero_si256();
            let mut high = low;
            let ones = _mm256_set1_epi16(1);
            for (input, weights) in row
                .as_chunks::<16>()
                .0
                .iter()
                .zip(block.as_chunks::<64>().0)
            {
                // SAFETY: nonoverlapping 16 and 64 byte chunks, unaligned loads.
                let (v, left, right) = unsafe {
                    (
                        _mm256_broadcastsi128_si256(_mm_loadu_si128(input.as_ptr().cast())),
                        _mm256_loadu_si256(weights.as_ptr().cast()),
                        _mm256_loadu_si256(weights[32..].as_ptr().cast()),
                    )
                };
                // Each pair sum fits i16 even for (-128 * 127) twice.
                low = _mm256_add_epi32(low, _mm256_madd_epi16(_mm256_maddubs_epi16(v, left), ones));
                high = _mm256_add_epi32(
                    high,
                    _mm256_madd_epi16(_mm256_maddubs_epi16(v, right), ones),
                );
            }
            let pairs = _mm256_hadd_epi32(low, high);
            let dots = _mm256_hadd_epi32(pairs, pairs);
            let products: [i32; 4] = unsafe {
                // SAFETY: four fully initialized i32 lanes.
                std::mem::transmute(_mm_unpacklo_epi32(
                    _mm256_castsi256_si128(dots),
                    _mm256_extracti128_si256::<1>(dots),
                ))
            };
            for (j, dot) in products.into_iter().enumerate() {
                let c = col + j;
                let out = i * n + c;
                let corrected = dot - a.zp * sums[c] - z[c] * (a.sum_a - k as i32 * a.zp);
                let mut y = corrected as f32 * s[c] * a.scale;
                if let Some(bias) = b {
                    y += bias[c];
                }
                if let Some(residual) = res {
                    y += residual[out];
                }
                dst[out] = if relu { y.max(0.) } else { y };
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn extreme_pairs_are_exact() {
        for weight in [-128, 127] {
            let mut actual = [0.; 4];
            Host.gemm_cpunk_i8_nr4_k16(
                1,
                4,
                16,
                &[127; 16],
                &[Q {
                    scale: 1.,
                    zp: 0,
                    sum_a: 127 * 16,
                }],
                &[weight; 64],
                &[1.; 4],
                &[0; 4],
                &[0; 4],
                None,
                None,
                false,
                &mut actual,
            );
            assert_eq!(actual, [127. * 16. * f32::from(weight); 4]);
        }
    }

    #[test]
    fn packed_matches_scalar() {
        for (m, n, k) in [
            (1usize, 4usize, 16usize),
            (3, 12, 64),
            (8, 124, 256),
            (2, 7, 16),
        ] {
            let act: Vec<_> = (0..m * k).map(|i| ((i * 59 + 23) % 128) as i8).collect();
            let q: Vec<Q> = act
                .chunks(k)
                .map(|r| Q {
                    scale: 0.012731,
                    zp: 75,
                    sum_a: r.iter().map(|&v| i32::from(v)).sum(),
                })
                .collect();
            let weights: Vec<_> = (0..n.div_ceil(4) * 4 * k.div_ceil(16) * 16)
                .map(|i| ((i * 43 + i * i / 535) % 256) as i8)
                .collect();
            let sums: Vec<i32> = (0..n).map(|i| (i as i32 * 117) % 2003 - 971).collect();
            let zero: Vec<i32> = (0..n).map(|i| (i as i32 * 5) % 24 - 12).collect();
            let scales: Vec<f32> = (0..n).map(|i| 0.0083847 + i as f32 * 0.0002).collect();
            let bias = vec![0.21281; n];
            let extra = vec![-0.8753; m * n];
            for b in [None, Some(bias.as_slice())] {
                for skip in [None, Some(extra.as_slice())] {
                    for relu in [false, true] {
                        let mut expected = vec![0.; m * n];
                        let mut actual = expected.clone();
                        Ref.gemm_cpunk_i8_nr4_k16(
                            m,
                            n,
                            k,
                            &act,
                            &q,
                            &weights,
                            &scales,
                            &zero,
                            &sums,
                            b,
                            skip,
                            relu,
                            &mut expected,
                        );
                        Host.gemm_cpunk_i8_nr4_k16(
                            m,
                            n,
                            k,
                            &act,
                            &q,
                            &weights,
                            &scales,
                            &zero,
                            &sums,
                            b,
                            skip,
                            relu,
                            &mut actual,
                        );
                        for (a, e) in actual.iter().zip(&expected) {
                            assert_eq!(a.to_bits(), e.to_bits());
                        }
                    }
                }
            }
        }
    }
}
