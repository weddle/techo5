//! Hand-tuned ARMv7 NEON backend for Cortex-A53 (`MT8163` / Echo Dot 2nd Gen).
//!
//! Uses stable `core::arch::asm!` (required on stable `rustc` where `stdarch_arm_neon_intrinsics`
//! is unstable) to guarantee exact, zero-spill register allocation across ARMv7's `q0–q15`:
//! - `MR=2, NR=4` (`m >= 2`, e.g., all ten `576×576` layers of `odyssey_encoder`):
//!   - `q8–q15`: 8 × `i32x4` accumulators (`m=0..2, n=0..4`)
//!   - `q0, q1`: 2 × `i8x16` activation rows (`32 B`)
//!   - `q2–q5`: 4 × `i8x16` packed weights (`64 B` = 1 Cortex-A53 cache line)
//!   - `q6, q7`: 2 × `i16x8` ping-pong widening product scratch
//! - `MR=1, NR=8` (`m == 1` or odd tail row, reading 2 adjacent `NR=4` panels):
//!   - `q8–q15`: 8 × `i32x4` accumulators (`n=0..8`)
//!   - `q0`: 1 × `i8x16` activation row reused across all 8 channels
//!   - `q1–q4`: 4 × `i8x16` packed weights (`n=0..3` then `n=4..7`)
//!   - `q5–q7`: 3 × `i16x8` product scratch

use core::arch::asm;

use crate::scalar::{
    compute_cpunk_params, compute_cpunk_params_i16, cpunk_epilogue, pryon_i8_epilogue,
    quantize_cpunk_i16_scalar_elem, quantize_cpunk_scalar_elem, update_dwconv_ring,
    ScalarRefBackend,
};
use crate::{
    CpunkQuantParams, EneBackend, PryonI8QuantParams, KC_I16_TILE, PANEL_K_STEP_I16,
    PANEL_K_STEP_I8, PANEL_NR,
};

const KC_I16_BLOCKS: usize = KC_I16_TILE / PANEL_K_STEP_I16;

/// IEEE-754 RNE magic bias (`1.5 * 2^23`), matching `libpryon.so` (`0x01a4d458`).
const RNE_MAGIC_F32: f32 = 12_582_912.0;
const RNE_MAGIC_BITS: i32 = 0x4B40_0000_u32 as i32;

/// Hand-tuned ARMv7 NEON Cortex-A53 backend.
#[derive(Clone, Copy, Debug, Default)]
pub struct Armv7NeonA53Backend;

impl Armv7NeonA53Backend {
    pub const fn new() -> Self {
        Self
    }
}

#[inline(always)]
unsafe fn load_a_tail_16(src: *const i8, valid_k: usize, buf: &mut [i8; 16]) {
    *buf = [0i8; 16];
    core::ptr::copy_nonoverlapping(src, buf.as_mut_ptr(), valid_k);
}

/// Runs `k_blocks` iterations of the `MR=2, NR=4` NEON inner loop (`docs/03` §3.3).
///
/// Overflow-free for both `CPUNK` (`[0, 127] * [-128, 127]`: `2 * 127 * 128 = 32,512 < 32,767`)
/// and shifted `pryon_i8` (`[-65, 64] * [-128, 127]`: `2 * 65 * 128 = 16,640 < 32,767`).
#[inline(never)]
unsafe fn mr2_nr4_blocks_neon(
    a0_ptr: *const i8,
    a1_ptr: *const i8,
    w_panel_ptr: *const i8,
    k_blocks: usize,
    out0: &mut [i32; 4],
    out1: &mut [i32; 4],
) {
    debug_assert!(k_blocks > 0);
    asm!(
        "vmov.i32 q8, #0",
        "vmov.i32 q9, #0",
        "vmov.i32 q10, #0",
        "vmov.i32 q11, #0",
        "vmov.i32 q12, #0",
        "vmov.i32 q13, #0",
        "vmov.i32 q14, #0",
        "vmov.i32 q15, #0",
        "2:",
        "pld [{wp}, #256]",
        "vld1.8 {{q0}}, [{x0}]!",
        "vld1.8 {{q1}}, [{x1}]!",
        "vld1.8 {{q2, q3}}, [{wp}]!",
        "vld1.8 {{q4, q5}}, [{wp}]!",
        // Interleaved m=0 and m=1 hides vmull -> vmlal -> vpadal latency on in-order A53.
        "vmull.s8 q6, d0, d4",
        "vmull.s8 q7, d2, d4",
        "vmlal.s8 q6, d1, d5",
        "vmlal.s8 q7, d3, d5",
        "vpadal.s16 q8, q6",
        "vpadal.s16 q12, q7",
        "vmull.s8 q6, d0, d6",
        "vmull.s8 q7, d2, d6",
        "vmlal.s8 q6, d1, d7",
        "vmlal.s8 q7, d3, d7",
        "vpadal.s16 q9, q6",
        "vpadal.s16 q13, q7",
        "vmull.s8 q6, d0, d8",
        "vmull.s8 q7, d2, d8",
        "vmlal.s8 q6, d1, d9",
        "vmlal.s8 q7, d3, d9",
        "vpadal.s16 q10, q6",
        "vpadal.s16 q14, q7",
        "vmull.s8 q6, d0, d10",
        "vmull.s8 q7, d2, d10",
        "vmlal.s8 q6, d1, d11",
        "vmlal.s8 q7, d3, d11",
        "vpadal.s16 q11, q6",
        "vpadal.s16 q15, q7",
        "subs {cnt}, {cnt}, #1",
        "bne 2b",
        // Horizontal reduce row m=0 (`q8..q11` -> 4 × i32).
        "vadd.i32 d0, d16, d17",
        "vadd.i32 d1, d18, d19",
        "vadd.i32 d2, d20, d21",
        "vadd.i32 d3, d22, d23",
        "vpadd.i32 d0, d0, d1",
        "vpadd.i32 d1, d2, d3",
        "vst1.32 {{d0, d1}}, [{o0}]",
        // Horizontal reduce row m=1 (`q12..q15` -> 4 × i32).
        "vadd.i32 d0, d24, d25",
        "vadd.i32 d1, d26, d27",
        "vadd.i32 d2, d28, d29",
        "vadd.i32 d3, d30, d31",
        "vpadd.i32 d0, d0, d1",
        "vpadd.i32 d1, d2, d3",
        "vst1.32 {{d0, d1}}, [{o1}]",
        x0 = inout(reg) a0_ptr => _,
        x1 = inout(reg) a1_ptr => _,
        wp = inout(reg) w_panel_ptr => _,
        cnt = inout(reg) k_blocks => _,
        o0 = in(reg) out0.as_mut_ptr(),
        o1 = in(reg) out1.as_mut_ptr(),
        out("q0") _, out("q1") _, out("q2") _, out("q3") _,
        out("q4") _, out("q5") _, out("q6") _, out("q7") _,
        out("q8") _, out("q9") _, out("q10") _, out("q11") _,
        out("q12") _, out("q13") _, out("q14") _, out("q15") _,
        options(nostack),
    );
}

/// Runs `k_blocks` iterations of the `MR=1, NR=8` NEON inner loop (`docs/03` §3.5),
/// reading two adjacent `NR=4` panels simultaneously.
#[inline(never)]
unsafe fn mr1_nr8_blocks_neon(
    a0_ptr: *const i8,
    wp0_ptr: *const i8,
    wp1_ptr: *const i8,
    k_blocks: usize,
    out: &mut [i32; 8],
) {
    debug_assert!(k_blocks > 0);
    asm!(
        "vmov.i32 q8, #0",
        "vmov.i32 q9, #0",
        "vmov.i32 q10, #0",
        "vmov.i32 q11, #0",
        "vmov.i32 q12, #0",
        "vmov.i32 q13, #0",
        "vmov.i32 q14, #0",
        "vmov.i32 q15, #0",
        "2:",
        "pld [{wp0}, #256]",
        "pld [{wp1}, #256]",
        "vld1.8 {{q0}}, [{x0}]!",
        // First NR=4 panel (n = 0..3).
        "vld1.8 {{q1, q2}}, [{wp0}]!",
        "vld1.8 {{q3, q4}}, [{wp0}]!",
        "vmull.s8 q5, d0, d2",
        "vmull.s8 q6, d0, d4",
        "vmull.s8 q7, d0, d6",
        "vmlal.s8 q5, d1, d3",
        "vmlal.s8 q6, d1, d5",
        "vmlal.s8 q7, d1, d7",
        "vpadal.s16 q8, q5",
        "vpadal.s16 q9, q6",
        "vpadal.s16 q10, q7",
        "vmull.s8 q5, d0, d8",
        "vmlal.s8 q5, d1, d9",
        "vpadal.s16 q11, q5",
        // Second NR=4 panel (n = 4..7).
        "vld1.8 {{q1, q2}}, [{wp1}]!",
        "vld1.8 {{q3, q4}}, [{wp1}]!",
        "vmull.s8 q5, d0, d2",
        "vmull.s8 q6, d0, d4",
        "vmull.s8 q7, d0, d6",
        "vmlal.s8 q5, d1, d3",
        "vmlal.s8 q6, d1, d5",
        "vmlal.s8 q7, d1, d7",
        "vpadal.s16 q12, q5",
        "vpadal.s16 q13, q6",
        "vpadal.s16 q14, q7",
        "vmull.s8 q5, d0, d8",
        "vmlal.s8 q5, d1, d9",
        "vpadal.s16 q15, q5",
        "subs {cnt}, {cnt}, #1",
        "bne 2b",
        // Horizontal reduce n=0..3 and n=4..7.
        "vadd.i32 d0, d16, d17",
        "vadd.i32 d1, d18, d19",
        "vadd.i32 d2, d20, d21",
        "vadd.i32 d3, d22, d23",
        "vpadd.i32 d0, d0, d1",
        "vpadd.i32 d1, d2, d3",
        "vst1.32 {{d0, d1}}, [{out_p}]!",
        "vadd.i32 d0, d24, d25",
        "vadd.i32 d1, d26, d27",
        "vadd.i32 d2, d28, d29",
        "vadd.i32 d3, d30, d31",
        "vpadd.i32 d0, d0, d1",
        "vpadd.i32 d1, d2, d3",
        "vst1.32 {{d0, d1}}, [{out_p}]",
        x0 = inout(reg) a0_ptr => _,
        wp0 = inout(reg) wp0_ptr => _,
        wp1 = inout(reg) wp1_ptr => _,
        cnt = inout(reg) k_blocks => _,
        out_p = inout(reg) out.as_mut_ptr() => _,
        out("q0") _, out("q1") _, out("q2") _, out("q3") _,
        out("q4") _, out("q5") _, out("q6") _, out("q7") _,
        out("q8") _, out("q9") _, out("q10") _, out("q11") _,
        out("q12") _, out("q13") _, out("q14") _, out("q15") _,
        options(nostack),
    );
}

/// Runs `k_blocks` iterations of the `MR=1, NR=4` NEON inner loop for a trailing odd panel.
#[inline(never)]
unsafe fn mr1_nr4_blocks_neon(
    a0_ptr: *const i8,
    wp_ptr: *const i8,
    k_blocks: usize,
    out: &mut [i32; 4],
) {
    debug_assert!(k_blocks > 0);
    asm!(
        "vmov.i32 q8, #0",
        "vmov.i32 q9, #0",
        "vmov.i32 q10, #0",
        "vmov.i32 q11, #0",
        "2:",
        "pld [{wp}, #256]",
        "vld1.8 {{q0}}, [{x0}]!",
        "vld1.8 {{q1, q2}}, [{wp}]!",
        "vld1.8 {{q3, q4}}, [{wp}]!",
        "vmull.s8 q5, d0, d2",
        "vmull.s8 q6, d0, d4",
        "vmull.s8 q7, d0, d6",
        "vmlal.s8 q5, d1, d3",
        "vmlal.s8 q6, d1, d5",
        "vmlal.s8 q7, d1, d7",
        "vpadal.s16 q8, q5",
        "vpadal.s16 q9, q6",
        "vpadal.s16 q10, q7",
        "vmull.s8 q5, d0, d8",
        "vmlal.s8 q5, d1, d9",
        "vpadal.s16 q11, q5",
        "subs {cnt}, {cnt}, #1",
        "bne 2b",
        "vadd.i32 d0, d16, d17",
        "vadd.i32 d1, d18, d19",
        "vadd.i32 d2, d20, d21",
        "vadd.i32 d3, d22, d23",
        "vpadd.i32 d0, d0, d1",
        "vpadd.i32 d1, d2, d3",
        "vst1.32 {{d0, d1}}, [{out_p}]",
        x0 = inout(reg) a0_ptr => _,
        wp = inout(reg) wp_ptr => _,
        cnt = inout(reg) k_blocks => _,
        out_p = in(reg) out.as_mut_ptr(),
        out("q0") _, out("q1") _, out("q2") _, out("q3") _,
        out("q4") _, out("q5") _, out("q6") _, out("q7") _,
        out("q8") _, out("q9") _, out("q10") _, out("q11") _,
        options(nostack),
    );
}

#[inline]
unsafe fn microkernel_mr2_nr4_i8(
    a0_ptr: *const i8,
    a1_ptr: *const i8,
    w_panel_ptr: *const i8,
    k: usize,
) -> ([i32; 4], [i32; 4]) {
    let k_full = k / PANEL_K_STEP_I8;
    let k_tail = k % PANEL_K_STEP_I8;
    let mut acc0 = [0i32; 4];
    let mut acc1 = [0i32; 4];
    if k_full > 0 {
        mr2_nr4_blocks_neon(a0_ptr, a1_ptr, w_panel_ptr, k_full, &mut acc0, &mut acc1);
    }
    if k_tail != 0 {
        let mut t0 = [0i8; 16];
        let mut t1 = [0i8; 16];
        load_a_tail_16(a0_ptr.add(k_full * 16), k_tail, &mut t0);
        load_a_tail_16(a1_ptr.add(k_full * 16), k_tail, &mut t1);
        let mut tail0 = [0i32; 4];
        let mut tail1 = [0i32; 4];
        mr2_nr4_blocks_neon(
            t0.as_ptr(),
            t1.as_ptr(),
            w_panel_ptr.add(k_full * 64),
            1,
            &mut tail0,
            &mut tail1,
        );
        for j in 0..4 {
            acc0[j] += tail0[j];
            acc1[j] += tail1[j];
        }
    }
    (acc0, acc1)
}

#[inline]
unsafe fn microkernel_mr1_nr8_i8(
    a0_ptr: *const i8,
    wp0_ptr: *const i8,
    wp1_ptr: *const i8,
    k: usize,
) -> [i32; 8] {
    let k_full = k / PANEL_K_STEP_I8;
    let k_tail = k % PANEL_K_STEP_I8;
    let mut acc = [0i32; 8];
    if k_full > 0 {
        mr1_nr8_blocks_neon(a0_ptr, wp0_ptr, wp1_ptr, k_full, &mut acc);
    }
    if k_tail != 0 {
        let mut t0 = [0i8; 16];
        load_a_tail_16(a0_ptr.add(k_full * 16), k_tail, &mut t0);
        let mut tail = [0i32; 8];
        mr1_nr8_blocks_neon(
            t0.as_ptr(),
            wp0_ptr.add(k_full * 64),
            wp1_ptr.add(k_full * 64),
            1,
            &mut tail,
        );
        for j in 0..8 {
            acc[j] += tail[j];
        }
    }
    acc
}

#[inline]
unsafe fn microkernel_mr1_nr4_i8(a0_ptr: *const i8, wp_ptr: *const i8, k: usize) -> [i32; 4] {
    let k_full = k / PANEL_K_STEP_I8;
    let k_tail = k % PANEL_K_STEP_I8;
    let mut acc = [0i32; 4];
    if k_full > 0 {
        mr1_nr4_blocks_neon(a0_ptr, wp_ptr, k_full, &mut acc);
    }
    if k_tail != 0 {
        let mut t0 = [0i8; 16];
        load_a_tail_16(a0_ptr.add(k_full * 16), k_tail, &mut t0);
        let mut tail = [0i32; 4];
        mr1_nr4_blocks_neon(t0.as_ptr(), wp_ptr.add(k_full * 64), 1, &mut tail);
        for j in 0..4 {
            acc[j] += tail[j];
        }
    }
    acc
}

/// Computes raw `i32` dot products using ARMv7 NEON `MR=2, NR=4` / `MR=1, NR=8` microkernels.
///
/// # Precondition
/// Every element of `q_a` must satisfy `q_a[i] in [-127, 127]` (`!= i8::MIN`) so the 2-accumulate
/// `i16` widening loop cannot overflow (`2 * 127 * 128 = 32,512 < 32,767`).
pub fn neon_gemm_i32_nr4_k16(
    m: usize,
    n: usize,
    k: usize,
    q_a: &[i8],
    w_packed: &[i8],
    acc_out: &mut [i32],
) {
    let k_blocks = k.div_ceil(PANEL_K_STEP_I8);
    let n_panels = n.div_ceil(PANEL_NR);
    let panel_stride = k_blocks * PANEL_NR * PANEL_K_STEP_I8;
    assert_eq!(q_a.len(), m * k);
    assert!(w_packed.len() >= n_panels * panel_stride);
    assert_eq!(acc_out.len(), m * n);
    debug_assert!(q_a.iter().all(|&v| v != i8::MIN));

    let mut row = 0usize;
    while row + 1 < m {
        let a0_ptr = q_a[row * k..].as_ptr();
        let a1_ptr = q_a[(row + 1) * k..].as_ptr();
        for np in 0..n_panels {
            let n_base = np * PANEL_NR;
            let valid_n = (n - n_base).min(PANEL_NR);
            let wp = w_packed[np * panel_stride..].as_ptr();
            let (acc0, acc1) = unsafe { microkernel_mr2_nr4_i8(a0_ptr, a1_ptr, wp, k) };
            acc_out[row * n + n_base..row * n + n_base + valid_n]
                .copy_from_slice(&acc0[..valid_n]);
            acc_out[(row + 1) * n + n_base..(row + 1) * n + n_base + valid_n]
                .copy_from_slice(&acc1[..valid_n]);
        }
        row += 2;
    }

    if row < m {
        let a0_ptr = q_a[row * k..].as_ptr();
        let mut np = 0usize;
        while np + 1 < n_panels {
            let n_base = np * PANEL_NR;
            let valid_n = (n - n_base).min(8);
            let wp0 = w_packed[np * panel_stride..].as_ptr();
            let wp1 = w_packed[(np + 1) * panel_stride..].as_ptr();
            let acc = unsafe { microkernel_mr1_nr8_i8(a0_ptr, wp0, wp1, k) };
            acc_out[row * n + n_base..row * n + n_base + valid_n]
                .copy_from_slice(&acc[..valid_n]);
            np += 2;
        }
        if np < n_panels {
            let n_base = np * PANEL_NR;
            let valid_n = (n - n_base).min(PANEL_NR);
            let wp = w_packed[np * panel_stride..].as_ptr();
            let acc = unsafe { microkernel_mr1_nr4_i8(a0_ptr, wp, k) };
            acc_out[row * n + n_base..row * n + n_base + valid_n]
                .copy_from_slice(&acc[..valid_n]);
        }
    }
}

#[inline(always)]
unsafe fn load_a_tail_8_i16(src: *const i16, valid_k: usize, buf: &mut [i16; 8]) {
    *buf = [0i16; 8];
    core::ptr::copy_nonoverlapping(src, buf.as_mut_ptr(), valid_k);
}

/// Runs `k_blocks` iterations of the `i16` `MR=2, NR=4` NEON inner loop (`K_STEP = 8`, `64 B`/block).
///
/// Uses `vmull.s16` / `vmlal.s16` accumulating directly into `i32x4` lanes (`q8..q15`) with zero spills.
#[inline(never)]
unsafe fn mr2_nr4_i16_blocks_neon(
    a0_ptr: *const i16,
    a1_ptr: *const i16,
    w_panel_ptr: *const i16,
    k_blocks: usize,
    out0: &mut [i32; 4],
    out1: &mut [i32; 4],
) {
    debug_assert!(k_blocks > 0);
    asm!(
        "vmov.i32 q8, #0",
        "vmov.i32 q9, #0",
        "vmov.i32 q10, #0",
        "vmov.i32 q11, #0",
        "vmov.i32 q12, #0",
        "vmov.i32 q13, #0",
        "vmov.i32 q14, #0",
        "vmov.i32 q15, #0",
        "2:",
        "pld [{wp}, #256]",
        "vld1.16 {{q0}}, [{x0}]!",
        "vld1.16 {{q1}}, [{x1}]!",
        "vld1.16 {{q2, q3}}, [{wp}]!",
        "vld1.16 {{q4, q5}}, [{wp}]!",
        "vmlal.s16 q8, d0, d4",
        "vmlal.s16 q12, d2, d4",
        "vmlal.s16 q9, d0, d6",
        "vmlal.s16 q13, d2, d6",
        "vmlal.s16 q10, d0, d8",
        "vmlal.s16 q14, d2, d8",
        "vmlal.s16 q11, d0, d10",
        "vmlal.s16 q15, d2, d10",
        "vmlal.s16 q8, d1, d5",
        "vmlal.s16 q12, d3, d5",
        "vmlal.s16 q9, d1, d7",
        "vmlal.s16 q13, d3, d7",
        "vmlal.s16 q10, d1, d9",
        "vmlal.s16 q14, d3, d9",
        "vmlal.s16 q11, d1, d11",
        "vmlal.s16 q15, d3, d11",
        "subs {cnt}, {cnt}, #1",
        "bne 2b",
        // Horizontal reduce row m=0 (`q8..q11` -> 4 × i32).
        "vadd.i32 d0, d16, d17",
        "vadd.i32 d1, d18, d19",
        "vadd.i32 d2, d20, d21",
        "vadd.i32 d3, d22, d23",
        "vpadd.i32 d0, d0, d1",
        "vpadd.i32 d1, d2, d3",
        "vst1.32 {{d0, d1}}, [{o0}]",
        // Horizontal reduce row m=1 (`q12..q15` -> 4 × i32).
        "vadd.i32 d0, d24, d25",
        "vadd.i32 d1, d26, d27",
        "vadd.i32 d2, d28, d29",
        "vadd.i32 d3, d30, d31",
        "vpadd.i32 d0, d0, d1",
        "vpadd.i32 d1, d2, d3",
        "vst1.32 {{d0, d1}}, [{o1}]",
        x0 = inout(reg) a0_ptr => _,
        x1 = inout(reg) a1_ptr => _,
        wp = inout(reg) w_panel_ptr => _,
        cnt = inout(reg) k_blocks => _,
        o0 = in(reg) out0.as_mut_ptr(),
        o1 = in(reg) out1.as_mut_ptr(),
        out("q0") _, out("q1") _, out("q2") _, out("q3") _,
        out("q4") _, out("q5") _,
        out("q8") _, out("q9") _, out("q10") _, out("q11") _,
        out("q12") _, out("q13") _, out("q14") _, out("q15") _,
        options(nostack),
    );
}

/// Runs `k_blocks` iterations of the `i16` `MR=1, NR=8` NEON inner loop (`K_STEP = 8`).
#[inline(never)]
unsafe fn mr1_nr8_i16_blocks_neon(
    a0_ptr: *const i16,
    wp0_ptr: *const i16,
    wp1_ptr: *const i16,
    k_blocks: usize,
    out: &mut [i32; 8],
) {
    debug_assert!(k_blocks > 0);
    asm!(
        "vmov.i32 q8, #0",
        "vmov.i32 q9, #0",
        "vmov.i32 q10, #0",
        "vmov.i32 q11, #0",
        "vmov.i32 q12, #0",
        "vmov.i32 q13, #0",
        "vmov.i32 q14, #0",
        "vmov.i32 q15, #0",
        "2:",
        "pld [{wp0}, #256]",
        "pld [{wp1}, #256]",
        "vld1.16 {{q0}}, [{x0}]!",
        // First NR=4 panel (n = 0..3).
        "vld1.16 {{q1, q2}}, [{wp0}]!",
        "vld1.16 {{q3, q4}}, [{wp0}]!",
        "vmlal.s16 q8, d0, d2",
        "vmlal.s16 q9, d0, d4",
        "vmlal.s16 q10, d0, d6",
        "vmlal.s16 q11, d0, d8",
        "vmlal.s16 q8, d1, d3",
        "vmlal.s16 q9, d1, d5",
        "vmlal.s16 q10, d1, d7",
        "vmlal.s16 q11, d1, d9",
        // Second NR=4 panel (n = 4..7).
        "vld1.16 {{q1, q2}}, [{wp1}]!",
        "vld1.16 {{q3, q4}}, [{wp1}]!",
        "vmlal.s16 q12, d0, d2",
        "vmlal.s16 q13, d0, d4",
        "vmlal.s16 q14, d0, d6",
        "vmlal.s16 q15, d0, d8",
        "vmlal.s16 q12, d1, d3",
        "vmlal.s16 q13, d1, d5",
        "vmlal.s16 q14, d1, d7",
        "vmlal.s16 q15, d1, d9",
        "subs {cnt}, {cnt}, #1",
        "bne 2b",
        // Horizontal reduce n=0..3 and n=4..7.
        "vadd.i32 d0, d16, d17",
        "vadd.i32 d1, d18, d19",
        "vadd.i32 d2, d20, d21",
        "vadd.i32 d3, d22, d23",
        "vpadd.i32 d0, d0, d1",
        "vpadd.i32 d1, d2, d3",
        "vst1.32 {{d0, d1}}, [{out_p}]!",
        "vadd.i32 d0, d24, d25",
        "vadd.i32 d1, d26, d27",
        "vadd.i32 d2, d28, d29",
        "vadd.i32 d3, d30, d31",
        "vpadd.i32 d0, d0, d1",
        "vpadd.i32 d1, d2, d3",
        "vst1.32 {{d0, d1}}, [{out_p}]",
        x0 = inout(reg) a0_ptr => _,
        wp0 = inout(reg) wp0_ptr => _,
        wp1 = inout(reg) wp1_ptr => _,
        cnt = inout(reg) k_blocks => _,
        out_p = inout(reg) out.as_mut_ptr() => _,
        out("q0") _, out("q1") _, out("q2") _, out("q3") _, out("q4") _,
        out("q8") _, out("q9") _, out("q10") _, out("q11") _,
        out("q12") _, out("q13") _, out("q14") _, out("q15") _,
        options(nostack),
    );
}

/// Runs `k_blocks` iterations of the `i16` `MR=1, NR=4` NEON inner loop (`K_STEP = 8`).
#[inline(never)]
unsafe fn mr1_nr4_i16_blocks_neon(
    a0_ptr: *const i16,
    wp_ptr: *const i16,
    k_blocks: usize,
    out: &mut [i32; 4],
) {
    debug_assert!(k_blocks > 0);
    asm!(
        "vmov.i32 q8, #0",
        "vmov.i32 q9, #0",
        "vmov.i32 q10, #0",
        "vmov.i32 q11, #0",
        "2:",
        "pld [{wp}, #256]",
        "vld1.16 {{q0}}, [{x0}]!",
        "vld1.16 {{q1, q2}}, [{wp}]!",
        "vld1.16 {{q3, q4}}, [{wp}]!",
        "vmlal.s16 q8, d0, d2",
        "vmlal.s16 q9, d0, d4",
        "vmlal.s16 q10, d0, d6",
        "vmlal.s16 q11, d0, d8",
        "vmlal.s16 q8, d1, d3",
        "vmlal.s16 q9, d1, d5",
        "vmlal.s16 q10, d1, d7",
        "vmlal.s16 q11, d1, d9",
        "subs {cnt}, {cnt}, #1",
        "bne 2b",
        "vadd.i32 d0, d16, d17",
        "vadd.i32 d1, d18, d19",
        "vadd.i32 d2, d20, d21",
        "vadd.i32 d3, d22, d23",
        "vpadd.i32 d0, d0, d1",
        "vpadd.i32 d1, d2, d3",
        "vst1.32 {{d0, d1}}, [{out_p}]",
        x0 = inout(reg) a0_ptr => _,
        wp = inout(reg) wp_ptr => _,
        cnt = inout(reg) k_blocks => _,
        out_p = in(reg) out.as_mut_ptr(),
        out("q0") _, out("q1") _, out("q2") _, out("q3") _, out("q4") _,
        out("q8") _, out("q9") _, out("q10") _, out("q11") _,
        options(nostack),
    );
}

#[inline]
unsafe fn microkernel_mr2_nr4_i16(
    a0_ptr: *const i16,
    a1_ptr: *const i16,
    w_panel_ptr: *const i16,
    k: usize,
) -> ([i32; 4], [i32; 4]) {
    let k_full = k / PANEL_K_STEP_I16;
    let k_tail = k % PANEL_K_STEP_I16;
    let mut acc0 = [0i32; 4];
    let mut acc1 = [0i32; 4];
    let mut kb = 0usize;
    while kb < k_full {
        let chunk = (k_full - kb).min(KC_I16_BLOCKS);
        let mut tile0 = [0i32; 4];
        let mut tile1 = [0i32; 4];
        mr2_nr4_i16_blocks_neon(
            a0_ptr.add(kb * PANEL_K_STEP_I16),
            a1_ptr.add(kb * PANEL_K_STEP_I16),
            w_panel_ptr.add(kb * 32),
            chunk,
            &mut tile0,
            &mut tile1,
        );
        for j in 0..4 {
            acc0[j] += tile0[j];
            acc1[j] += tile1[j];
        }
        kb += chunk;
    }
    if k_tail != 0 {
        let mut t0 = [0i16; 8];
        let mut t1 = [0i16; 8];
        load_a_tail_8_i16(a0_ptr.add(k_full * PANEL_K_STEP_I16), k_tail, &mut t0);
        load_a_tail_8_i16(a1_ptr.add(k_full * PANEL_K_STEP_I16), k_tail, &mut t1);
        let mut tail0 = [0i32; 4];
        let mut tail1 = [0i32; 4];
        mr2_nr4_i16_blocks_neon(
            t0.as_ptr(),
            t1.as_ptr(),
            w_panel_ptr.add(k_full * 32),
            1,
            &mut tail0,
            &mut tail1,
        );
        for j in 0..4 {
            acc0[j] += tail0[j];
            acc1[j] += tail1[j];
        }
    }
    (acc0, acc1)
}

#[inline]
unsafe fn microkernel_mr1_nr8_i16(
    a0_ptr: *const i16,
    wp0_ptr: *const i16,
    wp1_ptr: *const i16,
    k: usize,
) -> [i32; 8] {
    let k_full = k / PANEL_K_STEP_I16;
    let k_tail = k % PANEL_K_STEP_I16;
    let mut acc = [0i32; 8];
    let mut kb = 0usize;
    while kb < k_full {
        let chunk = (k_full - kb).min(KC_I16_BLOCKS);
        let mut tile = [0i32; 8];
        mr1_nr8_i16_blocks_neon(
            a0_ptr.add(kb * PANEL_K_STEP_I16),
            wp0_ptr.add(kb * 32),
            wp1_ptr.add(kb * 32),
            chunk,
            &mut tile,
        );
        for j in 0..8 {
            acc[j] += tile[j];
        }
        kb += chunk;
    }
    if k_tail != 0 {
        let mut t0 = [0i16; 8];
        load_a_tail_8_i16(a0_ptr.add(k_full * PANEL_K_STEP_I16), k_tail, &mut t0);
        let mut tail = [0i32; 8];
        mr1_nr8_i16_blocks_neon(
            t0.as_ptr(),
            wp0_ptr.add(k_full * 32),
            wp1_ptr.add(k_full * 32),
            1,
            &mut tail,
        );
        for j in 0..8 {
            acc[j] += tail[j];
        }
    }
    acc
}

#[inline]
unsafe fn microkernel_mr1_nr4_i16(a0_ptr: *const i16, wp_ptr: *const i16, k: usize) -> [i32; 4] {
    let k_full = k / PANEL_K_STEP_I16;
    let k_tail = k % PANEL_K_STEP_I16;
    let mut acc = [0i32; 4];
    let mut kb = 0usize;
    while kb < k_full {
        let chunk = (k_full - kb).min(KC_I16_BLOCKS);
        let mut tile = [0i32; 4];
        mr1_nr4_i16_blocks_neon(
            a0_ptr.add(kb * PANEL_K_STEP_I16),
            wp_ptr.add(kb * 32),
            chunk,
            &mut tile,
        );
        for j in 0..4 {
            acc[j] += tile[j];
        }
        kb += chunk;
    }
    if k_tail != 0 {
        let mut t0 = [0i16; 8];
        load_a_tail_8_i16(a0_ptr.add(k_full * PANEL_K_STEP_I16), k_tail, &mut t0);
        let mut tail = [0i32; 4];
        mr1_nr4_i16_blocks_neon(t0.as_ptr(), wp_ptr.add(k_full * 32), 1, &mut tail);
        for j in 0..4 {
            acc[j] += tail[j];
        }
    }
    acc
}

/// Computes raw `i32` dot products using ARMv7 NEON `i16` `MR=2, NR=4` / `MR=1, NR=8` microkernels
/// with `KC=64` tile flushes.
///
/// # Precondition
/// The quantized activation and weight bounds must satisfy
/// `(max_abs_qa as u64) * (max_abs_w as u64) * (k as u64) <= i32::MAX as u64` so neither the
/// `KC=64` tile accumulators nor the final `i32` dot products can overflow (guaranteed by CPUNK
/// `max_q_span = floor(46340 / sqrt(K)) - 1` paired with pack-time `i16` weight range checks,
/// e.g. `|w| <= 16383` with `|q_a| <= 1220` or `standalone_computer`'s per-layer `K` scaling).
pub fn neon_gemm_i16_i32_nr4_k8(
    m: usize,
    n: usize,
    k: usize,
    q_a: &[i16],
    w_packed: &[i16],
    acc_out: &mut [i32],
) {
    let k_blocks = k.div_ceil(PANEL_K_STEP_I16);
    let n_panels = n.div_ceil(PANEL_NR);
    let panel_stride = k_blocks * PANEL_NR * PANEL_K_STEP_I16;
    assert_eq!(q_a.len(), m * k);
    assert!(w_packed.len() >= n_panels * panel_stride);
    assert_eq!(acc_out.len(), m * n);
    debug_assert!({
        let max_abs_qa = q_a
            .iter()
            .map(|&v| (v as i32).unsigned_abs() as u64)
            .max()
            .unwrap_or(0);
        let max_abs_w = w_packed[..n_panels * panel_stride]
            .iter()
            .map(|&v| (v as i32).unsigned_abs() as u64)
            .max()
            .unwrap_or(0);
        max_abs_qa
            .checked_mul(max_abs_w)
            .and_then(|v| v.checked_mul(k as u64))
            .is_some_and(|v| v <= i32::MAX as u64)
    });

    let mut row = 0usize;
    while row + 1 < m {
        let a0_ptr = q_a[row * k..].as_ptr();
        let a1_ptr = q_a[(row + 1) * k..].as_ptr();
        for np in 0..n_panels {
            let n_base = np * PANEL_NR;
            let valid_n = (n - n_base).min(PANEL_NR);
            let wp = w_packed[np * panel_stride..].as_ptr();
            let (acc0, acc1) = unsafe { microkernel_mr2_nr4_i16(a0_ptr, a1_ptr, wp, k) };
            acc_out[row * n + n_base..row * n + n_base + valid_n]
                .copy_from_slice(&acc0[..valid_n]);
            acc_out[(row + 1) * n + n_base..(row + 1) * n + n_base + valid_n]
                .copy_from_slice(&acc1[..valid_n]);
        }
        row += 2;
    }

    if row < m {
        let a0_ptr = q_a[row * k..].as_ptr();
        let mut np = 0usize;
        while np + 1 < n_panels {
            let n_base = np * PANEL_NR;
            let valid_n = (n - n_base).min(8);
            let wp0 = w_packed[np * panel_stride..].as_ptr();
            let wp1 = w_packed[(np + 1) * panel_stride..].as_ptr();
            let acc = unsafe { microkernel_mr1_nr8_i16(a0_ptr, wp0, wp1, k) };
            acc_out[row * n + n_base..row * n + n_base + valid_n]
                .copy_from_slice(&acc[..valid_n]);
            np += 2;
        }
        if np < n_panels {
            let n_base = np * PANEL_NR;
            let valid_n = (n - n_base).min(PANEL_NR);
            let wp = w_packed[np * panel_stride..].as_ptr();
            let acc = unsafe { microkernel_mr1_nr4_i16(a0_ptr, wp, k) };
            acc_out[row * n + n_base..row * n + n_base + valid_n]
                .copy_from_slice(&acc[..valid_n]);
        }
    }
}

/// NEON-vectorized `min` / `max` reduction over `count_4 * 4` floats (`0x01a4dc84`).
#[inline]
unsafe fn minmax_f32_neon(ptr: *const f32, count_4: usize) -> (f32, f32) {
    debug_assert!(count_4 > 0);
    let init_min = [f32::MAX; 4];
    let init_max = [-f32::MAX; 4];
    let out_min: f32;
    let out_max: f32;
    asm!(
        "vld1.32 {{q0}}, [{pmin}]",
        "vld1.32 {{q1}}, [{pmax}]",
        "2:",
        "vld1.32 {{q2}}, [{p}]!",
        "vmin.f32 q0, q0, q2",
        "vmax.f32 q1, q1, q2",
        "subs {cnt}, {cnt}, #1",
        "bne 2b",
        "vmin.f32 d0, d0, d1",
        "vpmin.f32 d0, d0, d0",
        "vmax.f32 d2, d2, d3",
        "vpmax.f32 d2, d2, d2",
        "vmov.32 {omin}, d0[0]",
        "vmov.32 {omax}, d2[0]",
        p = inout(reg) ptr => _,
        cnt = inout(reg) count_4 => _,
        pmin = in(reg) init_min.as_ptr(),
        pmax = in(reg) init_max.as_ptr(),
        omin = out(reg) out_min,
        omax = out(reg) out_max,
        out("q0") _, out("q1") _, out("q2") _,
        options(nostack),
    );
    (out_min, out_max)
}

/// NEON magic-rounding quantization loop matching `libpryon.so` (`0x01a4d458`).
#[inline]
unsafe fn quantize_cpunk_8x_neon(
    src: *const f32,
    dst: *mut i8,
    count_8: usize,
    inv_s: f32,
    zp_bias: i32,
) -> i32 {
    debug_assert!(count_8 > 0);
    let params_f32 = [inv_s, RNE_MAGIC_F32];
    let params_i32 = [zp_bias, 0i32, 127i32, 0i32];
    let sum_a: i32;
    asm!(
        "vld1.32 {{d2}}, [{pf}]",
        "vld1.32 {{q2}}, [{pi}]",
        "vdup.32 q3, d2[0]",          // inv_s
        "vdup.32 q4, d2[1]",          // 12582912.0f
        "vdup.32 q5, d4[0]",          // zp - 0x4b400000
        "vdup.32 q6, d4[1]",          // 0
        "vdup.32 q7, d5[0]",          // 127
        "vmov.i32 q8, #0",            // sum_a vector accumulator
        "2:",
        "vld1.32 {{q0, q1}}, [{src}]!",
        "vmul.f32 q0, q0, q3",
        "vmul.f32 q1, q1, q3",
        "vadd.f32 q0, q0, q4",
        "vadd.f32 q1, q1, q4",
        "vadd.i32 q0, q0, q5",
        "vadd.i32 q1, q1, q5",
        "vmax.s32 q0, q0, q6",
        "vmax.s32 q1, q1, q6",
        "vmin.s32 q0, q0, q7",
        "vmin.s32 q1, q1, q7",
        "vadd.i32 q8, q8, q0",
        "vadd.i32 q8, q8, q1",
        "vqmovn.s32 d0, q0",
        "vqmovn.s32 d1, q1",
        "vqmovn.s16 d0, q0",
        "vst1.8 {{d0}}, [{dst}]!",
        "subs {cnt}, {cnt}, #1",
        "bne 2b",
        "vadd.i32 d0, d16, d17",
        "vpadd.i32 d0, d0, d0",
        "vmov.32 {sum}, d0[0]",
        src = inout(reg) src => _,
        dst = inout(reg) dst => _,
        cnt = inout(reg) count_8 => _,
        pf = in(reg) params_f32.as_ptr(),
        pi = in(reg) params_i32.as_ptr(),
        sum = out(reg) sum_a,
        out("q0") _, out("q1") _, out("q2") _, out("q3") _,
        out("q4") _, out("q5") _, out("q6") _, out("q7") _,
        out("q8") _,
        options(nostack),
    );
    sum_a
}

/// NEON magic-rounding `i16` quantization loop matching `libpryon.so` (`0x01a4d878`).
#[inline]
unsafe fn quantize_cpunk_i16_8x_neon(
    src: *const f32,
    dst: *mut i16,
    count_8: usize,
    inv_s: f32,
    zp_bias: i32,
) -> i32 {
    debug_assert!(count_8 > 0);
    let params_f32 = [inv_s, RNE_MAGIC_F32];
    let params_i32 = [zp_bias, -32768i32, 32767i32, 0i32];
    let sum_a: i32;
    asm!(
        "vld1.32 {{d2}}, [{pf}]",
        "vld1.32 {{q2}}, [{pi}]",
        "vdup.32 q3, d2[0]",          // inv_s
        "vdup.32 q4, d2[1]",          // 12582912.0f
        "vdup.32 q5, d4[0]",          // zp - 0x4b400000
        "vdup.32 q6, d4[1]",          // -32768
        "vdup.32 q7, d5[0]",          // 32767
        "vmov.i32 q8, #0",            // sum_a vector accumulator
        "2:",
        "vld1.32 {{q0, q1}}, [{src}]!",
        "vmul.f32 q0, q0, q3",
        "vmul.f32 q1, q1, q3",
        "vadd.f32 q0, q0, q4",
        "vadd.f32 q1, q1, q4",
        "vadd.i32 q0, q0, q5",
        "vadd.i32 q1, q1, q5",
        "vmax.s32 q0, q0, q6",
        "vmax.s32 q1, q1, q6",
        "vmin.s32 q0, q0, q7",
        "vmin.s32 q1, q1, q7",
        "vadd.i32 q8, q8, q0",
        "vadd.i32 q8, q8, q1",
        "vqmovn.s32 d0, q0",
        "vqmovn.s32 d1, q1",
        "vst1.16 {{d0, d1}}, [{dst}]!",
        "subs {cnt}, {cnt}, #1",
        "bne 2b",
        "vadd.i32 d0, d16, d17",
        "vpadd.i32 d0, d0, d0",
        "vmov.32 {sum}, d0[0]",
        src = inout(reg) src => _,
        dst = inout(reg) dst => _,
        cnt = inout(reg) count_8 => _,
        pf = in(reg) params_f32.as_ptr(),
        pi = in(reg) params_i32.as_ptr(),
        sum = out(reg) sum_a,
        out("q0") _, out("q1") _, out("q2") _, out("q3") _,
        out("q4") _, out("q5") _, out("q6") _, out("q7") _,
        out("q8") _,
        options(nostack),
    );
    sum_a
}

/// NEON `vmla.f32` accumulation of one 4-channel stripe (`dst[0..4] += src[0..4] * ker[0..4]`).
#[inline(always)]
unsafe fn dwconv_tap_4x_neon(src: *const f32, ker: *const f32, dst: *mut f32, init: bool) {
    if init {
        asm!(
            "vld1.32 {{q0}}, [{s}]",
            "vld1.32 {{q1}}, [{k}]",
            "vmul.f32 q2, q0, q1",
            "vst1.32 {{q2}}, [{d}]",
            s = in(reg) src,
            k = in(reg) ker,
            d = in(reg) dst,
            out("q0") _, out("q1") _, out("q2") _,
            options(nostack, preserves_flags),
        );
    } else {
        asm!(
            "vld1.32 {{q2}}, [{d}]",
            "vld1.32 {{q0}}, [{s}]",
            "vld1.32 {{q1}}, [{k}]",
            "vmla.f32 q2, q0, q1",
            "vst1.32 {{q2}}, [{d}]",
            s = in(reg) src,
            k = in(reg) ker,
            d = in(reg) dst,
            out("q0") _, out("q1") _, out("q2") _,
            options(nostack, preserves_flags),
        );
    }
}

impl EneBackend for Armv7NeonA53Backend {
    fn name(&self) -> &'static str {
        "armv7-neon-a53"
    }

    fn quantize_cpunk_u8_0_127(&self, x: &[f32], q_out: &mut [i8]) -> CpunkQuantParams {
        assert_eq!(x.len(), q_out.len());
        let len = x.len();
        if len == 0 {
            return CpunkQuantParams {
                scale: 1.0,
                zp: 0,
                sum_a: 0,
            };
        }

        let (mut xmin, mut xmax) = (f32::MAX, -f32::MAX);
        let mut i = 0usize;
        if len >= 4 {
            let count_4 = len / 4;
            let (v_min, v_max) = unsafe { minmax_f32_neon(x.as_ptr(), count_4) };
            xmin = v_min;
            xmax = v_max;
            i = count_4 * 4;
        }
        while i < len {
            let v = x[i];
            xmin = xmin.min(v);
            xmax = xmax.max(v);
            i += 1;
        }

        let (scale, zp) = compute_cpunk_params(xmin, xmax, len);
        let inv_s = 1.0_f32 / scale;

        let magic_safe = xmin.is_finite()
            && xmax.is_finite()
            && inv_s.is_finite()
            && inv_s.abs() <= 1e35
            && (xmin * inv_s).abs() <= 2_000_000.0
            && (xmax * inv_s).abs() <= 2_000_000.0
            && zp.unsigned_abs() <= 2_000_000;

        let mut sum_a: i32 = 0;
        let mut idx = 0usize;
        if magic_safe && len >= 8 {
            let count_8 = len / 8;
            let zp_bias = zp.wrapping_sub(RNE_MAGIC_BITS);
            sum_a = unsafe {
                quantize_cpunk_8x_neon(x.as_ptr(), q_out.as_mut_ptr(), count_8, inv_s, zp_bias)
            };
            idx = count_8 * 8;
        }
        while idx < len {
            let qi = quantize_cpunk_scalar_elem(x[idx], inv_s, zp);
            q_out[idx] = qi as i8;
            sum_a += qi;
            idx += 1;
        }

        CpunkQuantParams { scale, zp, sum_a }
    }

    fn quantize_cpunk_i16(&self, x: &[f32], q_out: &mut [i16]) -> CpunkQuantParams {
        assert_eq!(x.len(), q_out.len());
        let len = x.len();
        if len == 0 {
            return CpunkQuantParams {
                scale: 1.0,
                zp: 0,
                sum_a: 0,
            };
        }

        let (mut xmin, mut xmax) = (f32::MAX, -f32::MAX);
        let mut i = 0usize;
        if len >= 4 {
            let count_4 = len / 4;
            let (v_min, v_max) = unsafe { minmax_f32_neon(x.as_ptr(), count_4) };
            xmin = v_min;
            xmax = v_max;
            i = count_4 * 4;
        }
        while i < len {
            let v = x[i];
            xmin = xmin.min(v);
            xmax = xmax.max(v);
            i += 1;
        }

        let (scale, zp) = compute_cpunk_params_i16(xmin, xmax, len);
        let inv_s = 1.0_f32 / scale;

        let magic_safe = xmin.is_finite()
            && xmax.is_finite()
            && inv_s.is_finite()
            && inv_s.abs() <= 1e35
            && (xmin * inv_s).abs() <= 2_000_000.0
            && (xmax * inv_s).abs() <= 2_000_000.0
            && zp.unsigned_abs() <= 2_000_000;

        let mut sum_a: i32 = 0;
        let mut idx = 0usize;
        if magic_safe && len >= 8 {
            let count_8 = len / 8;
            let zp_bias = zp.wrapping_sub(RNE_MAGIC_BITS);
            sum_a = unsafe {
                quantize_cpunk_i16_8x_neon(x.as_ptr(), q_out.as_mut_ptr(), count_8, inv_s, zp_bias)
            };
            idx = count_8 * 8;
        }
        while idx < len {
            let qi = quantize_cpunk_i16_scalar_elem(x[idx], inv_s, zp);
            q_out[idx] = qi as i16;
            sum_a += qi;
            idx += 1;
        }

        CpunkQuantParams { scale, zp, sum_a }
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
        let mut row = 0usize;
        while row + 1 < m {
            let ap0 = a_params[row];
            let ap1 = a_params[row + 1];
            let zp0_f = ap0.zp as f32;
            let zp1_f = ap1.zp as f32;
            let diff0_f = (ap0.sum_a as f32) - zp0_f * k_f;
            let diff1_f = (ap1.sum_a as f32) - zp1_f * k_f;
            let row0_off = row * n;
            let row1_off = (row + 1) * n;
            let a0_ptr = q_a[row * k..].as_ptr();
            let a1_ptr = q_a[(row + 1) * k..].as_ptr();

            for np in 0..n_panels {
                let n_base = np * PANEL_NR;
                let valid_n = (n - n_base).min(PANEL_NR);
                let wp = w_packed[np * panel_stride..].as_ptr();
                let (acc0, acc1) = unsafe { microkernel_mr2_nr4_i8(a0_ptr, a1_ptr, wp, k) };
                for n_sub in 0..valid_n {
                    let col = n_base + n_sub;
                    cpunk_epilogue(
                        acc0[n_sub],
                        row0_off,
                        col,
                        ap0.scale,
                        zp0_f,
                        diff0_f,
                        w_s,
                        w_zp,
                        w_sums,
                        bias,
                        residual,
                        relu,
                        out,
                    );
                    cpunk_epilogue(
                        acc1[n_sub],
                        row1_off,
                        col,
                        ap1.scale,
                        zp1_f,
                        diff1_f,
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
            row += 2;
        }

        if row < m {
            let ap = a_params[row];
            let zp_f = ap.zp as f32;
            let diff_f = (ap.sum_a as f32) - zp_f * k_f;
            let row_off = row * n;
            let a0_ptr = q_a[row * k..].as_ptr();

            let mut np = 0usize;
            while np + 1 < n_panels {
                let n_base = np * PANEL_NR;
                let valid_n = (n - n_base).min(8);
                let wp0 = w_packed[np * panel_stride..].as_ptr();
                let wp1 = w_packed[(np + 1) * panel_stride..].as_ptr();
                let acc = unsafe { microkernel_mr1_nr8_i8(a0_ptr, wp0, wp1, k) };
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
                np += 2;
            }
            if np < n_panels {
                let n_base = np * PANEL_NR;
                let valid_n = (n - n_base).min(PANEL_NR);
                let wp = w_packed[np * panel_stride..].as_ptr();
                let acc = unsafe { microkernel_mr1_nr4_i8(a0_ptr, wp, k) };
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
        let mut row = 0usize;
        while row + 1 < m {
            let ap0 = a_params[row];
            let ap1 = a_params[row + 1];
            let zp0_f = ap0.zp as f32;
            let zp1_f = ap1.zp as f32;
            let diff0_f = (ap0.sum_a as f32) - zp0_f * k_f;
            let diff1_f = (ap1.sum_a as f32) - zp1_f * k_f;
            let row0_off = row * n;
            let row1_off = (row + 1) * n;
            let a0_ptr = q_a[row * k..].as_ptr();
            let a1_ptr = q_a[(row + 1) * k..].as_ptr();

            for np in 0..n_panels {
                let n_base = np * PANEL_NR;
                let valid_n = (n - n_base).min(PANEL_NR);
                let wp = w_packed[np * panel_stride..].as_ptr();
                let (acc0, acc1) = unsafe { microkernel_mr2_nr4_i16(a0_ptr, a1_ptr, wp, k) };
                for n_sub in 0..valid_n {
                    let col = n_base + n_sub;
                    cpunk_epilogue(
                        acc0[n_sub],
                        row0_off,
                        col,
                        ap0.scale,
                        zp0_f,
                        diff0_f,
                        w_s,
                        w_zp,
                        w_sums,
                        bias,
                        residual,
                        relu,
                        out,
                    );
                    cpunk_epilogue(
                        acc1[n_sub],
                        row1_off,
                        col,
                        ap1.scale,
                        zp1_f,
                        diff1_f,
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
            row += 2;
        }

        if row < m {
            let ap = a_params[row];
            let zp_f = ap.zp as f32;
            let diff_f = (ap.sum_a as f32) - zp_f * k_f;
            let row_off = row * n;
            let a0_ptr = q_a[row * k..].as_ptr();

            let mut np = 0usize;
            while np + 1 < n_panels {
                let n_base = np * PANEL_NR;
                let valid_n = (n - n_base).min(8);
                let wp0 = w_packed[np * panel_stride..].as_ptr();
                let wp1 = w_packed[(np + 1) * panel_stride..].as_ptr();
                let acc = unsafe { microkernel_mr1_nr8_i16(a0_ptr, wp0, wp1, k) };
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
                np += 2;
            }
            if np < n_panels {
                let n_base = np * PANEL_NR;
                let valid_n = (n - n_base).min(PANEL_NR);
                let wp = w_packed[np * panel_stride..].as_ptr();
                let acc = unsafe { microkernel_mr1_nr4_i16(a0_ptr, wp, k) };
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

        let a0_ptr = q_a_shifted.as_ptr();
        let mut np = 0usize;
        while np + 1 < n_panels {
            let n_base = np * PANEL_NR;
            let valid_n = (n - n_base).min(8);
            let wp0 = w_packed[np * panel_stride..].as_ptr();
            let wp1 = w_packed[(np + 1) * panel_stride..].as_ptr();
            let acc = unsafe { microkernel_mr1_nr8_i8(a0_ptr, wp0, wp1, k) };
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
            np += 2;
        }
        if np < n_panels {
            let n_base = np * PANEL_NR;
            let valid_n = (n - n_base).min(PANEL_NR);
            let wp = w_packed[np * panel_stride..].as_ptr();
            let acc = unsafe { microkernel_mr1_nr4_i8(a0_ptr, wp, k) };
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
        assert!(stride >= 1);
        assert!(k_t >= 1);
        assert!(state.len() >= state_rows * channels);
        assert!(input.len() >= m_in * channels);
        assert!(kernel.len() >= k_t * channels);
        let total_t = state_rows + m_in;
        assert!(total_t >= k_t);
        let m_out = (total_t - k_t) / stride + 1;
        assert_eq!(out.len(), m_out * channels);

        let head = if state_rows > 0 {
            *state_head % state_rows
        } else {
            0
        };
        let c_vec = channels & !3;

        for o in 0..m_out {
            let t_start = o * stride;
            let dst = &mut out[o * channels..(o + 1) * channels];

            let mut c = 0usize;
            while c < c_vec {
                for tap in 0..k_t {
                    let t = t_start + tap;
                    let src_ptr = if t < state_rows {
                        let ring_idx = (head + t) % state_rows;
                        unsafe { state.as_ptr().add(ring_idx * channels + c) }
                    } else {
                        let in_idx = t - state_rows;
                        unsafe { input.as_ptr().add(in_idx * channels + c) }
                    };
                    let k_ptr = unsafe { kernel.as_ptr().add(tap * channels + c) };
                    unsafe {
                        dwconv_tap_4x_neon(src_ptr, k_ptr, dst.as_mut_ptr().add(c), tap == 0);
                    }
                }
                c += 4;
            }
            if relu && c_vec > 0 {
                self.relu_inplace_f32(&mut dst[..c_vec]);
            }

            while c < channels {
                let mut acc = 0.0_f32;
                for tap in 0..k_t {
                    let t = t_start + tap;
                    let src_val = if t < state_rows {
                        let ring_idx = (head + t) % state_rows;
                        state[ring_idx * channels + c]
                    } else {
                        let in_idx = t - state_rows;
                        input[in_idx * channels + c]
                    };
                    acc += src_val * kernel[tap * channels + c];
                }
                dst[c] = if relu && acc < 0.0 { 0.0 } else { acc };
                c += 1;
            }
        }

        update_dwconv_ring(state, state_head, state_rows, channels, input, m_in);
    }

    fn softmax_f32(&self, x: &mut [f32]) {
        ScalarRefBackend.softmax_f32(x);
    }

    fn relu_inplace_f32(&self, x: &mut [f32]) {
        let len = x.len();
        let count_4 = len / 4;
        if count_4 > 0 {
            let ptr = x.as_mut_ptr();
            let cnt = count_4;
            unsafe {
                asm!(
                    "vmov.i32 q1, #0",
                    "2:",
                    "vld1.32 {{q0}}, [{p}]",
                    "vmax.f32 q0, q0, q1",
                    "vst1.32 {{q0}}, [{p}]!",
                    "subs {cnt}, {cnt}, #1",
                    "bne 2b",
                    p = inout(reg) ptr => _,
                    cnt = inout(reg) cnt => _,
                    out("q0") _, out("q1") _,
                    options(nostack),
                );
            }
        }
        let mut i = count_4 * 4;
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
