//! AArch64 NEON backend demonstrating multi-architecture retargetability via `EneBackend`.

use core::arch::aarch64::{
    vaddvq_s32, vdupq_n_f32, vdupq_n_s32, vget_low_s16, vget_low_s8, vld1q_f32, vld1q_s16,
    vld1q_s8, vmaxq_f32, vmlal_high_s16, vmlal_high_s8, vmull_s16, vmull_s8, vpadalq_s16,
    vst1q_f32,
};

use crate::scalar::{cpunk_epilogue, pryon_i8_epilogue, ScalarRefBackend};
use crate::{
    CpunkQuantParams, EneBackend, PryonI8QuantParams, KC_I16_TILE, PANEL_K_STEP_I16,
    PANEL_K_STEP_I8, PANEL_NR,
};

const KC_I16_BLOCKS: usize = KC_I16_TILE / PANEL_K_STEP_I16;

/// Portable AArch64 NEON backend sharing the exact `NR=4, K_STEP=16` packed weight format.
#[derive(Clone, Copy, Debug, Default)]
pub struct Aarch64NeonBackend;

impl Aarch64NeonBackend {
    pub const fn new() -> Self {
        Self
    }
}

#[inline]
unsafe fn dot_nr4_i8(a_ptr: *const i8, wp_start: *const i8, k: usize) -> [i32; 4] {
    let k_full = k / PANEL_K_STEP_I8;
    let k_tail = k % PANEL_K_STEP_I8;

    let mut acc0 = vdupq_n_s32(0);
    let mut acc1 = vdupq_n_s32(0);
    let mut acc2 = vdupq_n_s32(0);
    let mut acc3 = vdupq_n_s32(0);

    let mut x = a_ptr;
    let mut wp = wp_start;

    for _ in 0..k_full {
        let a = vld1q_s8(x);
        let a_lo = vget_low_s8(a);
        let w0 = vld1q_s8(wp);
        let w1 = vld1q_s8(wp.add(16));
        let w2 = vld1q_s8(wp.add(32));
        let w3 = vld1q_s8(wp.add(48));

        acc0 = vpadalq_s16(acc0, vmlal_high_s8(vmull_s8(a_lo, vget_low_s8(w0)), a, w0));
        acc1 = vpadalq_s16(acc1, vmlal_high_s8(vmull_s8(a_lo, vget_low_s8(w1)), a, w1));
        acc2 = vpadalq_s16(acc2, vmlal_high_s8(vmull_s8(a_lo, vget_low_s8(w2)), a, w2));
        acc3 = vpadalq_s16(acc3, vmlal_high_s8(vmull_s8(a_lo, vget_low_s8(w3)), a, w3));

        x = x.add(16);
        wp = wp.add(64);
    }

    if k_tail != 0 {
        let mut tail = [0i8; 16];
        core::ptr::copy_nonoverlapping(x, tail.as_mut_ptr(), k_tail);
        let a = vld1q_s8(tail.as_ptr());
        let a_lo = vget_low_s8(a);
        let w0 = vld1q_s8(wp);
        let w1 = vld1q_s8(wp.add(16));
        let w2 = vld1q_s8(wp.add(32));
        let w3 = vld1q_s8(wp.add(48));

        acc0 = vpadalq_s16(acc0, vmlal_high_s8(vmull_s8(a_lo, vget_low_s8(w0)), a, w0));
        acc1 = vpadalq_s16(acc1, vmlal_high_s8(vmull_s8(a_lo, vget_low_s8(w1)), a, w1));
        acc2 = vpadalq_s16(acc2, vmlal_high_s8(vmull_s8(a_lo, vget_low_s8(w2)), a, w2));
        acc3 = vpadalq_s16(acc3, vmlal_high_s8(vmull_s8(a_lo, vget_low_s8(w3)), a, w3));
    }

    [
        vaddvq_s32(acc0),
        vaddvq_s32(acc1),
        vaddvq_s32(acc2),
        vaddvq_s32(acc3),
    ]
}

#[inline]
unsafe fn dot_nr4_i16(a_ptr: *const i16, wp_start: *const i16, k: usize) -> [i32; 4] {
    let k_full = k / PANEL_K_STEP_I16;
    let k_tail = k % PANEL_K_STEP_I16;

    let mut out = [0i32; 4];
    let mut x = a_ptr;
    let mut wp = wp_start;
    let mut kb = 0usize;
    while kb < k_full {
        let chunk = (k_full - kb).min(KC_I16_BLOCKS);
        for _ in 0..chunk {
            let a = vld1q_s16(x);
            let a_lo = vget_low_s16(a);
            let w0 = vld1q_s16(wp);
            let w1 = vld1q_s16(wp.add(8));
            let w2 = vld1q_s16(wp.add(16));
            let w3 = vld1q_s16(wp.add(24));

            out[0] += vaddvq_s32(vmlal_high_s16(vmull_s16(a_lo, vget_low_s16(w0)), a, w0));
            out[1] += vaddvq_s32(vmlal_high_s16(vmull_s16(a_lo, vget_low_s16(w1)), a, w1));
            out[2] += vaddvq_s32(vmlal_high_s16(vmull_s16(a_lo, vget_low_s16(w2)), a, w2));
            out[3] += vaddvq_s32(vmlal_high_s16(vmull_s16(a_lo, vget_low_s16(w3)), a, w3));

            x = x.add(8);
            wp = wp.add(32);
        }
        kb += chunk;
    }

    if k_tail != 0 {
        let mut tail = [0i16; 8];
        core::ptr::copy_nonoverlapping(x, tail.as_mut_ptr(), k_tail);
        let a = vld1q_s16(tail.as_ptr());
        let a_lo = vget_low_s16(a);
        let w0 = vld1q_s16(wp);
        let w1 = vld1q_s16(wp.add(8));
        let w2 = vld1q_s16(wp.add(16));
        let w3 = vld1q_s16(wp.add(24));

        out[0] += vaddvq_s32(vmlal_high_s16(vmull_s16(a_lo, vget_low_s16(w0)), a, w0));
        out[1] += vaddvq_s32(vmlal_high_s16(vmull_s16(a_lo, vget_low_s16(w1)), a, w1));
        out[2] += vaddvq_s32(vmlal_high_s16(vmull_s16(a_lo, vget_low_s16(w2)), a, w2));
        out[3] += vaddvq_s32(vmlal_high_s16(vmull_s16(a_lo, vget_low_s16(w3)), a, w3));
    }

    out
}

impl EneBackend for Aarch64NeonBackend {
    fn name(&self) -> &'static str {
        "aarch64-neon"
    }

    fn quantize_cpunk_u8_0_127(&self, x: &[f32], q_out: &mut [i8]) -> CpunkQuantParams {
        ScalarRefBackend.quantize_cpunk_u8_0_127(x, q_out)
    }

    fn quantize_cpunk_i16(&self, x: &[f32], q_out: &mut [i16]) -> CpunkQuantParams {
        ScalarRefBackend.quantize_cpunk_i16(x, q_out)
    }

    fn quantize_pryon_i8_shifted(&self, x: &[f32], q_out: &mut [i8]) -> PryonI8QuantParams {
        ScalarRefBackend.quantize_pryon_i8_shifted(x, q_out)
    }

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
    ) {
        let k_blocks = k.div_ceil(PANEL_K_STEP_I8);
        let n_panels = n.div_ceil(PANEL_NR);
        let panel_stride = k_blocks * PANEL_NR * PANEL_K_STEP_I8;
        assert_eq!(q_a.len(), m * k);
        assert_eq!(a_params.len(), m);
        assert!(w_packed.len() >= n_panels * panel_stride);
        assert!(w_s.len() >= n && w_zp.len() >= n && w_sums.len() >= n);
        if let Some(b) = bias {
            assert!(b.len() >= n);
        }
        if let Some(res) = residual {
            assert!(res.len() >= m * n);
        }
        assert_eq!(out.len(), m * n);

        let k_f = k as f32;
        for row in 0..m {
            let ap = a_params[row];
            let zp_f = ap.zp as f32;
            let diff_f = (ap.sum_a as f32) - zp_f * k_f;
            let a_ptr = q_a[row * k..].as_ptr();
            let row_off = row * n;

            for np in 0..n_panels {
                let n_base = np * PANEL_NR;
                let valid_n = (n - n_base).min(PANEL_NR);
                let wp = w_packed[np * panel_stride..].as_ptr();
                let acc = unsafe { dot_nr4_i8(a_ptr, wp, k) };
                for n_sub in 0..valid_n {
                    cpunk_epilogue(
                        acc[n_sub],
                        row_off,
                        n_base + n_sub,
                        ap.scale,
                        zp_f,
                        diff_f,
                        w_s,
                        w_zp,
                        w_sums,
                        bias,
                        residual,
                        relu,
                        out,
                    );
                }
            }
        }
    }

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
    ) {
        let k_blocks = k.div_ceil(PANEL_K_STEP_I16);
        let n_panels = n.div_ceil(PANEL_NR);
        let panel_stride = k_blocks * PANEL_NR * PANEL_K_STEP_I16;
        assert_eq!(q_a.len(), m * k);
        assert_eq!(a_params.len(), m);
        assert!(w_packed.len() >= n_panels * panel_stride);
        assert!(w_s.len() >= n && w_zp.len() >= n && w_sums.len() >= n);
        if let Some(b) = bias {
            assert!(b.len() >= n);
        }
        if let Some(res) = residual {
            assert!(res.len() >= m * n);
        }
        assert_eq!(out.len(), m * n);

        let k_f = k as f32;
        for row in 0..m {
            let ap = a_params[row];
            let zp_f = ap.zp as f32;
            let diff_f = (ap.sum_a as f32) - zp_f * k_f;
            let a_ptr = q_a[row * k..].as_ptr();
            let row_off = row * n;

            for np in 0..n_panels {
                let n_base = np * PANEL_NR;
                let valid_n = (n - n_base).min(PANEL_NR);
                let wp = w_packed[np * panel_stride..].as_ptr();
                let acc = unsafe { dot_nr4_i16(a_ptr, wp, k) };
                for n_sub in 0..valid_n {
                    cpunk_epilogue(
                        acc[n_sub],
                        row_off,
                        n_base + n_sub,
                        ap.scale,
                        zp_f,
                        diff_f,
                        w_s,
                        w_zp,
                        w_sums,
                        bias,
                        residual,
                        relu,
                        out,
                    );
                }
            }
        }
    }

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
    ) {
        let k_blocks = k.div_ceil(PANEL_K_STEP_I8);
        let n_panels = n.div_ceil(PANEL_NR);
        let panel_stride = k_blocks * PANEL_NR * PANEL_K_STEP_I8;
        assert_eq!(q_a_shifted.len(), k);
        assert!(w_packed.len() >= n_panels * panel_stride);
        assert!(fv1.len() >= n && fv2.len() >= n && fv3.len() >= n && w_sums.len() >= n);
        if let Some(b) = bias {
            assert!(b.len() >= n);
        }
        if let Some(a) = acc_in {
            assert!(a.len() >= n);
        }
        assert_eq!(out.len(), n);

        let a_ptr = q_a_shifted.as_ptr();
        for np in 0..n_panels {
            let n_base = np * PANEL_NR;
            let valid_n = (n - n_base).min(PANEL_NR);
            let wp = w_packed[np * panel_stride..].as_ptr();
            let acc = unsafe { dot_nr4_i8(a_ptr, wp, k) };
            for n_sub in 0..valid_n {
                pryon_i8_epilogue(
                    acc[n_sub],
                    n_base + n_sub,
                    a_params,
                    fv1,
                    fv2,
                    fv3,
                    w_sums,
                    bias,
                    acc_in,
                    out,
                );
            }
        }
    }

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
    ) {
        ScalarRefBackend.depthwise_conv1d_f32(
            state, state_head, state_rows, channels, input, m_in, kernel, k_t, stride, relu, out,
        );
    }

    fn softmax_f32(&self, x: &mut [f32]) {
        ScalarRefBackend.softmax_f32(x);
    }

    fn relu_inplace_f32(&self, x: &mut [f32]) {
        let len = x.len();
        let mut i = 0usize;
        unsafe {
            let zero = vdupq_n_f32(0.0);
            while i + 4 <= len {
                let ptr = x.as_mut_ptr().add(i);
                vst1q_f32(ptr, vmaxq_f32(vld1q_f32(ptr), zero));
                i += 4;
            }
        }
        while i < len {
            if x[i] < 0.0 {
                x[i] = 0.0;
            }
            i += 1;
        }
    }

    fn sigmoid_f32(&self, x: &mut [f32]) {
        ScalarRefBackend.sigmoid_f32(x);
    }

    fn tanh_f32(&self, x: &mut [f32]) {
        ScalarRefBackend.tanh_f32(x);
    }

    fn lstm_gates_kaldi_f32(&self, gates: &[f32], c_state: &mut [f32], h_state: &mut [f32]) {
        ScalarRefBackend.lstm_gates_kaldi_f32(gates, c_state, h_state);
    }
}
