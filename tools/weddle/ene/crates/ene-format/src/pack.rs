//! Weight packing helpers for Cortex-A53 cache-line-native `NR=4` panels.
//!
//! Layout for `int8` (`NR=4, K_STEP=16`):
//! ```text
//! for n_panel in 0..ceil(rows / 4):
//!   for k_blk in 0..ceil(cols / 16):
//!     for n_sub in 0..4:
//!       row (4*n_panel + n_sub), col [16*k_blk .. 16*k_blk + 16]  (16 bytes)
//!     // Total per k_blk = 64 bytes = 1 Cortex-A53 L1d/L2 cache line.
//! ```

/// Output-channel panel width for Cortex-A53 NEON microkernels.
pub const PANEL_NR: usize = 4;
/// Inner K blocking step for `int8` packed panels (`4 * 16 * 1 B = 64 B`).
pub const PANEL_K_STEP_I8: usize = 16;
/// Inner K blocking step for `int16` packed panels (`4 * 8 * 2 B = 64 B`).
pub const PANEL_K_STEP_I16: usize = 8;
/// Required byte alignment for mmap-able weight/state/aux sections and arenas.
pub const CACHE_LINE_BYTES: usize = 64;

/// Rounds `value` up to the next multiple of `align` (which must be a power of two).
#[inline]
pub const fn align_up(value: usize, align: usize) -> usize {
    debug_assert!(align.is_power_of_two());
    let mask = align - 1;
    (value + mask) & !mask
}

/// Checked variant of [`align_up`], returning `None` if `align` is not a power of two or if
/// rounding up would overflow `usize`.
#[inline]
pub const fn checked_align_up(value: usize, align: usize) -> Option<usize> {
    if !align.is_power_of_two() {
        return None;
    }
    let mask = align - 1;
    match value.checked_add(mask) {
        Some(sum) => Some(sum & !mask),
        None => None,
    }
}

/// Rounds output row count `N` up to a multiple of `PANEL_NR` (4).
#[inline]
pub const fn pad_nr4(rows: usize) -> usize {
    align_up(rows, PANEL_NR)
}

/// Rounds inner dimension `K` up to a multiple of `PANEL_K_STEP_I8` (16).
#[inline]
pub const fn pad_k16(cols: usize) -> usize {
    align_up(cols, PANEL_K_STEP_I8)
}

/// Rounds inner dimension `K` up to a multiple of `PANEL_K_STEP_I16` (8).
#[inline]
pub const fn pad_k8(cols: usize) -> usize {
    align_up(cols, PANEL_K_STEP_I16)
}

/// Returns the element count of a packed `NR=4, K_STEP=16` `i8` matrix.
#[inline]
pub const fn packed_i8_len(rows: usize, cols: usize) -> usize {
    pad_nr4(rows) * pad_k16(cols)
}

/// Returns the element count of a packed `NR=4, K_STEP=8` `i16` matrix.
#[inline]
pub const fn packed_i16_len(rows: usize, cols: usize) -> usize {
    pad_nr4(rows) * pad_k8(cols)
}

/// Packs a row-major `[rows, cols]` `i8` weight matrix into `NR=4, K_STEP=16`
/// cache-line-native panels `[n_panel][k_block][n_sub 0..4][k_sub 0..16]`.
///
/// Missing padded rows (`row >= rows`) and columns (`col >= cols`) are zero-filled.
///
/// # Panics
/// Panics if `w_q.len() != rows * cols`.
pub fn pack_i8_nr4_k16(w_q: &[i8], rows: usize, cols: usize) -> Vec<i8> {
    let expected = rows
        .checked_mul(cols)
        .expect("matrix dimensions overflow usize");
    assert_eq!(
        w_q.len(),
        expected,
        "w_q length {} does not match rows ({rows}) * cols ({cols}) = {expected}",
        w_q.len()
    );

    let n_panels = rows.div_ceil(PANEL_NR);
    let k_blocks = cols.div_ceil(PANEL_K_STEP_I8);
    let total = n_panels * k_blocks * PANEL_NR * PANEL_K_STEP_I8;
    let mut out = vec![0i8; total];

    let mut dst = 0usize;
    for np in 0..n_panels {
        let row_base = np * PANEL_NR;
        for kb in 0..k_blocks {
            let col_base = kb * PANEL_K_STEP_I8;
            for n_sub in 0..PANEL_NR {
                let r = row_base + n_sub;
                if r < rows {
                    let valid_k = cols.saturating_sub(col_base).min(PANEL_K_STEP_I8);
                    let src_start = r * cols + col_base;
                    out[dst..dst + valid_k].copy_from_slice(&w_q[src_start..src_start + valid_k]);
                }
                dst += PANEL_K_STEP_I8;
            }
        }
    }

    debug_assert_eq!(dst, total);
    out
}

/// Unpacks an `NR=4, K_STEP=16` packed `i8` matrix back to row-major `[rows, cols]`.
///
/// # Panics
/// Panics if `packed.len() < packed_i8_len(rows, cols)`.
pub fn unpack_i8_nr4_k16(packed: &[i8], rows: usize, cols: usize) -> Vec<i8> {
    let required = packed_i8_len(rows, cols);
    assert!(
        packed.len() >= required,
        "packed buffer length {} is smaller than required {required}",
        packed.len()
    );

    let n_panels = rows.div_ceil(PANEL_NR);
    let k_blocks = cols.div_ceil(PANEL_K_STEP_I8);
    let mut out = vec![0i8; rows * cols];

    let mut src = 0usize;
    for np in 0..n_panels {
        let row_base = np * PANEL_NR;
        for kb in 0..k_blocks {
            let col_base = kb * PANEL_K_STEP_I8;
            for n_sub in 0..PANEL_NR {
                let r = row_base + n_sub;
                if r < rows {
                    let valid_k = cols.saturating_sub(col_base).min(PANEL_K_STEP_I8);
                    let dst_start = r * cols + col_base;
                    out[dst_start..dst_start + valid_k]
                        .copy_from_slice(&packed[src..src + valid_k]);
                }
                src += PANEL_K_STEP_I8;
            }
        }
    }

    out
}

/// Packs a row-major `[rows, cols]` `i16` weight matrix into `NR=4, K_STEP=8`
/// cache-line-native panels (`4 * 8 * 2 B = 64 B` per K-block).
///
/// # Panics
/// Panics if `w_q.len() != rows * cols`.
pub fn pack_i16_nr4_k8(w_q: &[i16], rows: usize, cols: usize) -> Vec<i16> {
    let expected = rows
        .checked_mul(cols)
        .expect("matrix dimensions overflow usize");
    assert_eq!(
        w_q.len(),
        expected,
        "w_q length {} does not match rows ({rows}) * cols ({cols}) = {expected}",
        w_q.len()
    );

    let n_panels = rows.div_ceil(PANEL_NR);
    let k_blocks = cols.div_ceil(PANEL_K_STEP_I16);
    let total = n_panels * k_blocks * PANEL_NR * PANEL_K_STEP_I16;
    let mut out = vec![0i16; total];

    let mut dst = 0usize;
    for np in 0..n_panels {
        let row_base = np * PANEL_NR;
        for kb in 0..k_blocks {
            let col_base = kb * PANEL_K_STEP_I16;
            for n_sub in 0..PANEL_NR {
                let r = row_base + n_sub;
                if r < rows {
                    let valid_k = cols.saturating_sub(col_base).min(PANEL_K_STEP_I16);
                    let src_start = r * cols + col_base;
                    out[dst..dst + valid_k].copy_from_slice(&w_q[src_start..src_start + valid_k]);
                }
                dst += PANEL_K_STEP_I16;
            }
        }
    }

    out
}

/// Unpacks an `NR=4, K_STEP=8` packed `i16` matrix back to row-major `[rows, cols]`.
///
/// # Panics
/// Panics if `packed.len() < packed_i16_len(rows, cols)`.
pub fn unpack_i16_nr4_k8(packed: &[i16], rows: usize, cols: usize) -> Vec<i16> {
    let required = packed_i16_len(rows, cols);
    assert!(
        packed.len() >= required,
        "packed i16 buffer length {} is smaller than required {required}",
        packed.len()
    );

    let n_panels = rows.div_ceil(PANEL_NR);
    let k_blocks = cols.div_ceil(PANEL_K_STEP_I16);
    let mut out = vec![0i16; rows * cols];

    let mut src = 0usize;
    for np in 0..n_panels {
        let row_base = np * PANEL_NR;
        for kb in 0..k_blocks {
            let col_base = kb * PANEL_K_STEP_I16;
            for n_sub in 0..PANEL_NR {
                let r = row_base + n_sub;
                if r < rows {
                    let valid_k = cols.saturating_sub(col_base).min(PANEL_K_STEP_I16);
                    let dst_start = r * cols + col_base;
                    out[dst_start..dst_start + valid_k]
                        .copy_from_slice(&packed[src..src + valid_k]);
                }
                src += PANEL_K_STEP_I16;
            }
        }
    }

    out
}

/// Computes exact `i32` row sums `sum_k w_q[r, k]` for a row-major `[rows, cols]` `i8` matrix.
///
/// # Panics
/// Panics if `w_q.len() != rows * cols`.
pub fn compute_row_sums_i32(w_q: &[i8], rows: usize, cols: usize) -> Vec<i32> {
    let expected = rows
        .checked_mul(cols)
        .expect("matrix dimensions overflow usize");
    assert_eq!(
        w_q.len(),
        expected,
        "w_q length {} does not match rows ({rows}) * cols ({cols}) = {expected}",
        w_q.len()
    );

    let mut sums = Vec::with_capacity(rows);
    for r in 0..rows {
        let row = &w_q[r * cols..(r + 1) * cols];
        let mut s: i32 = 0;
        for &v in row {
            s += v as i32;
        }
        sums.push(s);
    }
    sums
}

/// Computes exact `i32` row sums `sum_k w_q[r, k]` for a row-major `[rows, cols]` `i16` matrix.
///
/// # Panics
/// Panics if `w_q.len() != rows * cols`.
pub fn compute_row_sums_i16_i32(w_q: &[i16], rows: usize, cols: usize) -> Vec<i32> {
    let expected = rows
        .checked_mul(cols)
        .expect("matrix dimensions overflow usize");
    assert_eq!(
        w_q.len(),
        expected,
        "w_q length {} does not match rows ({rows}) * cols ({cols}) = {expected}",
        w_q.len()
    );

    let mut sums = Vec::with_capacity(rows);
    for r in 0..rows {
        let row = &w_q[r * cols..(r + 1) * cols];
        let mut s: i32 = 0;
        for &v in row {
            s += v as i32;
        }
        sums.push(s);
    }
    sums
}

/// Pads a slice with `T::default()` to at least `target_len`.
pub fn pad_to<T: Copy + Default>(values: &[T], target_len: usize) -> Vec<T> {
    let len = values.len().max(target_len);
    let mut out = vec![T::default(); len];
    out[..values.len()].copy_from_slice(values);
    out
}
