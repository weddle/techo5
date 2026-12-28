//! Portable reference backend (`ScalarRefBackend`) matching `libpryon.so` math exactly.

use crate::{
    CpunkQuantParams, EneBackend, PryonI8QuantParams, KC_I16_TILE, PANEL_K_STEP_I16,
    PANEL_K_STEP_I8, PANEL_NR,
};

const KC_I16_BLOCKS: usize = KC_I16_TILE / PANEL_K_STEP_I16;

/// Exact `CPUNK::DynamicQuantizeLinear` parameter computation (`libpryon.so 0x01a42bb4` / `0x01a42ffc`).
#[inline]
fn compute_cpunk_params_bounds(xmin: f32, xmax: f32, k: usize, b_lo: f32, b_hi: f32) -> (f32, i32) {
    let range = xmax - xmin;
    if range.abs() < f32::MIN_POSITIVE {
        if xmin == 0.0 {
            (1.0, 0)
        } else {
            (-xmin, 1)
        }
    } else {
        let max_q_span = (46340.0_f32 / (k as f32).sqrt()).floor() - 1.0_f32;
        let q_hi = max_q_span.min(b_hi);
        let q_lo = (-max_q_span).max(b_lo);
        let s_range = range / (q_hi - q_lo);
        let s_min_guard = (-xmin) / (-2_147_483_648.0_f32 - q_lo);
        let scale = s_min_guard.max(s_range);
        let zp_f = (q_lo - xmin / scale).clamp(-2_147_483_648.0_f32, 2_147_483_648.0_f32);
        (scale, zp_f.round_ties_even() as i32)
    }
}

/// Exact `CPUNK::DynamicQuantizeLinear` `[0, 127]` parameter computation (`libpryon.so 0x01a42bb4`).
#[inline]
pub(crate) fn compute_cpunk_params(xmin: f32, xmax: f32, k: usize) -> (f32, i32) {
    compute_cpunk_params_bounds(xmin, xmax, k, 0.0_f32, 127.0_f32)
}

/// Exact `CPUNK::DynamicQuantizeLinear` `[-32768, 32767]` parameter computation (`libpryon.so 0x01a42ffc`).
#[inline]
pub(crate) fn compute_cpunk_params_i16(xmin: f32, xmax: f32, k: usize) -> (f32, i32) {
    compute_cpunk_params_bounds(xmin, xmax, k, -32768.0_f32, 32767.0_f32)
}

/// Scalar element quantization for `CPUNK` `[0, 127]` using IEEE-754 RNE rounding.
#[inline]
pub(crate) fn quantize_cpunk_scalar_elem(v: f32, inv_s: f32, zp: i32) -> i32 {
    let r = (v * inv_s).round_ties_even() as i64;
    (r + zp as i64).clamp(0, 127) as i32
}

/// Scalar element quantization for `CPUNK` `[-32768, 32767]` using IEEE-754 RNE rounding.
#[inline]
pub(crate) fn quantize_cpunk_i16_scalar_elem(v: f32, inv_s: f32, zp: i32) -> i32 {
    let r = (v * inv_s).round_ties_even() as i64;
    (r + zp as i64).clamp(-32768, 32767) as i32
}

/// Shared `CPUNK` `f32` dequantization epilogue matching `libpryon.so` (`0x01a46580`).
#[inline]
#[allow(clippy::too_many_arguments)]
pub(crate) fn cpunk_epilogue(
    acc: i32,
    row_offset: usize,
    col: usize,
    scale_a: f32,
    zp_a_f: f32,
    diff_a_f: f32,
    w_s: &[f32],
    w_zp: &[i32],
    w_sums: &[i32],
    bias: Option<&[f32]>,
    residual: Option<&[f32]>,
    relu: bool,
    out: &mut [f32],
) {
    let zp_term = zp_a_f * (w_sums[col] as f32) + diff_a_f * (w_zp[col] as f32);
    let acc_corr = (acc as f32) - zp_term;
    let dequant = scale_a * (w_s[col] * acc_corr);
    let mut y = match bias {
        Some(b) => b[col] + dequant,
        None => dequant,
    };
    if let Some(res) = residual {
        y += res[row_offset + col];
    }
    if relu && y < 0.0 {
        y = 0.0;
    }
    out[row_offset + col] = y;
}

/// Shared `dnnrt` `pryon_i8` `f32` epilogue recovering `u8 * i8` dot product from shifted `q_a`.
///
/// Identity: `sum_k q_u8[k] * w[k] == sum_k (q_u8[k] - 65) * w[k] + 65 * sum_k w[k]`.
#[inline]
#[allow(clippy::too_many_arguments)]
pub(crate) fn pryon_i8_epilogue(
    acc_shifted: i32,
    col: usize,
    a_params: PryonI8QuantParams,
    fv1: &[f32],
    fv2: &[f32],
    fv3: &[f32],
    w_sums: &[i32],
    bias: Option<&[f32]>,
    acc_in: Option<&[f32]>,
    out: &mut [f32],
) {
    let acc_u8 = acc_shifted + 65 * w_sums[col];
    let mut y = (acc_u8 as f32) / (fv1[col] * a_params.s_x)
        + fv3[col] * a_params.off_x
        + fv2[col] * a_params.x_sum;
    if let Some(b) = bias {
        y += b[col];
    }
    if let Some(acc) = acc_in {
        y += acc[col];
    }
    out[col] = y;
}

/// Updates the causal streaming ring buffer after consuming `input` (`m_in` rows).
pub(crate) fn update_dwconv_ring(
    state: &mut [f32],
    state_head: &mut usize,
    state_rows: usize,
    channels: usize,
    input: &[f32],
    m_in: usize,
) {
    if state_rows == 0 || m_in == 0 {
        return;
    }
    if m_in >= state_rows {
        let src_start = (m_in - state_rows) * channels;
        let len = state_rows * channels;
        state[..len].copy_from_slice(&input[src_start..src_start + len]);
        *state_head = 0;
    } else {
        for r in 0..m_in {
            let dst_row = (*state_head + r) % state_rows;
            let dst_start = dst_row * channels;
            let src_start = r * channels;
            state[dst_start..dst_start + channels]
                .copy_from_slice(&input[src_start..src_start + channels]);
        }
        *state_head = (*state_head + m_in) % state_rows;
    }
}

/// Computes raw `i32` dot products for `CPUNK` or shifted `pryon_i8` on `NR=4, K_STEP=16` panels.
pub fn scalar_gemm_i32_nr4_k16(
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

    for row in 0..m {
        let a_row = &q_a[row * k..(row + 1) * k];
        for np in 0..n_panels {
            let panel = &w_packed[np * panel_stride..(np + 1) * panel_stride];
            let n_base = np * PANEL_NR;
            let valid_n = (n - n_base).min(PANEL_NR);
            let mut acc = [0i32; PANEL_NR];

            for kb in 0..k_blocks {
                let k_base = kb * PANEL_K_STEP_I8;
                let valid_k = (k - k_base).min(PANEL_K_STEP_I8);
                let blk = &panel[kb * 64..(kb + 1) * 64];
                for n_sub in 0..valid_n {
                    let w_sub = &blk[n_sub * PANEL_K_STEP_I8..n_sub * PANEL_K_STEP_I8 + valid_k];
                    let a_sub = &a_row[k_base..k_base + valid_k];
                    let mut s = acc[n_sub];
                    for j in 0..valid_k {
                        s += (a_sub[j] as i32) * (w_sub[j] as i32);
                    }
                    acc[n_sub] = s;
                }
            }

            let out_row = &mut acc_out[row * n + n_base..row * n + n_base + valid_n];
            out_row.copy_from_slice(&acc[..valid_n]);
        }
    }
}

/// Computes raw `i32` dot products for `CPUNK` `i16` on `NR=4, K_STEP=8` panels with `KC=64` tile flush.
pub fn scalar_gemm_i16_i32_nr4_k8(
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

    for row in 0..m {
        let a_row = &q_a[row * k..(row + 1) * k];
        for np in 0..n_panels {
            let panel = &w_packed[np * panel_stride..(np + 1) * panel_stride];
            let n_base = np * PANEL_NR;
            let valid_n = (n - n_base).min(PANEL_NR);
            let mut acc = [0i32; PANEL_NR];

            let mut kb_start = 0usize;
            while kb_start < k_blocks {
                let kb_end = (kb_start + KC_I16_BLOCKS).min(k_blocks);
                let mut tile = [0i32; PANEL_NR];
                for kb in kb_start..kb_end {
                    let k_base = kb * PANEL_K_STEP_I16;
                    let valid_k = (k - k_base).min(PANEL_K_STEP_I16);
                    let blk = &panel[kb * 32..(kb + 1) * 32];
                    for n_sub in 0..valid_n {
                        let w_sub =
                            &blk[n_sub * PANEL_K_STEP_I16..n_sub * PANEL_K_STEP_I16 + valid_k];
                        let a_sub = &a_row[k_base..k_base + valid_k];
                        let mut s = tile[n_sub];
                        for j in 0..valid_k {
                            s += (a_sub[j] as i32) * (w_sub[j] as i32);
                        }
                        tile[n_sub] = s;
                    }
                }
                for n_sub in 0..valid_n {
                    acc[n_sub] += tile[n_sub];
                }
                kb_start = kb_end;
            }

            let out_row = &mut acc_out[row * n + n_base..row * n + n_base + valid_n];
            out_row.copy_from_slice(&acc[..valid_n]);
        }
    }
}

/// Portable scalar reference backend implementing the exact `libpryon.so` specifications.
#[derive(Clone, Copy, Debug, Default)]
pub struct ScalarRefBackend;

impl ScalarRefBackend {
    pub const fn new() -> Self {
        Self
    }
}

impl EneBackend for ScalarRefBackend {
    fn name(&self) -> &'static str {
        "scalar-ref"
    }

    fn quantize_cpunk_u8_0_127(&self, x: &[f32], q_out: &mut [i8]) -> CpunkQuantParams {
        assert_eq!(x.len(), q_out.len());
        if x.is_empty() {
            return CpunkQuantParams {
                scale: 1.0,
                zp: 0,
                sum_a: 0,
            };
        }

        let (mut xmin, mut xmax) = (f32::MAX, -f32::MAX);
        for &v in x {
            xmin = xmin.min(v);
            xmax = xmax.max(v);
        }
        let (scale, zp) = compute_cpunk_params(xmin, xmax, x.len());
        let inv_s = 1.0_f32 / scale;
        let mut sum_a: i32 = 0;

        for (dst, &v) in q_out.iter_mut().zip(x.iter()) {
            let qi = quantize_cpunk_scalar_elem(v, inv_s, zp);
            *dst = qi as i8;
            sum_a += qi;
        }

        CpunkQuantParams { scale, zp, sum_a }
    }

    fn quantize_cpunk_i16(&self, x: &[f32], q_out: &mut [i16]) -> CpunkQuantParams {
        assert_eq!(x.len(), q_out.len());
        if x.is_empty() {
            return CpunkQuantParams {
                scale: 1.0,
                zp: 0,
                sum_a: 0,
            };
        }

        let (mut xmin, mut xmax) = (f32::MAX, -f32::MAX);
        for &v in x {
            xmin = xmin.min(v);
            xmax = xmax.max(v);
        }
        let (scale, zp) = compute_cpunk_params_i16(xmin, xmax, x.len());
        let inv_s = 1.0_f32 / scale;
        let mut sum_a: i32 = 0;

        for (dst, &v) in q_out.iter_mut().zip(x.iter()) {
            let qi = quantize_cpunk_i16_scalar_elem(v, inv_s, zp);
            *dst = qi as i16;
            sum_a += qi;
        }

        CpunkQuantParams { scale, zp, sum_a }
    }

    fn quantize_pryon_i8_shifted(&self, x: &[f32], q_out: &mut [i8]) -> PryonI8QuantParams {
        assert_eq!(x.len(), q_out.len());
        if x.is_empty() {
            return PryonI8QuantParams {
                s_x: 129.0,
                off_x: 0.0,
                x_sum: 0.0,
                sum_u8: 0,
            };
        }

        let (mut xmin, mut xmax, mut x_sum) = (x[0], x[0], 0.0_f32);
        for &v in x {
            xmin = xmin.min(v);
            xmax = xmax.max(v);
            x_sum += v;
        }
        let diff = xmax - xmin;
        let s_x = if diff == 0.0 {
            129.0_f32
        } else {
            129.0_f32 / diff
        };
        let off_x = xmin + 1.0_f32 / (s_x + s_x);

        let mut sum_u8: i32 = 0;
        for (dst, &v) in q_out.iter_mut().zip(x.iter()) {
            let scaled = (v - off_x) * s_x;
            // With `s_x = 129 / (xmax - xmin)`, finite inputs satisfy `q_u8 in [0, 129]`;
            // clamping to `129` guarantees `(q_u8 - 65)` fits losslessly in signed `i8`.
            let q_u8 = if scaled > 129.0 {
                129
            } else if scaled < 0.0 || scaled.is_nan() {
                0
            } else {
                scaled.round_ties_even() as i32
            };
            *dst = (q_u8 - 65) as i8;
            sum_u8 += q_u8;
        }

        PryonI8QuantParams {
            s_x,
            off_x,
            x_sum,
            sum_u8,
        }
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
            let zp_a_f = ap.zp as f32;
            let diff_a_f = (ap.sum_a as f32) - zp_a_f * k_f;
            let a_row = &q_a[row * k..(row + 1) * k];
            let row_offset = row * n;

            for np in 0..n_panels {
                let panel = &w_packed[np * panel_stride..(np + 1) * panel_stride];
                let n_base = np * PANEL_NR;
                let valid_n = (n - n_base).min(PANEL_NR);
                let mut acc = [0i32; PANEL_NR];

                for kb in 0..k_blocks {
                    let k_base = kb * PANEL_K_STEP_I8;
                    let valid_k = (k - k_base).min(PANEL_K_STEP_I8);
                    let blk = &panel[kb * 64..(kb + 1) * 64];
                    for n_sub in 0..valid_n {
                        let w_sub =
                            &blk[n_sub * PANEL_K_STEP_I8..n_sub * PANEL_K_STEP_I8 + valid_k];
                        let a_sub = &a_row[k_base..k_base + valid_k];
                        let mut s = acc[n_sub];
                        for j in 0..valid_k {
                            s += (a_sub[j] as i32) * (w_sub[j] as i32);
                        }
                        acc[n_sub] = s;
                    }
                }

                for n_sub in 0..valid_n {
                    cpunk_epilogue(
                        acc[n_sub],
                        row_offset,
                        n_base + n_sub,
                        ap.scale,
                        zp_a_f,
                        diff_a_f,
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
            let zp_a_f = ap.zp as f32;
            let diff_a_f = (ap.sum_a as f32) - zp_a_f * k_f;
            let a_row = &q_a[row * k..(row + 1) * k];
            let row_offset = row * n;

            for np in 0..n_panels {
                let panel = &w_packed[np * panel_stride..(np + 1) * panel_stride];
                let n_base = np * PANEL_NR;
                let valid_n = (n - n_base).min(PANEL_NR);
                let mut acc = [0i32; PANEL_NR];

                let mut kb_start = 0usize;
                while kb_start < k_blocks {
                    let kb_end = (kb_start + KC_I16_BLOCKS).min(k_blocks);
                    let mut tile = [0i32; PANEL_NR];
                    for kb in kb_start..kb_end {
                        let k_base = kb * PANEL_K_STEP_I16;
                        let valid_k = (k - k_base).min(PANEL_K_STEP_I16);
                        let blk = &panel[kb * 32..(kb + 1) * 32];
                        for n_sub in 0..valid_n {
                            let w_sub =
                                &blk[n_sub * PANEL_K_STEP_I16..n_sub * PANEL_K_STEP_I16 + valid_k];
                            let a_sub = &a_row[k_base..k_base + valid_k];
                            let mut s = tile[n_sub];
                            for j in 0..valid_k {
                                s += (a_sub[j] as i32) * (w_sub[j] as i32);
                            }
                            tile[n_sub] = s;
                        }
                    }
                    for n_sub in 0..valid_n {
                        acc[n_sub] += tile[n_sub];
                    }
                    kb_start = kb_end;
                }

                for n_sub in 0..valid_n {
                    cpunk_epilogue(
                        acc[n_sub],
                        row_offset,
                        n_base + n_sub,
                        ap.scale,
                        zp_a_f,
                        diff_a_f,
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

        for np in 0..n_panels {
            let panel = &w_packed[np * panel_stride..(np + 1) * panel_stride];
            let n_base = np * PANEL_NR;
            let valid_n = (n - n_base).min(PANEL_NR);
            let mut acc = [0i32; PANEL_NR];

            for kb in 0..k_blocks {
                let k_base = kb * PANEL_K_STEP_I8;
                let valid_k = (k - k_base).min(PANEL_K_STEP_I8);
                let blk = &panel[kb * 64..(kb + 1) * 64];
                for n_sub in 0..valid_n {
                    let w_sub = &blk[n_sub * PANEL_K_STEP_I8..n_sub * PANEL_K_STEP_I8 + valid_k];
                    let a_sub = &q_a_shifted[k_base..k_base + valid_k];
                    let mut s = acc[n_sub];
                    for j in 0..valid_k {
                        s += (a_sub[j] as i32) * (w_sub[j] as i32);
                    }
                    acc[n_sub] = s;
                }
            }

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

        for o in 0..m_out {
            let t_start = o * stride;
            let dst = &mut out[o * channels..(o + 1) * channels];
            dst.fill(0.0);

            for tap in 0..k_t {
                let t = t_start + tap;
                let src_row = if t < state_rows {
                    let ring_idx = (head + t) % state_rows;
                    &state[ring_idx * channels..(ring_idx + 1) * channels]
                } else {
                    let in_idx = t - state_rows;
                    &input[in_idx * channels..(in_idx + 1) * channels]
                };
                let k_row = &kernel[tap * channels..(tap + 1) * channels];
                for c in 0..channels {
                    dst[c] += src_row[c] * k_row[c];
                }
            }

            if relu {
                for v in dst.iter_mut() {
                    if *v < 0.0 {
                        *v = 0.0;
                    }
                }
            }
        }

        update_dwconv_ring(state, state_head, state_rows, channels, input, m_in);
    }

    fn softmax_f32(&self, x: &mut [f32]) {
        if x.is_empty() {
            return;
        }
        let mut max_v = x[0];
        for &v in &x[1..] {
            if v > max_v {
                max_v = v;
            }
        }
        let mut sum = 0.0_f32;
        for v in x.iter_mut() {
            let e = (*v - max_v).exp();
            *v = e;
            sum += e;
        }
        let inv = 1.0_f32 / sum;
        for v in x.iter_mut() {
            *v *= inv;
        }
    }

    fn relu_inplace_f32(&self, x: &mut [f32]) {
        for v in x.iter_mut() {
            if *v < 0.0 {
                *v = 0.0;
            }
        }
    }

    fn sigmoid_f32(&self, x: &mut [f32]) {
        for v in x.iter_mut() {
            *v = 1.0_f32 / (1.0_f32 + (-*v).exp());
        }
    }

    fn tanh_f32(&self, x: &mut [f32]) {
        for v in x.iter_mut() {
            *v = v.tanh();
        }
    }

    fn lstm_gates_kaldi_f32(&self, gates: &[f32], c_state: &mut [f32], h_state: &mut [f32]) {
        let h = c_state.len();
        assert_eq!(h_state.len(), h);
        assert_eq!(gates.len(), 4 * h);
        let g_slice = &gates[0..h];
        let i_slice = &gates[h..2 * h];
        let f_slice = &gates[2 * h..3 * h];
        let o_slice = &gates[3 * h..4 * h];

        for c in 0..h {
            let g = g_slice[c].tanh();
            let i = 1.0_f32 / (1.0_f32 + (-i_slice[c]).exp());
            let f = 1.0_f32 / (1.0_f32 + (-f_slice[c]).exp());
            let o = 1.0_f32 / (1.0_f32 + (-o_slice[c]).exp());
            let c_new = f * c_state[c] + i * g;
            c_state[c] = c_new;
            h_state[c] = o * c_new.tanh();
        }
    }
}
