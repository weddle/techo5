//! Zero-allocation-per-step `ENE1` runtime session executing packed plans via [`EneBackend`].

use core::fmt;
use core::ops::Range;

use ene_format::{
    checked_align_up, ActKind, DType, EneError, EneFile, EneHeader, IoEntry, OpCode, StateSlotDesc,
    StateSlotKind, TensorDesc, EPILOGUE_GATE_GIFO, EPILOGUE_RELU, EPILOGUE_SIGMOID,
    EPILOGUE_SOFTMAX, NO_INIT_BLOB, NO_OFFSET, NO_STATE, NO_TENSOR, PANEL_K_STEP_I16,
    PANEL_K_STEP_I8, PANEL_NR,
};
use ene_kernels::{CpunkQuantParams, EneBackend};

use crate::aligned::AlignedBuf;
use crate::meta::JsonValue;

/// Errors returned while creating or stepping an [`EneSession`].
#[derive(Clone, Debug)]
pub enum RuntimeError {
    Format(EneError),
    InvalidMetadata(String),
    InvalidPanelGeometry {
        expected_nr: usize,
        expected_k_step: usize,
        actual_nr: usize,
        actual_k_step: usize,
    },
    UnsupportedOp(OpCode),
    UnsupportedDType {
        context: &'static str,
        dtype: u8,
    },
    InvalidTensorId {
        op_index: usize,
        tensor_id: u16,
    },
    InvalidStateSlot {
        op_index: usize,
        state_slot: u16,
    },
    InvalidOffset {
        op_index: usize,
        field: &'static str,
        offset: u64,
        len: usize,
    },
    ArithmeticOverflow {
        op_index: usize,
        context: &'static str,
    },
    OverlappingRange {
        op_index: usize,
        context: &'static str,
    },
    ShapeMismatch {
        context: &'static str,
        expected: usize,
        actual: usize,
    },
    InputCountMismatch {
        expected: usize,
        actual: usize,
    },
    InputLenMismatch {
        index: usize,
        expected: usize,
        actual: usize,
    },
    Pipeline(String),
}

impl fmt::Display for RuntimeError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{self:?}")
    }
}

impl std::error::Error for RuntimeError {}

impl From<EneError> for RuntimeError {
    fn from(e: EneError) -> Self {
        Self::Format(e)
    }
}

#[derive(Clone, Copy, Debug)]
struct TensorSlot {
    start: usize, // offset in f32 elements inside arena
    len: usize,   // length in f32 elements
}

impl TensorSlot {
    #[inline]
    fn range(self) -> Range<usize> {
        self.start..self.start + self.len
    }
}

#[derive(Clone, Debug)]
struct StateSlot {
    start: usize, // offset in f32 elements inside state_bank
    len: usize,   // length in f32 elements
    rows: usize,
    cols: usize,
    pair_id: u32,
    init_blob_offset: u32,
    byte_len: usize,
}

impl StateSlot {
    #[inline]
    fn range(&self) -> Range<usize> {
        self.start..self.start + self.len
    }
}

#[derive(Clone, Debug)]
struct IoBinding {
    tensor_id: usize,
    slot: TensorSlot,
    entry: IoEntry,
}

#[derive(Clone, Debug)]
struct CpunkMeta {
    w_s: Vec<f32>,
    w_zp: Vec<i32>,
    w_sums: Vec<i32>,
    bias: Vec<f32>,
}

#[derive(Clone, Debug)]
struct DnnrtMeta {
    fv1: Vec<f32>,
    fv2: Vec<f32>,
    fv3: Vec<f32>,
    w_sums: Vec<i32>,
    bias: Vec<f32>,
}

#[derive(Clone, Debug)]
enum GemmMeta {
    Cpunk(CpunkMeta),
    Dnnrt(DnnrtMeta),
}

#[derive(Clone, Debug)]
enum CompiledOp {
    GlobalNorm {
        src0: TensorSlot,
        dst: TensorSlot,
        m: usize,
        k: usize,
        mean: Vec<f32>,
        inv_std: Vec<f32>,
    },
    DepthwiseConv1d {
        src0: TensorSlot,
        dst: TensorSlot,
        state_slot: usize,
        m_in: usize,
        channels: usize,
        k_h: usize,
        s_h: usize,
        relu: bool,
        kernel: Vec<f32>,
    },
    HybridGemmFused {
        src0: TensorSlot,
        src1: Option<TensorSlot>,
        dst: TensorSlot,
        m: usize,
        k: usize,
        n: usize,
        is_i16: bool,
        epilogue_flags: u8,
        w_start: usize,
        w_len: usize,
        meta: GemmMeta,
    },
    HybridConv2dFused {
        src0: TensorSlot,
        dst: TensorSlot,
        state_slot: Option<usize>,
        c_in: usize,
        h_in: usize,
        w_in: usize,
        h_state: usize,
        c_out: usize,
        h_out: usize,
        w_out: usize,
        k_h: usize,
        k_w: usize,
        s_h: usize,
        s_w: usize,
        is_i16: bool,
        epilogue_flags: u8,
        w_start: usize,
        w_len: usize,
        meta: CpunkMeta,
        post_bias: Vec<f32>,
    },
    MaxPool1d {
        src0: TensorSlot,
        dst: TensorSlot,
        m_out: usize,
        channels: usize,
        k_h: usize,
        s_h: usize,
    },
    MaxPool2d {
        src0: TensorSlot,
        dst: TensorSlot,
        channels: usize,
        h_in: usize,
        w_in: usize,
        h_out: usize,
        w_out: usize,
        k_h: usize,
        k_w: usize,
        s_h: usize,
        s_w: usize,
    },
    LstmStepFused {
        src0: TensorSlot,
        dst: TensorSlot,
        gates_scratch: TensorSlot,
        h_slot: usize,
        c_slot: usize,
        inp_d: usize,
        n_gates: usize,
        gifo_order: bool,
        wx_start: usize,
        wx_len: usize,
        wx_meta: GemmMeta,
        wr_start: usize,
        wr_len: usize,
    },
    AffineF32 {
        src0: TensorSlot,
        dst: TensorSlot,
        m: usize,
        k: usize,
        n: usize,
        col_off: usize,
        w: Vec<f32>,
        b: Vec<f32>,
    },
    ElementwiseAct {
        src0: TensorSlot,
        dst: TensorSlot,
        m: usize,
        k: usize,
        n: usize,
        act: ActKind,
    },
    SelectorAlias {
        src0: TensorSlot,
        dst: TensorSlot,
        indices: Vec<usize>,
    },
    SliceCopy {
        src0: TensorSlot,
        dst: TensorSlot,
        src_off: usize,
        dst_off: usize,
        count: usize,
    },
}

#[derive(Clone, Debug)]
struct BranchPair {
    lstm_op_idx: usize,
    lstm_meta_idx: usize,
    aff_op_idx: usize,
}

#[derive(Clone, Debug)]
struct BranchMajorPlan {
    stem_op_idx: usize,
    stem_meta_idx: usize,
    h0_dim: usize,
    cat_dim: usize,
    branches: Vec<BranchPair>,
    sel_op_idx: usize,
    max_batch_t: usize,
}

/// Reusable, zero-allocation-per-step execution session for a compiled `.ene` v1.0 model.
pub struct EneSession<B: EneBackend> {
    backend: B,
    header: EneHeader,
    metadata_json: Option<String>,
    metadata: Option<JsonValue>,
    primed_state_init: Vec<u8>,
    state_slots: Vec<StateSlot>,
    weights_i8: AlignedBuf<i8>,
    weights_i16: AlignedBuf<i16>,
    arena: AlignedBuf<f32>,
    state_bank: AlignedBuf<f32>,
    ring_heads: Vec<usize>,
    inputs: Vec<IoBinding>,
    outputs: Vec<IoBinding>,
    ops: Vec<CompiledOp>,
    // Preallocated scratch buffers ensuring `step()` performs zero heap allocations.
    q_a_buf: Vec<i8>,
    q_a_i16_buf: Vec<i16>,
    cpunk_params_buf: Vec<CpunkQuantParams>,
    lstm_gx_buf: Vec<f32>,
    res_copy_buf: Vec<f32>,
    im2col_buf: Vec<f32>,
    conv_out_buf: Vec<f32>,
    // Retained for `LstmStepFused` Wr metadata access without extra nesting.
    lstm_wr_metas: Vec<GemmMeta>,
    // Optional branch-major execution plan for AED (`Hlstm0` -> `N*(Hlstm_i + Affine_i)` -> `SelectorAlias` -> `Sigmoid`).
    branch_major_plan: Option<BranchMajorPlan>,
    branch_major_h0_buf: Vec<f32>,
    branch_major_cat_buf: Vec<f32>,
}

impl<B: EneBackend> EneSession<B> {
    /// Parses, validates, pre-decodes metadata/weights, allocates 64-byte-aligned arena and
    /// state bank once, and initializes primed states.
    pub fn new(ene_bytes: Vec<u8>, backend: B) -> Result<Self, RuntimeError> {
        Self::from_bytes(&ene_bytes, backend)
    }

    /// Parses and stages a session directly from a borrowed `.ene` byte slice (e.g. `mmap`
    /// or a short-lived file buffer that the caller drops immediately after construction).
    pub fn from_bytes(ene_bytes: &[u8], backend: B) -> Result<Self, RuntimeError> {
        let ene = EneFile::parse(ene_bytes)?;
        let header = *ene.header();
        let panel_nr = header.panel_nr as usize;
        let panel_k_step = header.panel_k_step as usize;
        if panel_nr != PANEL_NR
            || (panel_k_step != PANEL_K_STEP_I8 && panel_k_step != PANEL_K_STEP_I16)
        {
            return Err(RuntimeError::InvalidPanelGeometry {
                expected_nr: PANEL_NR,
                expected_k_step: PANEL_K_STEP_I8,
                actual_nr: panel_nr,
                actual_k_step: panel_k_step,
            });
        }

        let metadata_json = ene.metadata_json().map(ToOwned::to_owned);
        let metadata = match metadata_json.as_deref() {
            Some(s) => Some(JsonValue::parse(s).map_err(RuntimeError::InvalidMetadata)?),
            None => None,
        };

        let raw_tensors = ene.tensors()?;
        let mut tensor_slots = Vec::with_capacity(raw_tensors.len());
        for td in &raw_tensors {
            tensor_slots.push(build_tensor_slot(td, header.peak_arena_bytes as usize)?);
        }

        let raw_states = ene.state_slots()?;
        let mut state_slots = Vec::with_capacity(raw_states.len());
        for sd in &raw_states {
            state_slots.push(build_state_slot(sd, header.state_bank_bytes as usize)?);
        }

        let io_entries = ene.io_entries()?;
        let mut inputs = Vec::new();
        let mut outputs = Vec::new();
        for entry in io_entries {
            let tid = usize::try_from(entry.tensor_id).map_err(|_| RuntimeError::InvalidTensorId {
                op_index: usize::MAX,
                tensor_id: u16::MAX,
            })?;
            let slot = *tensor_slots.get(tid).ok_or(RuntimeError::InvalidTensorId {
                op_index: usize::MAX,
                tensor_id: entry.tensor_id as u16,
            })?;
            let binding = IoBinding {
                tensor_id: tid,
                slot,
                entry,
            };
            if entry.direction == 0 {
                inputs.push(binding);
            } else {
                outputs.push(binding);
            }
        }
        // Fallback for minimal test plans that omit IO_TABLE: derive from tensor flags.
        if inputs.is_empty() && outputs.is_empty() {
            for (tid, td) in raw_tensors.iter().enumerate() {
                let slot = tensor_slots[tid];
                if td.flags & ene_format::TENSOR_FLAG_INPUT != 0 {
                    inputs.push(IoBinding {
                        tensor_id: tid,
                        slot,
                        entry: IoEntry {
                            tensor_id: tid as u32,
                            direction: 0,
                            rank: 4,
                            reserved: 0,
                            dims: td.dims,
                        },
                    });
                } else if td.flags & ene_format::TENSOR_FLAG_OUTPUT != 0 {
                    outputs.push(IoBinding {
                        tensor_id: tid,
                        slot,
                        entry: IoEntry {
                            tensor_id: tid as u32,
                            direction: 1,
                            rank: 4,
                            reserved: 0,
                            dims: td.dims,
                        },
                    });
                }
            }
        }

        let wb = ene.weight_blob();
        let ab = ene.aux_f32_blob();
        let raw_ops = ene.ops()?;
        let mut ops = Vec::with_capacity(raw_ops.len());
        let mut lstm_wr_metas = Vec::new();
        let (total_i8_elems, total_i16_elems) =
            compute_staged_weights(&raw_ops, wb, ab, panel_nr, panel_k_step)?;
        let mut weights_i8 = AlignedBuf::<i8>::zeroed(total_i8_elems);
        let mut weights_i16 = AlignedBuf::<i16>::zeroed(total_i16_elems);
        let mut weight_i8_cursor: usize = 0;
        let mut weight_i16_cursor: usize = 0;
        let mut max_q_a: usize = 0;
        let mut max_q_a_i16: usize = 0;
        let mut max_m: usize = 1;
        let mut max_lstm_n: usize = 0;
        let mut max_res_copy: usize = 0;
        let mut max_im2col: usize = 0;
        let mut max_conv_out: usize = 0;

        for (op_idx, op) in raw_ops.iter().enumerate() {
            let code = op.op_code()?;
            match code {
                OpCode::GlobalNorm => {
                    let src0 = get_tensor(&tensor_slots, op.src0, op_idx)?;
                    let dst = get_tensor(&tensor_slots, op.dst, op_idx)?;
                    if src0.start != dst.start && ranges_overlap(src0.start, src0.len, dst.start, dst.len) {
                        return Err(RuntimeError::OverlappingRange {
                            op_index: op_idx,
                            context: "GlobalNorm src0/dst partial overlap",
                        });
                    }
                    let m = op.m as usize;
                    let k = op.k as usize;
                    let mk = checked_mul(m, k, op_idx, "GlobalNorm m*k")?;
                    check_len("GlobalNorm src0", mk, src0.len)?;
                    check_len("GlobalNorm dst", mk, dst.len)?;
                    let aoff = u64_to_usize_checked(op.aux_off, ab.len(), op_idx, "GlobalNorm aux_off")?;
                    let k_bytes = checked_mul(k, 4, op_idx, "GlobalNorm k*4")?;
                    let inv_std_off = checked_add(aoff, k_bytes, op_idx, "GlobalNorm inv_std_off")?;
                    let mean = read_f32_vec(ab, aoff, k, op_idx, "mean")?;
                    let inv_std = read_f32_vec(ab, inv_std_off, k, op_idx, "inv_std")?;
                    ops.push(CompiledOp::GlobalNorm {
                        src0,
                        dst,
                        m,
                        k,
                        mean,
                        inv_std,
                    });
                }
                OpCode::DepthwiseConv1d => {
                    let src0 = get_tensor(&tensor_slots, op.src0, op_idx)?;
                    let dst = get_tensor(&tensor_slots, op.dst, op_idx)?;
                    if src0.start != dst.start && ranges_overlap(src0.start, src0.len, dst.start, dst.len) {
                        return Err(RuntimeError::OverlappingRange {
                            op_index: op_idx,
                            context: "DepthwiseConv1d src0/dst partial overlap",
                        });
                    }
                    let sid = get_state_idx(&state_slots, op.state_slot, op_idx)?;
                    let st = &state_slots[sid];
                    let m_in = op.param0 as usize;
                    let m_out = op.m as usize;
                    let channels = op.k as usize;
                    let k_h = op.k_h as usize;
                    let s_h = op.s_h as usize;
                    if s_h == 0 || k_h == 0 || st.cols != channels {
                        return Err(RuntimeError::ShapeMismatch {
                            context: "DepthwiseConv1d geometry",
                            expected: channels,
                            actual: st.cols,
                        });
                    }
                    let st_elems = st
                        .rows
                        .checked_mul(st.cols)
                        .ok_or(RuntimeError::ArithmeticOverflow {
                            op_index: op_idx,
                            context: "DepthwiseConv1d state rows*cols",
                        })?;
                    if st.len < st_elems {
                        return Err(RuntimeError::ShapeMismatch {
                            context: "DepthwiseConv1d state capacity",
                            expected: st_elems,
                            actual: st.len,
                        });
                    }
                    let total_t = st.rows.checked_add(m_in).ok_or(RuntimeError::ArithmeticOverflow {
                        op_index: op_idx,
                        context: "DepthwiseConv1d rows+m_in",
                    })?;
                    if total_t < k_h {
                        return Err(RuntimeError::ShapeMismatch {
                            context: "DepthwiseConv1d total_t < k_h",
                            expected: k_h,
                            actual: total_t,
                        });
                    }
                    let expected_out = (total_t - k_h) / s_h + 1;
                    check_len("DepthwiseConv1d m_out", expected_out, m_out)?;
                    let in_elems = checked_mul(m_in, channels, op_idx, "DepthwiseConv1d m_in*c")?;
                    let out_elems = checked_mul(m_out, channels, op_idx, "DepthwiseConv1d m_out*c")?;
                    let ker_elems = checked_mul(k_h, channels, op_idx, "DepthwiseConv1d k_h*c")?;
                    check_len("DepthwiseConv1d src0", in_elems, src0.len)?;
                    check_len("DepthwiseConv1d dst", out_elems, dst.len)?;
                    if src0.start == dst.start {
                        max_res_copy = max_res_copy.max(src0.len);
                    }
                    let aoff =
                        u64_to_usize_checked(op.aux_off, ab.len(), op_idx, "DepthwiseConv1d aux_off")?;
                    let kernel = read_f32_vec(ab, aoff, ker_elems, op_idx, "dw_kernel")?;
                    ops.push(CompiledOp::DepthwiseConv1d {
                        src0,
                        dst,
                        state_slot: sid,
                        m_in,
                        channels,
                        k_h,
                        s_h,
                        relu: op.has_relu(),
                        kernel,
                    });
                }
                OpCode::HybridGemmFused => {
                    let src0 = get_tensor(&tensor_slots, op.src0, op_idx)?;
                    let dst = get_tensor(&tensor_slots, op.dst, op_idx)?;
                    let m = op.m as usize;
                    let k = op.k as usize;
                    let n = op.n as usize;
                    let mk = checked_mul(m, k, op_idx, "HybridGemmFused m*k")?;
                    let mn = checked_mul(m, n, op_idx, "HybridGemmFused m*n")?;
                    let qdt = DType::from_u8(op.quant_dtype)?;
                    let is_i16 = match qdt {
                        DType::I8 => {
                            if panel_k_step != PANEL_K_STEP_I8 {
                                return Err(RuntimeError::InvalidPanelGeometry {
                                    expected_nr: PANEL_NR,
                                    expected_k_step: PANEL_K_STEP_I8,
                                    actual_nr: panel_nr,
                                    actual_k_step: panel_k_step,
                                });
                            }
                            false
                        }
                        DType::I16 => {
                            if panel_k_step != PANEL_K_STEP_I16 || op.has_dnnrt_qmat() {
                                return Err(RuntimeError::UnsupportedDType {
                                    context: "HybridGemmFused",
                                    dtype: op.quant_dtype,
                                });
                            }
                            true
                        }
                        _ => {
                            return Err(RuntimeError::UnsupportedDType {
                                context: "HybridGemmFused",
                                dtype: op.quant_dtype,
                            });
                        }
                    };
                    let src1 = if op.has_residual() && op.src1 != NO_TENSOR {
                        let s1 = get_tensor(&tensor_slots, op.src1, op_idx)?;
                        check_len("HybridGemmFused src1", mn, s1.len)?;
                        if s1.start != dst.start
                            && ranges_overlap(s1.start, s1.len, dst.start, dst.len)
                        {
                            return Err(RuntimeError::OverlappingRange {
                                op_index: op_idx,
                                context: "HybridGemmFused src1/dst partial overlap",
                            });
                        }
                        if s1.start == dst.start {
                            max_res_copy = max_res_copy.max(s1.len);
                        }
                        Some(s1)
                    } else {
                        None
                    };
                    check_len("HybridGemmFused src0", mk, src0.len)?;
                    check_len("HybridGemmFused dst", mn, dst.len)?;
                    let (w_start, w_len) = if is_i16 {
                        stage_packed_i16(
                            wb,
                            op.weight_off,
                            n,
                            k,
                            panel_nr,
                            PANEL_K_STEP_I16,
                            op_idx,
                            &mut weights_i16,
                            &mut weight_i16_cursor,
                        )?
                    } else {
                        stage_packed_i8(
                            wb,
                            op.weight_off,
                            n,
                            k,
                            panel_nr,
                            PANEL_K_STEP_I8,
                            op_idx,
                            &mut weights_i8,
                            &mut weight_i8_cursor,
                        )?
                    };
                    let meta = if op.has_dnnrt_qmat() {
                        if (src0.start != dst.start || m > 1)
                            && ranges_overlap(src0.start, src0.len, dst.start, dst.len)
                        {
                            return Err(RuntimeError::OverlappingRange {
                                op_index: op_idx,
                                context: "HybridGemmFused(dnnrt) src0/dst overlap",
                            });
                        }
                        max_q_a = max_q_a.max(k);
                        if src1.is_some() {
                            max_res_copy = max_res_copy.max(mn);
                        }
                        GemmMeta::Dnnrt(read_dnnrt_meta(wb, op.meta_off, n, panel_nr, op_idx)?)
                    } else {
                        if is_i16 {
                            max_q_a_i16 = max_q_a_i16.max(mk);
                        } else {
                            max_q_a = max_q_a.max(mk);
                        }
                        max_m = max_m.max(m);
                        GemmMeta::Cpunk(read_cpunk_meta(wb, op.meta_off, n, panel_nr, op_idx)?)
                    };
                    ops.push(CompiledOp::HybridGemmFused {
                        src0,
                        src1,
                        dst,
                        m,
                        k,
                        n,
                        is_i16,
                        epilogue_flags: op.epilogue_flags,
                        w_start,
                        w_len,
                        meta,
                    });
                }
                OpCode::HybridConv2dFused => {
                    let src0 = get_tensor(&tensor_slots, op.src0, op_idx)?;
                    let dst = get_tensor(&tensor_slots, op.dst, op_idx)?;
                    if ranges_overlap(src0.start, src0.len, dst.start, dst.len) {
                        return Err(RuntimeError::OverlappingRange {
                            op_index: op_idx,
                            context: "HybridConv2dFused src0/dst overlap",
                        });
                    }
                    let c_in = (op.param0 & 0xFFFF) as usize;
                    let h_in = ((op.param0 >> 16) & 0xFFFF) as usize;
                    let w_in = (op.param1 & 0xFFFF) as usize;
                    let h_out = ((op.param1 >> 16) & 0xFFFF) as usize;
                    let w_out = (op.reserved2 & 0xFFFF) as usize;
                    let h_state = ((op.reserved2 >> 16) & 0xFFFF) as usize;
                    let k_h = op.k_h as usize;
                    let k_w = op.k_w as usize;
                    let s_h = op.s_h as usize;
                    let s_w = op.s_w as usize;
                    let m = op.m as usize;
                    let k = op.k as usize;
                    let c_out = op.n as usize;
                    if c_in == 0
                        || c_out == 0
                        || h_in == 0
                        || w_in == 0
                        || h_out == 0
                        || w_out == 0
                        || k_h == 0
                        || k_w == 0
                        || s_h == 0
                        || s_w == 0
                    {
                        return Err(RuntimeError::ShapeMismatch {
                            context: "HybridConv2dFused zero dimension",
                            expected: 1,
                            actual: 0,
                        });
                    }
                    let hw_out = checked_mul(h_out, w_out, op_idx, "Conv2d h_out*w_out")?;
                    let kk = checked_mul(k_h, k_w, op_idx, "Conv2d k_h*k_w")?;
                    let ck = checked_mul(c_in, kk, op_idx, "Conv2d c_in*k_h*k_w")?;
                    check_len("HybridConv2dFused m", hw_out, m)?;
                    check_len("HybridConv2dFused k", ck, k)?;
                    let h_tot = checked_add(h_state, h_in, op_idx, "Conv2d h_state+h_in")?;
                    if h_tot < k_h || w_in < k_w {
                        return Err(RuntimeError::ShapeMismatch {
                            context: "HybridConv2dFused kernel exceeds input",
                            expected: k_h,
                            actual: h_tot,
                        });
                    }
                    check_len("HybridConv2dFused h_out", (h_tot - k_h) / s_h + 1, h_out)?;
                    check_len("HybridConv2dFused w_out", (w_in - k_w) / s_w + 1, w_out)?;
                    let in_hw = checked_mul(h_in, w_in, op_idx, "Conv2d h_in*w_in")?;
                    let in_elems = checked_mul(c_in, in_hw, op_idx, "Conv2d src0")?;
                    let out_elems = checked_mul(c_out, hw_out, op_idx, "Conv2d dst")?;
                    check_len("HybridConv2dFused src0", in_elems, src0.len)?;
                    check_len("HybridConv2dFused dst", out_elems, dst.len)?;

                    let state_slot = if op.state_slot != NO_STATE {
                        let sid = get_state_idx(&state_slots, op.state_slot, op_idx)?;
                        let st = &state_slots[sid];
                        let st_hw = checked_mul(h_state, w_in, op_idx, "Conv2d h_state*w_in")?;
                        let st_elems = checked_mul(c_in, st_hw, op_idx, "Conv2d state elems")?;
                        if st.rows != c_in || st.cols != st_hw || st.len < st_elems {
                            return Err(RuntimeError::ShapeMismatch {
                                context: "HybridConv2dFused state geometry",
                                expected: st_elems,
                                actual: st.len,
                            });
                        }
                        Some(sid)
                    } else {
                        check_len("HybridConv2dFused stateless h_state", 0, h_state)?;
                        None
                    };

                    let qdt = DType::from_u8(op.quant_dtype)?;
                    let is_i16 = match qdt {
                        DType::I8 if panel_k_step == PANEL_K_STEP_I8 => false,
                        DType::I16 if panel_k_step == PANEL_K_STEP_I16 => true,
                        _ => {
                            return Err(RuntimeError::UnsupportedDType {
                                context: "HybridConv2dFused",
                                dtype: op.quant_dtype,
                            });
                        }
                    };
                    let (w_start, w_len) = if is_i16 {
                        stage_packed_i16(
                            wb,
                            op.weight_off,
                            c_out,
                            k,
                            panel_nr,
                            PANEL_K_STEP_I16,
                            op_idx,
                            &mut weights_i16,
                            &mut weight_i16_cursor,
                        )?
                    } else {
                        stage_packed_i8(
                            wb,
                            op.weight_off,
                            c_out,
                            k,
                            panel_nr,
                            PANEL_K_STEP_I8,
                            op_idx,
                            &mut weights_i8,
                            &mut weight_i8_cursor,
                        )?
                    };
                    let meta = read_cpunk_meta(wb, op.meta_off, c_out, panel_nr, op_idx)?;
                    let post_bias = if op.aux_off != NO_OFFSET {
                        let aoff = u64_to_usize_checked(
                            op.aux_off,
                            ab.len(),
                            op_idx,
                            "HybridConv2dFused aux_off",
                        )?;
                        read_f32_vec(ab, aoff, c_out, op_idx, "conv2d_post_bias")?
                    } else {
                        Vec::new()
                    };
                    let mk = checked_mul(m, k, op_idx, "Conv2d m*k")?;
                    max_im2col = max_im2col.max(mk);
                    max_conv_out = max_conv_out.max(out_elems);
                    if is_i16 {
                        max_q_a_i16 = max_q_a_i16.max(mk);
                    } else {
                        max_q_a = max_q_a.max(mk);
                    }
                    max_m = max_m.max(m);
                    if op.epilogue_flags & EPILOGUE_SOFTMAX != 0 && m > 1 {
                        max_res_copy = max_res_copy.max(c_out);
                    }

                    ops.push(CompiledOp::HybridConv2dFused {
                        src0,
                        dst,
                        state_slot,
                        c_in,
                        h_in,
                        w_in,
                        h_state,
                        c_out,
                        h_out,
                        w_out,
                        k_h,
                        k_w,
                        s_h,
                        s_w,
                        is_i16,
                        epilogue_flags: op.epilogue_flags,
                        w_start,
                        w_len,
                        meta,
                        post_bias,
                    });
                }
                OpCode::MaxPool1d => {
                    let src0 = get_tensor(&tensor_slots, op.src0, op_idx)?;
                    let dst = get_tensor(&tensor_slots, op.dst, op_idx)?;
                    if src0.start != dst.start && ranges_overlap(src0.start, src0.len, dst.start, dst.len) {
                        return Err(RuntimeError::OverlappingRange {
                            op_index: op_idx,
                            context: "MaxPool1d src0/dst partial overlap",
                        });
                    }
                    let m_in = op.param0 as usize;
                    let m_out = op.m as usize;
                    let channels = op.k as usize;
                    let k_h = op.k_h as usize;
                    let s_h = op.s_h as usize;
                    if k_h == 0 || s_h == 0 {
                        return Err(RuntimeError::ShapeMismatch {
                            context: "MaxPool1d k_h/s_h must be > 0",
                            expected: 1,
                            actual: 0,
                        });
                    }
                    let in_elems = checked_mul(m_in, channels, op_idx, "MaxPool1d m_in*c")?;
                    let out_elems = checked_mul(m_out, channels, op_idx, "MaxPool1d m_out*c")?;
                    check_len("MaxPool1d src0", in_elems, src0.len)?;
                    check_len("MaxPool1d dst", out_elems, dst.len)?;
                    if m_out > 0 {
                        let win_end = checked_mul(m_out - 1, s_h, op_idx, "MaxPool1d (m_out-1)*s_h")
                            .and_then(|v| checked_add(v, k_h, op_idx, "MaxPool1d win_end"))?;
                        if win_end > m_in {
                            return Err(RuntimeError::ShapeMismatch {
                                context: "MaxPool1d window exceeds m_in",
                                expected: m_in,
                                actual: win_end,
                            });
                        }
                    }
                    if src0.start == dst.start {
                        max_res_copy = max_res_copy.max(src0.len);
                    }
                    ops.push(CompiledOp::MaxPool1d {
                        src0,
                        dst,
                        m_out,
                        channels,
                        k_h,
                        s_h,
                    });
                }
                OpCode::MaxPool2d => {
                    let src0 = get_tensor(&tensor_slots, op.src0, op_idx)?;
                    let dst = get_tensor(&tensor_slots, op.dst, op_idx)?;
                    if ranges_overlap(src0.start, src0.len, dst.start, dst.len) {
                        return Err(RuntimeError::OverlappingRange {
                            op_index: op_idx,
                            context: "MaxPool2d src0/dst overlap",
                        });
                    }
                    let channels = op.k as usize;
                    let h_in = (op.param0 & 0xFFFF) as usize;
                    let w_in = ((op.param0 >> 16) & 0xFFFF) as usize;
                    let h_out = (op.param1 & 0xFFFF) as usize;
                    let w_out = ((op.param1 >> 16) & 0xFFFF) as usize;
                    let k_h = op.k_h as usize;
                    let k_w = op.k_w as usize;
                    let s_h = op.s_h as usize;
                    let s_w = op.s_w as usize;
                    if channels == 0 || k_h == 0 || k_w == 0 || s_h == 0 || s_w == 0 {
                        return Err(RuntimeError::ShapeMismatch {
                            context: "MaxPool2d zero geometry",
                            expected: 1,
                            actual: 0,
                        });
                    }
                    let hw_in = checked_mul(h_in, w_in, op_idx, "MaxPool2d h_in*w_in")?;
                    let hw_out = checked_mul(h_out, w_out, op_idx, "MaxPool2d h_out*w_out")?;
                    check_len("MaxPool2d m", hw_out, op.m as usize)?;
                    check_len("MaxPool2d src0", checked_mul(channels, hw_in, op_idx, "MaxPool2d src0")?, src0.len)?;
                    check_len("MaxPool2d dst", checked_mul(channels, hw_out, op_idx, "MaxPool2d dst")?, dst.len)?;
                    if h_out > 0 {
                        let eh = checked_mul(h_out - 1, s_h, op_idx, "MaxPool2d eh")
                            .and_then(|v| checked_add(v, k_h, op_idx, "MaxPool2d eh+k_h"))?;
                        if eh > h_in {
                            return Err(RuntimeError::ShapeMismatch {
                                context: "MaxPool2d H window exceeds h_in",
                                expected: h_in,
                                actual: eh,
                            });
                        }
                    }
                    if w_out > 0 {
                        let ew = checked_mul(w_out - 1, s_w, op_idx, "MaxPool2d ew")
                            .and_then(|v| checked_add(v, k_w, op_idx, "MaxPool2d ew+k_w"))?;
                        if ew > w_in {
                            return Err(RuntimeError::ShapeMismatch {
                                context: "MaxPool2d W window exceeds w_in",
                                expected: w_in,
                                actual: ew,
                            });
                        }
                    }
                    ops.push(CompiledOp::MaxPool2d {
                        src0,
                        dst,
                        channels,
                        h_in,
                        w_in,
                        h_out,
                        w_out,
                        k_h,
                        k_w,
                        s_h,
                        s_w,
                    });
                }
                OpCode::LstmStepFused => {
                    let src0 = get_tensor(&tensor_slots, op.src0, op_idx)?;
                    let dst = get_tensor(&tensor_slots, op.dst, op_idx)?;
                    if DType::from_u8(op.quant_dtype)? != DType::I8
                        || panel_k_step != PANEL_K_STEP_I8
                    {
                        return Err(RuntimeError::UnsupportedDType {
                            context: "LstmStepFused",
                            dtype: op.quant_dtype,
                        });
                    }
                    let gates_tid = u16::try_from(op.param1).map_err(|_| {
                        RuntimeError::InvalidTensorId {
                            op_index: op_idx,
                            tensor_id: NO_TENSOR,
                        }
                    })?;
                    let gates_scratch = get_tensor(&tensor_slots, gates_tid, op_idx)?;
                    let h_slot = get_state_idx(&state_slots, op.state_slot, op_idx)?;
                    let c_raw = state_slots[h_slot].pair_id;
                    if c_raw == NO_STATE as u32
                        || c_raw as usize >= state_slots.len()
                        || c_raw as usize == h_slot
                    {
                        return Err(RuntimeError::InvalidStateSlot {
                            op_index: op_idx,
                            state_slot: c_raw as u16,
                        });
                    }
                    let c_slot = c_raw as usize;
                    if ranges_overlap(
                        state_slots[h_slot].start,
                        state_slots[h_slot].len,
                        state_slots[c_slot].start,
                        state_slots[c_slot].len,
                    ) {
                        return Err(RuntimeError::OverlappingRange {
                            op_index: op_idx,
                            context: "LstmStepFused h_slot/c_slot overlap",
                        });
                    }
                    let inp_d = op.k as usize;
                    let h_dim = op.param0 as usize;
                    let n_gates = op.n as usize;
                    let expected_gates = checked_mul(4, h_dim, op_idx, "LstmStepFused 4*h_dim")?;
                    check_len("LstmStepFused n_gates", expected_gates, n_gates)?;
                    check_len("LstmStepFused src0", inp_d, src0.len)?;
                    check_len("LstmStepFused dst", h_dim, dst.len)?;
                    if gates_scratch.len < n_gates {
                        return Err(RuntimeError::ShapeMismatch {
                            context: "LstmStepFused gates_scratch",
                            expected: n_gates,
                            actual: gates_scratch.len,
                        });
                    }
                    if ranges_overlap(gates_scratch.start, n_gates, dst.start, dst.len) {
                        return Err(RuntimeError::OverlappingRange {
                            op_index: op_idx,
                            context: "LstmStepFused gates_scratch/dst overlap",
                        });
                    }
                    check_len("LstmStepFused h_state", h_dim, state_slots[h_slot].len)?;
                    check_len("LstmStepFused c_state", h_dim, state_slots[c_slot].len)?;
                    let aoff = u64_to_usize_checked(op.aux_off, ab.len(), op_idx, "lstm aux_off")?;
                    let wr_m_ptr_off = checked_add(aoff, 8, op_idx, "wr_meta_off ptr")?;
                    let wr_w_off = read_u64_le(ab, aoff, op_idx, "wr_weight_off")?;
                    let wr_m_off = read_u64_le(ab, wr_m_ptr_off, op_idx, "wr_meta_off")?;

                    let (wx_start, wx_len) = stage_packed_i8(
                        wb,
                        op.weight_off,
                        n_gates,
                        inp_d,
                        panel_nr,
                        PANEL_K_STEP_I8,
                        op_idx,
                        &mut weights_i8,
                        &mut weight_i8_cursor,
                    )?;
                    let (wr_start, wr_len) = stage_packed_i8(
                        wb,
                        wr_w_off,
                        n_gates,
                        h_dim,
                        panel_nr,
                        PANEL_K_STEP_I8,
                        op_idx,
                        &mut weights_i8,
                        &mut weight_i8_cursor,
                    )?;
                    let (wx_meta, wr_meta) = if op.has_dnnrt_qmat() {
                        (
                            GemmMeta::Dnnrt(read_dnnrt_meta(wb, op.meta_off, n_gates, panel_nr, op_idx)?),
                            GemmMeta::Dnnrt(read_dnnrt_meta(wb, wr_m_off, n_gates, panel_nr, op_idx)?),
                        )
                    } else {
                        max_m = max_m.max(1);
                        (
                            GemmMeta::Cpunk(read_cpunk_meta(wb, op.meta_off, n_gates, panel_nr, op_idx)?),
                            GemmMeta::Cpunk(read_cpunk_meta(wb, wr_m_off, n_gates, panel_nr, op_idx)?),
                        )
                    };
                    lstm_wr_metas.push(wr_meta);

                    max_q_a = max_q_a.max(inp_d).max(h_dim);
                    max_lstm_n = max_lstm_n.max(n_gates);
                    ops.push(CompiledOp::LstmStepFused {
                        src0,
                        dst,
                        gates_scratch,
                        h_slot,
                        c_slot,
                        inp_d,
                        n_gates,
                        gifo_order: op.epilogue_flags & EPILOGUE_GATE_GIFO != 0,
                        wx_start,
                        wx_len,
                        wx_meta,
                        wr_start,
                        wr_len,
                    });
                }
                OpCode::AffineF32 => {
                    let src0 = get_tensor(&tensor_slots, op.src0, op_idx)?;
                    let dst = get_tensor(&tensor_slots, op.dst, op_idx)?;
                    let m = op.m as usize;
                    let k = op.k as usize;
                    let n = op.n as usize;
                    let col_off = op.param0 as usize;
                    let mk = checked_mul(m, k, op_idx, "AffineF32 m*k")?;
                    let mn = checked_mul(m, n, op_idx, "AffineF32 m*n")?;
                    let nk = checked_mul(n, k, op_idx, "AffineF32 n*k")?;
                    check_len("AffineF32 src0", mk, src0.len)?;
                    let dst_end = checked_add(col_off, mn, op_idx, "AffineF32 col_off+m*n")?;
                    if dst_end > dst.len {
                        return Err(RuntimeError::ShapeMismatch {
                            context: "AffineF32 dst range",
                            expected: dst_end,
                            actual: dst.len,
                        });
                    }
                    let dst_sub_start = checked_add(dst.start, col_off, op_idx, "AffineF32 dst sub")?;
                    if src0.start != dst.start
                        && ranges_overlap(src0.start, src0.len, dst_sub_start, mn)
                    {
                        return Err(RuntimeError::OverlappingRange {
                            op_index: op_idx,
                            context: "AffineF32 src0/dst partial overlap",
                        });
                    }
                    let aoff =
                        u64_to_usize_checked(op.aux_off, ab.len(), op_idx, "AffineF32 aux_off")?;
                    let w_bytes = checked_mul(nk, 4, op_idx, "AffineF32 w_bytes")?;
                    let b_off = checked_add(aoff, w_bytes, op_idx, "AffineF32 b_off")?;
                    let w = read_f32_vec(ab, aoff, nk, op_idx, "affine_w")?;
                    let b = read_f32_vec(ab, b_off, n, op_idx, "affine_b")?;
                    if src0.start == dst.start {
                        max_res_copy = max_res_copy.max(src0.len);
                    }
                    ops.push(CompiledOp::AffineF32 {
                        src0,
                        dst,
                        m,
                        k,
                        n,
                        col_off,
                        w,
                        b,
                    });
                }
                OpCode::ElementwiseAct => {
                    let src0 = get_tensor(&tensor_slots, op.src0, op_idx)?;
                    let dst = get_tensor(&tensor_slots, op.dst, op_idx)?;
                    if src0.start != dst.start && ranges_overlap(src0.start, src0.len, dst.start, dst.len) {
                        return Err(RuntimeError::OverlappingRange {
                            op_index: op_idx,
                            context: "ElementwiseAct src0/dst partial overlap",
                        });
                    }
                    let act = ActKind::from_u32(op.param0)?;
                    let m = op.m as usize;
                    let k = op.k as usize;
                    let n = op.n as usize;
                    let mk = checked_mul(m, k, op_idx, "ElementwiseAct m*k")?;
                    let mn = checked_mul(m, n, op_idx, "ElementwiseAct m*n")?;
                    check_len("ElementwiseAct src0", mk, src0.len)?;
                    check_len("ElementwiseAct k==n", k, n)?;
                    if act == ActKind::ReduceMax {
                        check_len("ElementwiseAct ReduceMax dst", n, dst.len)?;
                        if src0.start == dst.start {
                            max_res_copy = max_res_copy.max(src0.len);
                        }
                    } else {
                        check_len("ElementwiseAct dst", mn, dst.len)?;
                    }
                    ops.push(CompiledOp::ElementwiseAct {
                        src0,
                        dst,
                        m,
                        k,
                        n,
                        act,
                    });
                }
                OpCode::SelectorAlias => {
                    let src0 = get_tensor(&tensor_slots, op.src0, op_idx)?;
                    let dst = get_tensor(&tensor_slots, op.dst, op_idx)?;
                    if src0.start != dst.start && ranges_overlap(src0.start, src0.len, dst.start, dst.len) {
                        return Err(RuntimeError::OverlappingRange {
                            op_index: op_idx,
                            context: "SelectorAlias src0/dst partial overlap",
                        });
                    }
                    let n = op.n as usize;
                    if n > dst.len {
                        return Err(RuntimeError::ShapeMismatch {
                            context: "SelectorAlias dst",
                            expected: n,
                            actual: dst.len,
                        });
                    }
                    let aoff =
                        u64_to_usize_checked(op.aux_off, ab.len(), op_idx, "SelectorAlias aux_off")?;
                    let idxs_u32 = read_u32_vec(ab, aoff, n, op_idx, "selector_idxs")?;
                    let mut indices = Vec::with_capacity(n);
                    for idx in idxs_u32 {
                        let iu = idx as usize;
                        if iu >= src0.len {
                            return Err(RuntimeError::ShapeMismatch {
                                context: "SelectorAlias index out of bounds",
                                expected: src0.len,
                                actual: iu,
                            });
                        }
                        indices.push(iu);
                    }
                    if src0.start == dst.start {
                        max_res_copy = max_res_copy.max(src0.len);
                    }
                    ops.push(CompiledOp::SelectorAlias { src0, dst, indices });
                }
                OpCode::SliceCopy => {
                    let src0 = get_tensor(&tensor_slots, op.src0, op_idx)?;
                    let dst = get_tensor(&tensor_slots, op.dst, op_idx)?;
                    let src_off = op.param0 as usize;
                    let dst_off = op.param1 as usize;
                    let count = if op.m > 0 && op.n > 0 {
                        checked_mul(op.m as usize, op.n as usize, op_idx, "SliceCopy m*n")?
                    } else {
                        src0.len
                            .saturating_sub(src_off)
                            .min(dst.len.saturating_sub(dst_off))
                    };
                    let src_end = checked_add(src_off, count, op_idx, "SliceCopy src_off+count")?;
                    let dst_end = checked_add(dst_off, count, op_idx, "SliceCopy dst_off+count")?;
                    if src_end > src0.len || dst_end > dst.len {
                        return Err(RuntimeError::ShapeMismatch {
                            context: "SliceCopy range",
                            expected: count,
                            actual: src0
                                .len
                                .saturating_sub(src_off)
                                .min(dst.len.saturating_sub(dst_off)),
                        });
                    }
                    let sr_start = checked_add(src0.start, src_off, op_idx, "SliceCopy sr_start")?;
                    let dr_start = checked_add(dst.start, dst_off, op_idx, "SliceCopy dr_start")?;
                    if src0.start != dst.start && ranges_overlap(sr_start, count, dr_start, count) {
                        return Err(RuntimeError::OverlappingRange {
                            op_index: op_idx,
                            context: "SliceCopy src0/dst partial overlap",
                        });
                    }
                    if src0.start == dst.start {
                        max_res_copy = max_res_copy.max(count);
                    }
                    ops.push(CompiledOp::SliceCopy {
                        src0,
                        dst,
                        src_off,
                        dst_off,
                        count,
                    });
                }
            }
        }

        debug_assert_eq!(weight_i8_cursor, weights_i8.len());
        debug_assert_eq!(weight_i16_cursor, weights_i16.len());

        let arena_f32_len = (header.peak_arena_bytes as usize).div_ceil(4);
        let state_f32_len = (header.state_bank_bytes as usize).div_ceil(4);
        let ring_heads = vec![0usize; state_slots.len()];

        let branch_major_plan =
            detect_branch_major_plan(&inputs, &outputs, &ops, &state_slots, &header);
        let (h0_buf_len, cat_buf_len) = match &branch_major_plan {
            Some(p) => (p.max_batch_t * p.h0_dim, p.max_batch_t * p.cat_dim),
            None => (0, 0),
        };

        let mut session = Self {
            backend,
            header,
            metadata_json,
            metadata,
            primed_state_init: ene.primed_state_init().to_vec(),
            state_slots,
            weights_i8,
            weights_i16,
            arena: AlignedBuf::zeroed(arena_f32_len),
            state_bank: AlignedBuf::zeroed(state_f32_len),
            ring_heads,
            inputs,
            outputs,
            ops,
            q_a_buf: vec![0i8; max_q_a],
            q_a_i16_buf: vec![0i16; max_q_a_i16],
            cpunk_params_buf: vec![
                CpunkQuantParams {
                    scale: 1.0,
                    zp: 0,
                    sum_a: 0,
                };
                max_m
            ],
            lstm_gx_buf: vec![0.0_f32; max_lstm_n],
            res_copy_buf: vec![0.0_f32; max_res_copy],
            im2col_buf: vec![0.0_f32; max_im2col],
            conv_out_buf: vec![0.0_f32; max_conv_out],
            lstm_wr_metas,
            branch_major_plan,
            branch_major_h0_buf: vec![0.0_f32; h0_buf_len],
            branch_major_cat_buf: vec![0.0_f32; cat_buf_len],
        };
        session.reset_state();
        Ok(session)
    }

    #[inline]
    pub fn backend(&self) -> &B {
        &self.backend
    }

    #[inline]
    pub fn backend_name(&self) -> &'static str {
        self.backend.name()
    }

    #[inline]
    pub fn header(&self) -> &EneHeader {
        &self.header
    }

    #[inline]
    pub fn metadata_json(&self) -> Option<&str> {
        self.metadata_json.as_deref()
    }

    #[inline]
    pub fn metadata(&self) -> Option<&JsonValue> {
        self.metadata.as_ref()
    }

    #[inline]
    pub fn input_count(&self) -> usize {
        self.inputs.len()
    }

    #[inline]
    pub fn output_count(&self) -> usize {
        self.outputs.len()
    }

    #[inline]
    pub fn input_len(&self, idx: usize) -> usize {
        self.inputs[idx].slot.len
    }

    #[inline]
    pub fn output_len(&self, idx: usize) -> usize {
        self.outputs[idx].slot.len
    }

    #[inline]
    pub fn input_entry(&self, idx: usize) -> &IoEntry {
        &self.inputs[idx].entry
    }

    #[inline]
    pub fn output_entry(&self, idx: usize) -> &IoEntry {
        &self.outputs[idx].entry
    }

    #[inline]
    pub fn input_tensor_id(&self, idx: usize) -> usize {
        self.inputs[idx].tensor_id
    }

    #[inline]
    pub fn output_tensor_id(&self, idx: usize) -> usize {
        self.outputs[idx].tensor_id
    }

    #[inline]
    pub fn arena_bytes(&self) -> usize {
        self.header.peak_arena_bytes as usize
    }

    #[inline]
    pub fn state_bank_bytes(&self) -> usize {
        self.header.state_bank_bytes as usize
    }

    #[inline]
    pub fn arena_ptr(&self) -> *const f32 {
        self.arena.as_slice().as_ptr()
    }

    #[inline]
    pub fn state_bank_ptr(&self) -> *const f32 {
        self.state_bank.as_slice().as_ptr()
    }

    /// Zeroes arena and state bank, resets ring-buffer cursors, and restores primed state slots.
    pub fn reset_state(&mut self) {
        self.arena.zero_fill();
        self.state_bank.zero_fill();
        self.ring_heads.fill(0);
        let init_blob = &self.primed_state_init;
        for st in &self.state_slots {
            if st.init_blob_offset != NO_INIT_BLOB {
                let start_b = st.init_blob_offset as usize;
                let end_b = start_b.saturating_add(st.byte_len);
                if end_b <= init_blob.len() {
                    let dst = &mut self.state_bank[st.range()];
                    for (d, chunk) in dst.iter_mut().zip(init_blob[start_b..end_b].chunks_exact(4)) {
                        *d = f32::from_le_bytes([chunk[0], chunk[1], chunk[2], chunk[3]]);
                    }
                }
            }
        }
    }

    /// Returns the output tensor slice for output index `idx` populated by the most recent `step()`.
    #[inline]
    pub fn output(&self, idx: usize) -> &[f32] {
        let slot = self.outputs[idx].slot;
        &self.arena[slot.range()]
    }

    /// Executes one streaming step with **zero heap allocations**.
    pub fn step(&mut self, inputs: &[&[f32]]) -> Result<(), RuntimeError> {
        if inputs.len() != self.inputs.len() {
            return Err(RuntimeError::InputCountMismatch {
                expected: self.inputs.len(),
                actual: inputs.len(),
            });
        }
        for (i, (binding, &src)) in self.inputs.iter().zip(inputs.iter()).enumerate() {
            if src.len() != binding.slot.len {
                return Err(RuntimeError::InputLenMismatch {
                    index: i,
                    expected: binding.slot.len,
                    actual: src.len(),
                });
            }
            self.arena[binding.slot.range()].copy_from_slice(src);
        }

        let backend = &self.backend;
        let weights = &self.weights_i8;
        let weights_i16 = &self.weights_i16;
        let arena = self.arena.as_mut_slice();
        let state_bank = self.state_bank.as_mut_slice();
        let ring_heads = &mut self.ring_heads;
        let q_a_buf = &mut self.q_a_buf;
        let q_a_i16_buf = &mut self.q_a_i16_buf;
        let cpunk_params_buf = &mut self.cpunk_params_buf;
        let lstm_gx_buf = &mut self.lstm_gx_buf;
        let res_copy_buf = &mut self.res_copy_buf;
        let im2col_buf = &mut self.im2col_buf;
        let conv_out_buf = &mut self.conv_out_buf;
        let mut lstm_idx = 0usize;

        for op in &self.ops {
            match op {
                CompiledOp::GlobalNorm {
                    src0,
                    dst,
                    m,
                    k,
                    mean,
                    inv_std,
                } => {
                    if src0.start == dst.start {
                        let buf = &mut arena[dst.range()];
                        for r in 0..*m {
                            let row = &mut buf[r * k..(r + 1) * k];
                            for c in 0..*k {
                                row[c] = (row[c] - mean[c]) * inv_std[c];
                            }
                        }
                    } else {
                        let (src_s, dst_s) = slice_pair_ref_mut(arena, src0.range(), dst.range());
                        for r in 0..*m {
                            let sr = &src_s[r * k..(r + 1) * k];
                            let dr = &mut dst_s[r * k..(r + 1) * k];
                            for c in 0..*k {
                                dr[c] = (sr[c] - mean[c]) * inv_std[c];
                            }
                        }
                    }
                }
                CompiledOp::DepthwiseConv1d {
                    src0,
                    dst,
                    state_slot,
                    m_in,
                    channels,
                    k_h,
                    s_h,
                    relu,
                    kernel,
                } => {
                    let st = &self.state_slots[*state_slot];
                    let state_slice = &mut state_bank[st.range()];
                    let head = &mut ring_heads[*state_slot];
                    if src0.start == dst.start {
                        let tmp = &mut res_copy_buf[..src0.len];
                        tmp.copy_from_slice(&arena[src0.range()]);
                        backend.depthwise_conv1d_f32(
                            state_slice,
                            head,
                            st.rows,
                            *channels,
                            tmp,
                            *m_in,
                            kernel,
                            *k_h,
                            *s_h,
                            *relu,
                            &mut arena[dst.range()],
                        );
                    } else {
                        let (src_s, dst_s) = slice_pair_ref_mut(arena, src0.range(), dst.range());
                        backend.depthwise_conv1d_f32(
                            state_slice,
                            head,
                            st.rows,
                            *channels,
                            src_s,
                            *m_in,
                            kernel,
                            *k_h,
                            *s_h,
                            *relu,
                            dst_s,
                        );
                    }
                }
                CompiledOp::HybridGemmFused {
                    src0,
                    src1,
                    dst,
                    m,
                    k,
                    n,
                    is_i16,
                    epilogue_flags,
                    w_start,
                    w_len,
                    meta,
                } => {
                    let relu = epilogue_flags & EPILOGUE_RELU != 0;
                    let softmax = epilogue_flags & EPILOGUE_SOFTMAX != 0;
                    let sigmoid = epilogue_flags & EPILOGUE_SIGMOID != 0;

                    match meta {
                        GemmMeta::Cpunk(cm) => {
                            let mk = (*m) * (*k);
                            let p_slice = &mut cpunk_params_buf[..*m];
                            let src_s = &arena[src0.range()];
                            if *is_i16 {
                                let q_slice = &mut q_a_i16_buf[..mk];
                                for row in 0..*m {
                                    p_slice[row] = backend.quantize_cpunk_i16(
                                        &src_s[row * k..(row + 1) * k],
                                        &mut q_slice[row * k..(row + 1) * k],
                                    );
                                }
                                let w_packed = &weights_i16[*w_start..*w_start + *w_len];
                                if let Some(s1) = src1 {
                                    if s1.start == dst.start {
                                        let tmp = &mut res_copy_buf[..s1.len];
                                        tmp.copy_from_slice(&arena[s1.range()]);
                                        let out_s = &mut arena[dst.range()];
                                        backend.gemm_cpunk_i16_nr4_k8(
                                            *m, *n, *k, q_slice, p_slice, w_packed, &cm.w_s,
                                            &cm.w_zp, &cm.w_sums, Some(&cm.bias), Some(tmp), relu,
                                            out_s,
                                        );
                                    } else {
                                        let (res_s, out_s) =
                                            slice_pair_ref_mut(arena, s1.range(), dst.range());
                                        backend.gemm_cpunk_i16_nr4_k8(
                                            *m, *n, *k, q_slice, p_slice, w_packed, &cm.w_s,
                                            &cm.w_zp, &cm.w_sums, Some(&cm.bias), Some(res_s),
                                            relu, out_s,
                                        );
                                    }
                                } else {
                                    let out_s = &mut arena[dst.range()];
                                    backend.gemm_cpunk_i16_nr4_k8(
                                        *m, *n, *k, q_slice, p_slice, w_packed, &cm.w_s, &cm.w_zp,
                                        &cm.w_sums, Some(&cm.bias), None, relu, out_s,
                                    );
                                }
                            } else {
                                let q_slice = &mut q_a_buf[..mk];
                                for row in 0..*m {
                                    p_slice[row] = backend.quantize_cpunk_u8_0_127(
                                        &src_s[row * k..(row + 1) * k],
                                        &mut q_slice[row * k..(row + 1) * k],
                                    );
                                }
                                let w_packed = &weights[*w_start..*w_start + *w_len];
                                if let Some(s1) = src1 {
                                    if s1.start == dst.start {
                                        let tmp = &mut res_copy_buf[..s1.len];
                                        tmp.copy_from_slice(&arena[s1.range()]);
                                        let out_s = &mut arena[dst.range()];
                                        backend.gemm_cpunk_i8_nr4_k16(
                                            *m, *n, *k, q_slice, p_slice, w_packed, &cm.w_s,
                                            &cm.w_zp, &cm.w_sums, Some(&cm.bias), Some(tmp), relu,
                                            out_s,
                                        );
                                    } else {
                                        let (res_s, out_s) =
                                            slice_pair_ref_mut(arena, s1.range(), dst.range());
                                        backend.gemm_cpunk_i8_nr4_k16(
                                            *m, *n, *k, q_slice, p_slice, w_packed, &cm.w_s,
                                            &cm.w_zp, &cm.w_sums, Some(&cm.bias), Some(res_s),
                                            relu, out_s,
                                        );
                                    }
                                } else {
                                    let out_s = &mut arena[dst.range()];
                                    backend.gemm_cpunk_i8_nr4_k16(
                                        *m, *n, *k, q_slice, p_slice, w_packed, &cm.w_s, &cm.w_zp,
                                        &cm.w_sums, Some(&cm.bias), None, relu, out_s,
                                    );
                                }
                            }
                        }
                        GemmMeta::Dnnrt(dm) => {
                            let w_packed = &weights[*w_start..*w_start + *w_len];
                            let mn = (*m) * (*n);
                            let q_slice = &mut q_a_buf[..*k];
                            if let Some(s1) = src1 {
                                res_copy_buf[..mn].copy_from_slice(&arena[s1.range()]);
                            }
                            let tmp_res = &res_copy_buf[..mn];
                            for row in 0..*m {
                                let a_params = {
                                    let src_row =
                                        &arena[src0.start + row * k..src0.start + (row + 1) * k];
                                    backend.quantize_pryon_i8_shifted(src_row, q_slice)
                                };
                                let acc_in = if src1.is_some() {
                                    Some(&tmp_res[row * n..(row + 1) * n])
                                } else {
                                    None
                                };
                                let dst_row =
                                    &mut arena[dst.start + row * n..dst.start + (row + 1) * n];
                                backend.matvec_pryon_i8_nr4_k16(
                                    *n,
                                    *k,
                                    q_slice,
                                    a_params,
                                    w_packed,
                                    &dm.fv1,
                                    &dm.fv2,
                                    &dm.fv3,
                                    &dm.w_sums,
                                    Some(&dm.bias),
                                    acc_in,
                                    dst_row,
                                );
                            }
                            if relu {
                                backend.relu_inplace_f32(&mut arena[dst.range()]);
                            }
                        }
                    }

                    let out_s = &mut arena[dst.range()];
                    if softmax {
                        for row in 0..*m {
                            backend.softmax_f32(&mut out_s[row * n..(row + 1) * n]);
                        }
                    }
                    if sigmoid {
                        backend.sigmoid_f32(out_s);
                    }
                }
                CompiledOp::HybridConv2dFused {
                    src0,
                    dst,
                    state_slot,
                    c_in,
                    h_in,
                    w_in,
                    h_state,
                    c_out,
                    h_out,
                    w_out,
                    k_h,
                    k_w,
                    s_h,
                    s_w,
                    is_i16,
                    epilogue_flags,
                    w_start,
                    w_len,
                    meta,
                    post_bias,
                } => {
                    let m = (*h_out) * (*w_out);
                    let k = (*c_in) * (*k_h) * (*k_w);
                    let n = *c_out;
                    let mk = m * k;
                    let mn = m * n;
                    let relu = epilogue_flags & EPILOGUE_RELU != 0;
                    let softmax = epilogue_flags & EPILOGUE_SOFTMAX != 0;
                    let sigmoid = epilogue_flags & EPILOGUE_SIGMOID != 0;

                    let (src_s, dst_s) = slice_pair_ref_mut(arena, src0.range(), dst.range());
                    let im2col_slice: &[f32] = if *h_state == 0
                        && *k_h == 1
                        && *k_w == 1
                        && *s_h == 1
                        && *s_w == 1
                        && *h_in == 1
                        && *w_in == 1
                    {
                        src_s
                    } else {
                        let st_opt = state_slot.map(|sid| &mut state_bank[self.state_slots[sid].range()]);
                        im2col_nchw_streaming(
                            st_opt,
                            src_s,
                            *c_in,
                            *h_state,
                            *h_in,
                            *w_in,
                            *h_out,
                            *w_out,
                            *k_h,
                            *k_w,
                            *s_h,
                            *s_w,
                            &mut im2col_buf[..mk],
                        );
                        &im2col_buf[..mk]
                    };

                    let out_tmp = &mut conv_out_buf[..mn];
                    let p_slice = &mut cpunk_params_buf[..m];
                    if *is_i16 {
                        let q_slice = &mut q_a_i16_buf[..mk];
                        for row in 0..m {
                            p_slice[row] = backend.quantize_cpunk_i16(
                                &im2col_slice[row * k..(row + 1) * k],
                                &mut q_slice[row * k..(row + 1) * k],
                            );
                        }
                        backend.gemm_cpunk_i16_nr4_k8(
                            m,
                            n,
                            k,
                            q_slice,
                            p_slice,
                            &weights_i16[*w_start..*w_start + *w_len],
                            &meta.w_s,
                            &meta.w_zp,
                            &meta.w_sums,
                            Some(&meta.bias),
                            None,
                            relu,
                            out_tmp,
                        );
                    } else {
                        let q_slice = &mut q_a_buf[..mk];
                        for row in 0..m {
                            p_slice[row] = backend.quantize_cpunk_u8_0_127(
                                &im2col_slice[row * k..(row + 1) * k],
                                &mut q_slice[row * k..(row + 1) * k],
                            );
                        }
                        backend.gemm_cpunk_i8_nr4_k16(
                            m,
                            n,
                            k,
                            q_slice,
                            p_slice,
                            &weights[*w_start..*w_start + *w_len],
                            &meta.w_s,
                            &meta.w_zp,
                            &meta.w_sums,
                            Some(&meta.bias),
                            None,
                            relu,
                            out_tmp,
                        );
                    }

                    // Transpose [M, C_out] -> NCHW [C_out, M] and fold BN post-ReLU additive offset.
                    if m == 1 {
                        if post_bias.is_empty() {
                            dst_s[..n].copy_from_slice(&out_tmp[..n]);
                        } else {
                            for c in 0..n {
                                dst_s[c] = out_tmp[c] + post_bias[c];
                            }
                        }
                    } else if post_bias.is_empty() {
                        for r in 0..m {
                            let row = &out_tmp[r * n..(r + 1) * n];
                            for c in 0..n {
                                dst_s[c * m + r] = row[c];
                            }
                        }
                    } else {
                        for r in 0..m {
                            let row = &out_tmp[r * n..(r + 1) * n];
                            for c in 0..n {
                                dst_s[c * m + r] = row[c] + post_bias[c];
                            }
                        }
                    }

                    if softmax {
                        if m == 1 {
                            backend.softmax_f32(&mut dst_s[..n]);
                        } else {
                            let col_buf = &mut res_copy_buf[..n];
                            for r in 0..m {
                                for c in 0..n {
                                    col_buf[c] = dst_s[c * m + r];
                                }
                                backend.softmax_f32(col_buf);
                                for c in 0..n {
                                    dst_s[c * m + r] = col_buf[c];
                                }
                            }
                        }
                    }
                    if sigmoid {
                        backend.sigmoid_f32(dst_s);
                    }
                }
                CompiledOp::MaxPool1d {
                    src0,
                    dst,
                    m_out,
                    channels,
                    k_h,
                    s_h,
                } => {
                    if src0.start == dst.start {
                        let tmp = &mut res_copy_buf[..src0.len];
                        tmp.copy_from_slice(&arena[src0.range()]);
                        let dst_s = &mut arena[dst.range()];
                        run_max_pool1d(tmp, dst_s, *m_out, *channels, *k_h, *s_h);
                    } else {
                        let (src_s, dst_s) = slice_pair_ref_mut(arena, src0.range(), dst.range());
                        run_max_pool1d(src_s, dst_s, *m_out, *channels, *k_h, *s_h);
                    }
                }
                CompiledOp::MaxPool2d {
                    src0,
                    dst,
                    channels,
                    h_in,
                    w_in,
                    h_out,
                    w_out,
                    k_h,
                    k_w,
                    s_h,
                    s_w,
                } => {
                    let (src_s, dst_s) = slice_pair_ref_mut(arena, src0.range(), dst.range());
                    run_max_pool2d(
                        src_s, dst_s, *channels, *h_in, *w_in, *h_out, *w_out, *k_h, *k_w, *s_h,
                        *s_w,
                    );
                }
                CompiledOp::LstmStepFused {
                    src0,
                    dst,
                    gates_scratch,
                    h_slot,
                    c_slot,
                    inp_d,
                    n_gates,
                    gifo_order,
                    wx_start,
                    wx_len,
                    wx_meta,
                    wr_start,
                    wr_len,
                } => {
                    let wr_meta = &self.lstm_wr_metas[lstm_idx];
                    lstm_idx += 1;
                    let h_range = self.state_slots[*h_slot].range();
                    let c_range = self.state_slots[*c_slot].range();
                    let (h_state, c_state) = slice_pair_mut(state_bank, h_range, c_range);
                    let gx = &mut lstm_gx_buf[..*n_gates];

                    exec_lstm_wx(
                        backend,
                        &arena[src0.range()],
                        *inp_d,
                        *n_gates,
                        *wx_start,
                        *wx_len,
                        wx_meta,
                        wr_meta,
                        weights,
                        q_a_buf,
                        cpunk_params_buf,
                        gx,
                    )?;
                    let gates = &mut arena[gates_scratch.start..gates_scratch.start + *n_gates];
                    exec_lstm_wr_and_update(
                        backend,
                        gates,
                        gx,
                        h_state,
                        c_state,
                        *n_gates,
                        *gifo_order,
                        *wr_start,
                        *wr_len,
                        wr_meta,
                        weights,
                        q_a_buf,
                        cpunk_params_buf,
                    )?;

                    // 4. Write new hidden state to dst tensor.
                    arena[dst.range()].copy_from_slice(h_state);
                }
                CompiledOp::AffineF32 {
                    src0,
                    dst,
                    m,
                    k,
                    n,
                    col_off,
                    w,
                    b,
                } => {
                    if src0.start == dst.start {
                        let tmp = &mut res_copy_buf[..src0.len];
                        tmp.copy_from_slice(&arena[src0.range()]);
                        let dst_s =
                            &mut arena[dst.start + *col_off..dst.start + *col_off + (*m) * (*n)];
                        run_affine_f32(tmp, dst_s, *m, *k, *n, w, b);
                    } else {
                        let dst_range = (dst.start + *col_off)..(dst.start + *col_off + (*m) * (*n));
                        let (src_s, dst_s) = slice_pair_ref_mut(arena, src0.range(), dst_range);
                        run_affine_f32(src_s, dst_s, *m, *k, *n, w, b);
                    }
                }
                CompiledOp::ElementwiseAct {
                    src0,
                    dst,
                    m,
                    k,
                    n,
                    act,
                } => match act {
                    ActKind::ReduceMax => {
                        if src0.start == dst.start {
                            let tmp = &mut res_copy_buf[..src0.len];
                            tmp.copy_from_slice(&arena[src0.range()]);
                            run_reduce_max_rows(tmp, &mut arena[dst.range()], *m, *k);
                        } else {
                            let (src_s, dst_s) =
                                slice_pair_ref_mut(arena, src0.range(), dst.range());
                            run_reduce_max_rows(src_s, dst_s, *m, *k);
                        }
                    }
                    ActKind::Relu => {
                        if src0.start != dst.start {
                            let (src_s, dst_s) =
                                slice_pair_ref_mut(arena, src0.range(), dst.range());
                            dst_s.copy_from_slice(src_s);
                        }
                        backend.relu_inplace_f32(&mut arena[dst.range()]);
                    }
                    ActKind::Sigmoid => {
                        if src0.start != dst.start {
                            let (src_s, dst_s) =
                                slice_pair_ref_mut(arena, src0.range(), dst.range());
                            dst_s.copy_from_slice(src_s);
                        }
                        backend.sigmoid_f32(&mut arena[dst.range()]);
                    }
                    ActKind::Tanh => {
                        if src0.start != dst.start {
                            let (src_s, dst_s) =
                                slice_pair_ref_mut(arena, src0.range(), dst.range());
                            dst_s.copy_from_slice(src_s);
                        }
                        backend.tanh_f32(&mut arena[dst.range()]);
                    }
                    ActKind::Softmax => {
                        if src0.start != dst.start {
                            let (src_s, dst_s) =
                                slice_pair_ref_mut(arena, src0.range(), dst.range());
                            dst_s.copy_from_slice(src_s);
                        }
                        let dst_s = &mut arena[dst.range()];
                        for row in 0..*m {
                            backend.softmax_f32(&mut dst_s[row * n..(row + 1) * n]);
                        }
                    }
                },
                CompiledOp::SelectorAlias { src0, dst, indices } => {
                    if src0.start == dst.start {
                        let tmp = &mut res_copy_buf[..src0.len];
                        tmp.copy_from_slice(&arena[src0.range()]);
                        let dst_s = &mut arena[dst.range()];
                        for (i, &src_idx) in indices.iter().enumerate() {
                            dst_s[i] = tmp[src_idx];
                        }
                    } else {
                        let (src_s, dst_s) = slice_pair_ref_mut(arena, src0.range(), dst.range());
                        for (i, &src_idx) in indices.iter().enumerate() {
                            dst_s[i] = src_s[src_idx];
                        }
                    }
                }
                CompiledOp::SliceCopy {
                    src0,
                    dst,
                    src_off,
                    dst_off,
                    count,
                } => {
                    let sr = (src0.start + *src_off)..(src0.start + *src_off + *count);
                    let dr = (dst.start + *dst_off)..(dst.start + *dst_off + *count);
                    if src0.start == dst.start {
                        let tmp = &mut res_copy_buf[..*count];
                        tmp.copy_from_slice(&arena[sr]);
                        arena[dr].copy_from_slice(tmp);
                    } else {
                        let (src_s, dst_s) = slice_pair_ref_mut(arena, sr, dr);
                        dst_s.copy_from_slice(src_s);
                    }
                }
            }
        }

        Ok(())
    }

    /// Returns `true` when the loaded model matches the branch-major AED DAG
    /// (`Hlstm0` stem -> `N * (LstmStepFused -> AffineF32)` -> `SelectorAlias` -> `Sigmoid`).
    #[inline]
    pub fn is_branch_major(&self) -> bool {
        self.branch_major_plan.is_some()
    }

    /// Executes `batch_t` streaming frames using branch-major scheduling when supported
    /// (keeping each branch LSTM's `Wr`/`Wx` weights hot in cache across the batch), or falls
    /// back cleanly to sequential [`Self::step`] calls otherwise.
    ///
    /// Performs **zero heap allocations** for all `batch_t` values.
    pub fn step_batch_branch_major(
        &mut self,
        inputs_flat: &[f32],
        batch_t: usize,
        outputs_flat: &mut [f32],
    ) -> Result<(), RuntimeError> {
        if self.inputs.len() != 1 {
            return Err(RuntimeError::InputCountMismatch {
                expected: 1,
                actual: self.inputs.len(),
            });
        }
        if self.outputs.len() != 1 {
            return Err(RuntimeError::ShapeMismatch {
                context: "step_batch_branch_major output count",
                expected: 1,
                actual: self.outputs.len(),
            });
        }
        let in_len = self.inputs[0].slot.len;
        let out_len = self.outputs[0].slot.len;
        let expected_in = batch_t
            .checked_mul(in_len)
            .ok_or(RuntimeError::ArithmeticOverflow {
                op_index: usize::MAX,
                context: "step_batch_branch_major batch_t*in_len",
            })?;
        let expected_out = batch_t
            .checked_mul(out_len)
            .ok_or(RuntimeError::ArithmeticOverflow {
                op_index: usize::MAX,
                context: "step_batch_branch_major batch_t*out_len",
            })?;
        if inputs_flat.len() != expected_in {
            return Err(RuntimeError::InputLenMismatch {
                index: 0,
                expected: expected_in,
                actual: inputs_flat.len(),
            });
        }
        if outputs_flat.len() != expected_out {
            return Err(RuntimeError::ShapeMismatch {
                context: "step_batch_branch_major outputs_flat",
                expected: expected_out,
                actual: outputs_flat.len(),
            });
        }
        if batch_t == 0 {
            return Ok(());
        }

        if self.branch_major_plan.is_none() || batch_t <= 1 {
            for t in 0..batch_t {
                let in_t = &inputs_flat[t * in_len..(t + 1) * in_len];
                self.step(&[in_t])?;
                outputs_flat[t * out_len..(t + 1) * out_len].copy_from_slice(self.output(0));
            }
            return Ok(());
        }

        let plan = self
            .branch_major_plan
            .as_ref()
            .expect("checked branch_major_plan is_some");
        let backend = &self.backend;
        let weights = &self.weights_i8;
        let ops = &self.ops;
        let state_slots = &self.state_slots;
        let lstm_wr_metas = &self.lstm_wr_metas;
        let arena = self.arena.as_mut_slice();
        let state_bank = self.state_bank.as_mut_slice();
        let q_a_buf = &mut self.q_a_buf;
        let cpunk_params_buf = &mut self.cpunk_params_buf;
        let lstm_gx_buf = &mut self.lstm_gx_buf;
        let h0_buf = &mut self.branch_major_h0_buf;
        let cat_buf = &mut self.branch_major_cat_buf;

        let h0_dim = plan.h0_dim;
        let cat_dim = plan.cat_dim;
        let max_batch_t = plan.max_batch_t;

        let mut base_t = 0usize;
        while base_t < batch_t {
            let chunk_t = (batch_t - base_t).min(max_batch_t);

            // Phase 0: Stem LSTM across t = 0..chunk_t, storing h0[t] in flat buffer.
            if let CompiledOp::LstmStepFused {
                gates_scratch,
                h_slot,
                c_slot,
                inp_d,
                n_gates,
                gifo_order,
                wx_start,
                wx_len,
                wx_meta,
                wr_start,
                wr_len,
                ..
            } = &ops[plan.stem_op_idx]
            {
                let wr_meta = &lstm_wr_metas[plan.stem_meta_idx];
                let h_range = state_slots[*h_slot].range();
                let c_range = state_slots[*c_slot].range();
                let (h_state, c_state) = slice_pair_mut(state_bank, h_range, c_range);
                let gx = &mut lstm_gx_buf[..*n_gates];
                let gates = &mut arena[gates_scratch.start..gates_scratch.start + *n_gates];

                for t in 0..chunk_t {
                    let in_t = &inputs_flat[(base_t + t) * in_len..(base_t + t + 1) * in_len];
                    exec_lstm_wx(
                        backend,
                        in_t,
                        *inp_d,
                        *n_gates,
                        *wx_start,
                        *wx_len,
                        wx_meta,
                        wr_meta,
                        weights,
                        q_a_buf,
                        cpunk_params_buf,
                        gx,
                    )?;
                    exec_lstm_wr_and_update(
                        backend,
                        gates,
                        gx,
                        h_state,
                        c_state,
                        *n_gates,
                        *gifo_order,
                        *wr_start,
                        *wr_len,
                        wr_meta,
                        weights,
                        q_a_buf,
                        cpunk_params_buf,
                    )?;
                    h0_buf[t * h0_dim..(t + 1) * h0_dim].copy_from_slice(h_state);
                }
            }

            // Phase 1: Branch-major loop — outer over branch i, inner over t = 0..chunk_t so each
            // branch's Wr (36 KB) + Wx (24 KB) weights remain hot in L1/L2 across all frames.
            for br in &plan.branches {
                if let (
                    CompiledOp::LstmStepFused {
                        dst: lstm_dst,
                        gates_scratch,
                        h_slot,
                        c_slot,
                        inp_d,
                        n_gates,
                        gifo_order,
                        wx_start,
                        wx_len,
                        wx_meta,
                        wr_start,
                        wr_len,
                        ..
                    },
                    CompiledOp::AffineF32 {
                        m,
                        k,
                        n,
                        col_off,
                        w,
                        b,
                        ..
                    },
                ) = (&ops[br.lstm_op_idx], &ops[br.aff_op_idx])
                {
                    let wr_meta = &lstm_wr_metas[br.lstm_meta_idx];
                    let h_range = state_slots[*h_slot].range();
                    let c_range = state_slots[*c_slot].range();
                    let (h_state, c_state) = slice_pair_mut(state_bank, h_range, c_range);
                    let gx = &mut lstm_gx_buf[..*n_gates];
                    let gates_range = gates_scratch.start..gates_scratch.start + *n_gates;
                    let (gates, h_out) = slice_pair_mut(arena, gates_range, lstm_dst.range());

                    for t in 0..chunk_t {
                        let h0_t = &h0_buf[t * h0_dim..(t + 1) * h0_dim];
                        exec_lstm_wx(
                            backend,
                            h0_t,
                            *inp_d,
                            *n_gates,
                            *wx_start,
                            *wx_len,
                            wx_meta,
                            wr_meta,
                            weights,
                            q_a_buf,
                            cpunk_params_buf,
                            gx,
                        )?;
                        exec_lstm_wr_and_update(
                            backend,
                            gates,
                            gx,
                            h_state,
                            c_state,
                            *n_gates,
                            *gifo_order,
                            *wr_start,
                            *wr_len,
                            wr_meta,
                            weights,
                            q_a_buf,
                            cpunk_params_buf,
                        )?;
                        h_out.copy_from_slice(h_state);
                        let cat_dst =
                            &mut cat_buf[t * cat_dim + *col_off..t * cat_dim + *col_off + *n];
                        run_affine_f32(h_out, cat_dst, *m, *k, *n, w, b);
                    }
                }
            }

            // Phase 2: SelectorAlias + Sigmoid for t = 0..chunk_t directly into outputs_flat.
            if let CompiledOp::SelectorAlias { indices, .. } = &ops[plan.sel_op_idx] {
                for t in 0..chunk_t {
                    let cat_t = &cat_buf[t * cat_dim..(t + 1) * cat_dim];
                    let out_t =
                        &mut outputs_flat[(base_t + t) * out_len..(base_t + t + 1) * out_len];
                    for (i, &src_idx) in indices.iter().enumerate() {
                        out_t[i] = cat_t[src_idx];
                    }
                    backend.sigmoid_f32(out_t);
                }
            }

            base_t += chunk_t;
        }

        // Keep session input/output arena slots consistent with the final frame processed.
        let last = batch_t - 1;
        arena[self.inputs[0].slot.range()]
            .copy_from_slice(&inputs_flat[last * in_len..(last + 1) * in_len]);
        arena[self.outputs[0].slot.range()]
            .copy_from_slice(&outputs_flat[last * out_len..(last + 1) * out_len]);
        Ok(())
    }
}

const MAX_BRANCH_MAJOR_BATCH_T: usize = 64;

fn detect_branch_major_plan(
    inputs: &[IoBinding],
    outputs: &[IoBinding],
    ops: &[CompiledOp],
    state_slots: &[StateSlot],
    header: &EneHeader,
) -> Option<BranchMajorPlan> {
    if inputs.len() != 1 || outputs.len() != 1 {
        return None;
    }
    if ops.len() < 5 || (ops.len() - 3) % 2 != 0 {
        return None;
    }
    let header_batch_m = header.max_batch_m as usize;
    if header_batch_m > MAX_BRANCH_MAJOR_BATCH_T {
        return None;
    }
    let n_branches = (ops.len() - 3) / 2;
    let inp_slot = inputs[0].slot;
    let out_slot = outputs[0].slot;
    let max_batch_t = header_batch_m.max(6);

    let (h0_slot, stem_h, stem_c) = match &ops[0] {
        CompiledOp::LstmStepFused {
            src0,
            dst,
            h_slot,
            c_slot,
            ..
        } if src0.start == inp_slot.start && src0.len == inp_slot.len => (*dst, *h_slot, *c_slot),
        _ => return None,
    };
    let h0_dim = h0_slot.len;
    let _ = max_batch_t.checked_mul(h0_dim)?;

    let mut used_state_ranges: Vec<(usize, usize)> = Vec::with_capacity(2 * (1 + n_branches));
    let push_disjoint_state = |ranges: &mut Vec<(usize, usize)>, idx: usize| -> Option<()> {
        let st = state_slots.get(idx)?;
        if ranges
            .iter()
            .any(|&(s, l)| ranges_overlap(s, l, st.start, st.len))
        {
            return None;
        }
        ranges.push((st.start, st.len));
        Some(())
    };
    push_disjoint_state(&mut used_state_ranges, stem_h)?;
    push_disjoint_state(&mut used_state_ranges, stem_c)?;

    let mut cat_slot: Option<TensorSlot> = None;
    let mut covered_col_ranges: Vec<(usize, usize)> = Vec::with_capacity(n_branches);
    let mut branches = Vec::with_capacity(n_branches);
    for b in 0..n_branches {
        let lstm_op_idx = 1 + 2 * b;
        let aff_op_idx = 2 + 2 * b;
        let lstm_dst = match &ops[lstm_op_idx] {
            CompiledOp::LstmStepFused {
                src0,
                dst,
                h_slot,
                c_slot,
                ..
            } if src0.start == h0_slot.start && src0.len == h0_slot.len => {
                push_disjoint_state(&mut used_state_ranges, *h_slot)?;
                push_disjoint_state(&mut used_state_ranges, *c_slot)?;
                *dst
            }
            _ => return None,
        };
        match &ops[aff_op_idx] {
            CompiledOp::AffineF32 {
                src0,
                dst,
                m,
                k,
                n,
                col_off,
                ..
            } if *m == 1
                && src0.start == lstm_dst.start
                && src0.len == lstm_dst.len
                && *k == lstm_dst.len
                && col_off.checked_add(*n).is_some_and(|end| end <= dst.len) =>
            {
                match cat_slot {
                    None => cat_slot = Some(*dst),
                    Some(cs) if cs.start == dst.start && cs.len == dst.len => {}
                    Some(_) => return None,
                }
                if covered_col_ranges
                    .iter()
                    .any(|&(off, len)| ranges_overlap(off, len, *col_off, *n))
                {
                    return None;
                }
                covered_col_ranges.push((*col_off, *n));
            }
            _ => return None,
        }
        branches.push(BranchPair {
            lstm_op_idx,
            lstm_meta_idx: 1 + b,
            aff_op_idx,
        });
    }

    let cat_slot = cat_slot?;
    let cat_dim = cat_slot.len;
    let _ = max_batch_t.checked_mul(cat_dim)?;

    let sel_op_idx = 1 + 2 * n_branches;
    let sel_dst = match &ops[sel_op_idx] {
        CompiledOp::SelectorAlias { src0, dst, indices }
            if src0.start == cat_slot.start
                && src0.len == cat_slot.len
                && indices.len() == out_slot.len
                && indices.iter().all(|&idx| {
                    idx < cat_dim
                        && covered_col_ranges
                            .iter()
                            .any(|&(off, len)| idx >= off && idx < off.saturating_add(len))
                }) =>
        {
            *dst
        }
        _ => return None,
    };

    let act_op_idx = 2 + 2 * n_branches;
    match &ops[act_op_idx] {
        CompiledOp::ElementwiseAct {
            src0,
            dst,
            m,
            n,
            act: ActKind::Sigmoid,
            ..
        } if src0.start == sel_dst.start
            && src0.len == sel_dst.len
            && dst.start == out_slot.start
            && dst.len == out_slot.len
            && m.checked_mul(*n) == Some(out_slot.len) => {}
        _ => return None,
    }

    Some(BranchMajorPlan {
        stem_op_idx: 0,
        stem_meta_idx: 0,
        h0_dim,
        cat_dim,
        branches,
        sel_op_idx,
        max_batch_t,
    })
}

#[allow(clippy::too_many_arguments)]
#[inline]
fn exec_lstm_wx<B: EneBackend>(
    backend: &B,
    src_slice: &[f32],
    inp_d: usize,
    n_gates: usize,
    wx_start: usize,
    wx_len: usize,
    wx_meta: &GemmMeta,
    wr_meta: &GemmMeta,
    weights: &[i8],
    q_a_buf: &mut [i8],
    cpunk_params_buf: &mut [CpunkQuantParams],
    gx: &mut [f32],
) -> Result<(), RuntimeError> {
    match (wx_meta, wr_meta) {
        (GemmMeta::Dnnrt(wx_m), GemmMeta::Dnnrt(_)) => {
            let qx = &mut q_a_buf[..inp_d];
            let xp = backend.quantize_pryon_i8_shifted(src_slice, qx);
            backend.matvec_pryon_i8_nr4_k16(
                n_gates,
                inp_d,
                qx,
                xp,
                &weights[wx_start..wx_start + wx_len],
                &wx_m.fv1,
                &wx_m.fv2,
                &wx_m.fv3,
                &wx_m.w_sums,
                Some(&wx_m.bias),
                None,
                gx,
            );
            Ok(())
        }
        (GemmMeta::Cpunk(wx_m), GemmMeta::Cpunk(_)) => {
            let qx = &mut q_a_buf[..inp_d];
            cpunk_params_buf[0] = backend.quantize_cpunk_u8_0_127(src_slice, qx);
            backend.gemm_cpunk_i8_nr4_k16(
                1,
                n_gates,
                inp_d,
                qx,
                &cpunk_params_buf[..1],
                &weights[wx_start..wx_start + wx_len],
                &wx_m.w_s,
                &wx_m.w_zp,
                &wx_m.w_sums,
                Some(&wx_m.bias),
                None,
                false,
                gx,
            );
            Ok(())
        }
        _ => Err(RuntimeError::Pipeline(
            "mismatched LstmStepFused wx/wr metadata kind".to_string(),
        )),
    }
}

#[allow(clippy::too_many_arguments)]
#[inline]
fn exec_lstm_wr_and_update<B: EneBackend>(
    backend: &B,
    gates: &mut [f32],
    gx: &[f32],
    h_state: &mut [f32],
    c_state: &mut [f32],
    n_gates: usize,
    gifo_order: bool,
    wr_start: usize,
    wr_len: usize,
    wr_meta: &GemmMeta,
    weights: &[i8],
    q_a_buf: &mut [i8],
    cpunk_params_buf: &mut [CpunkQuantParams],
) -> Result<(), RuntimeError> {
    match wr_meta {
        GemmMeta::Dnnrt(wr_m) => {
            let qh = &mut q_a_buf[..h_state.len()];
            let hp = backend.quantize_pryon_i8_shifted(h_state, qh);
            backend.matvec_pryon_i8_nr4_k16(
                n_gates,
                h_state.len(),
                qh,
                hp,
                &weights[wr_start..wr_start + wr_len],
                &wr_m.fv1,
                &wr_m.fv2,
                &wr_m.fv3,
                &wr_m.w_sums,
                None,
                Some(gx),
                gates,
            );
        }
        GemmMeta::Cpunk(wr_m) => {
            let qh = &mut q_a_buf[..h_state.len()];
            cpunk_params_buf[0] = backend.quantize_cpunk_u8_0_127(h_state, qh);
            backend.gemm_cpunk_i8_nr4_k16(
                1,
                n_gates,
                h_state.len(),
                qh,
                &cpunk_params_buf[..1],
                &weights[wr_start..wr_start + wr_len],
                &wr_m.w_s,
                &wr_m.w_zp,
                &wr_m.w_sums,
                Some(&wr_m.bias),
                Some(gx),
                false,
                gates,
            );
        }
    }
    if gifo_order {
        backend.lstm_gates_kaldi_f32(gates, c_state, h_state);
    } else {
        onnx_lstm_gates_iofc_f32(gates, c_state, h_state);
    }
    Ok(())
}

#[inline]
fn ranges_overlap(a_start: usize, a_len: usize, b_start: usize, b_len: usize) -> bool {
    let a_end = a_start.saturating_add(a_len);
    let b_end = b_start.saturating_add(b_len);
    a_start < b_end && b_start < a_end
}

#[inline]
fn checked_add(a: usize, b: usize, op_index: usize, context: &'static str) -> Result<usize, RuntimeError> {
    a.checked_add(b)
        .ok_or(RuntimeError::ArithmeticOverflow { op_index, context })
}

#[inline]
fn checked_mul(a: usize, b: usize, op_index: usize, context: &'static str) -> Result<usize, RuntimeError> {
    a.checked_mul(b)
        .ok_or(RuntimeError::ArithmeticOverflow { op_index, context })
}

#[inline]
fn u64_to_usize_checked(
    off: u64,
    limit: usize,
    op_index: usize,
    field: &'static str,
) -> Result<usize, RuntimeError> {
    if off == NO_OFFSET || off > limit as u64 {
        return Err(RuntimeError::InvalidOffset {
            op_index,
            field,
            offset: off,
            len: limit,
        });
    }
    usize::try_from(off).map_err(|_| RuntimeError::InvalidOffset {
        op_index,
        field,
        offset: off,
        len: limit,
    })
}

#[inline]
fn run_max_pool1d(src: &[f32], dst: &mut [f32], m_out: usize, ch: usize, k_h: usize, s_h: usize) {
    for t_out in 0..m_out {
        let base_in = t_out * s_h;
        let out_row = &mut dst[t_out * ch..(t_out + 1) * ch];
        out_row.copy_from_slice(&src[base_in * ch..(base_in + 1) * ch]);
        for tap in 1..k_h {
            let in_row = &src[(base_in + tap) * ch..(base_in + tap + 1) * ch];
            for c in 0..ch {
                if in_row[c] > out_row[c] {
                    out_row[c] = in_row[c];
                }
            }
        }
    }
}

#[allow(clippy::too_many_arguments)]
fn im2col_nchw_streaming(
    state: Option<&mut [f32]>,
    src: &[f32],
    c_in: usize,
    h_state: usize,
    h_in: usize,
    w_in: usize,
    h_out: usize,
    w_out: usize,
    k_h: usize,
    k_w: usize,
    s_h: usize,
    s_w: usize,
    out: &mut [f32],
) {
    let k = c_in * k_h * k_w;
    let st_hw = h_state * w_in;
    let in_hw = h_in * w_in;

    // Fill [h_out * w_out, c_in * k_h * k_w] in exact ONNX NCHW (ic, kh, kw) order.
    let st_ref = state.as_deref();
    for oh in 0..h_out {
        let h_base = oh * s_h;
        for ow in 0..w_out {
            let w_base = ow * s_w;
            let row_idx = oh * w_out + ow;
            let row = &mut out[row_idx * k..(row_idx + 1) * k];
            let mut dst_i = 0usize;
            for ic in 0..c_in {
                let in_ch_base = ic * in_hw;
                let st_ch_base = ic * st_hw;
                for kh in 0..k_h {
                    let r_tot = h_base + kh;
                    if r_tot < h_state {
                        let st_s = st_ref.expect("h_state > 0 requires state slot");
                        let off = st_ch_base + r_tot * w_in + w_base;
                        row[dst_i..dst_i + k_w].copy_from_slice(&st_s[off..off + k_w]);
                    } else {
                        let r_in = r_tot - h_state;
                        let off = in_ch_base + r_in * w_in + w_base;
                        row[dst_i..dst_i + k_w].copy_from_slice(&src[off..off + k_w]);
                    }
                    dst_i += k_w;
                }
            }
        }
    }

    // Shift linear streaming state buffer per channel to retain last `h_state` rows.
    if let Some(st_s) = state {
        if h_state > 0 && h_in > 0 {
            for ic in 0..c_in {
                let ch_st = &mut st_s[ic * st_hw..(ic + 1) * st_hw];
                let ch_in = &src[ic * in_hw..(ic + 1) * in_hw];
                if h_in >= h_state {
                    let src_start = (h_in - h_state) * w_in;
                    ch_st.copy_from_slice(&ch_in[src_start..in_hw]);
                } else {
                    let keep_elems = (h_state - h_in) * w_in;
                    ch_st.copy_within(in_hw..st_hw, 0);
                    ch_st[keep_elems..st_hw].copy_from_slice(ch_in);
                }
            }
        }
    }
}

#[allow(clippy::too_many_arguments)]
fn run_max_pool2d(
    src: &[f32],
    dst: &mut [f32],
    channels: usize,
    h_in: usize,
    w_in: usize,
    h_out: usize,
    w_out: usize,
    k_h: usize,
    k_w: usize,
    s_h: usize,
    s_w: usize,
) {
    let in_hw = h_in * w_in;
    let out_hw = h_out * w_out;
    for c in 0..channels {
        let s_ch = &src[c * in_hw..(c + 1) * in_hw];
        let d_ch = &mut dst[c * out_hw..(c + 1) * out_hw];
        for oh in 0..h_out {
            let h_base = oh * s_h;
            for ow in 0..w_out {
                let w_base = ow * s_w;
                let mut best = s_ch[h_base * w_in + w_base];
                for kh in 0..k_h {
                    let row = &s_ch[(h_base + kh) * w_in..];
                    for kw in 0..k_w {
                        let v = row[w_base + kw];
                        if v > best {
                            best = v;
                        }
                    }
                }
                d_ch[oh * w_out + ow] = best;
            }
        }
    }
}

#[inline]
fn run_reduce_max_rows(src: &[f32], dst: &mut [f32], m: usize, cols: usize) {
    if m == 0 {
        dst.fill(0.0);
        return;
    }
    dst.copy_from_slice(&src[..cols]);
    for r in 1..m {
        let row = &src[r * cols..(r + 1) * cols];
        for c in 0..cols {
            if row[c] > dst[c] {
                dst[c] = row[c];
            }
        }
    }
}

#[inline]
fn run_affine_f32(
    src: &[f32],
    dst: &mut [f32],
    m: usize,
    k: usize,
    n: usize,
    w: &[f32],
    b: &[f32],
) {
    for r in 0..m {
        let x = &src[r * k..(r + 1) * k];
        let out = &mut dst[r * n..(r + 1) * n];
        for c in 0..n {
            let w_row = &w[c * k..(c + 1) * k];
            let mut acc = 0.0_f32;
            for j in 0..k {
                acc += x[j] * w_row[j];
            }
            out[c] = acc + b[c];
        }
    }
}

#[inline]
fn onnx_lstm_gates_iofc_f32(gates: &[f32], c_state: &mut [f32], h_state: &mut [f32]) {
    let h = c_state.len();
    let i_s = &gates[0..h];
    let o_s = &gates[h..2 * h];
    let f_s = &gates[2 * h..3 * h];
    let g_s = &gates[3 * h..4 * h];
    for c in 0..h {
        let i = 1.0_f32 / (1.0_f32 + (-i_s[c]).exp());
        let o = 1.0_f32 / (1.0_f32 + (-o_s[c]).exp());
        let f = 1.0_f32 / (1.0_f32 + (-f_s[c]).exp());
        let g = g_s[c].tanh();
        let c_new = f * c_state[c] + i * g;
        c_state[c] = c_new;
        h_state[c] = o * c_new.tanh();
    }
}

/// Safely borrows two disjoint ranges from `slice` as `(&[f32], &mut [f32])`.
#[inline]
fn slice_pair_ref_mut(slice: &mut [f32], src: Range<usize>, dst: Range<usize>) -> (&[f32], &mut [f32]) {
    let (a, b) = slice_pair_mut(slice, src, dst);
    (a, b)
}

/// Safely borrows two disjoint ranges from `slice` as `(&mut [f32], &mut [f32])`.
#[inline]
fn slice_pair_mut(
    slice: &mut [f32],
    a: Range<usize>,
    b: Range<usize>,
) -> (&mut [f32], &mut [f32]) {
    if a.end <= b.start {
        let (left, right) = slice.split_at_mut(b.start);
        (&mut left[a], &mut right[0..(b.end - b.start)])
    } else if b.end <= a.start {
        let (left, right) = slice.split_at_mut(a.start);
        (&mut right[0..(a.end - a.start)], &mut left[b])
    } else {
        panic!("overlapping tensor/state ranges: {a:?} vs {b:?}");
    }
}

fn check_len(context: &'static str, expected: usize, actual: usize) -> Result<(), RuntimeError> {
    if expected != actual {
        return Err(RuntimeError::ShapeMismatch {
            context,
            expected,
            actual,
        });
    }
    Ok(())
}

fn build_tensor_slot(td: &TensorDesc, arena_bytes: usize) -> Result<TensorSlot, RuntimeError> {
    if DType::from_u8(td.dtype)? != DType::F32 {
        return Err(RuntimeError::UnsupportedDType {
            context: "tensor",
            dtype: td.dtype,
        });
    }
    let off = td.arena_offset as usize;
    let blen = td.byte_len as usize;
    let end = off
        .checked_add(blen)
        .ok_or(RuntimeError::ArithmeticOverflow {
            op_index: usize::MAX,
            context: "tensor arena end",
        })?;
    if off % 4 != 0 || blen % 4 != 0 || end > arena_bytes {
        return Err(RuntimeError::ShapeMismatch {
            context: "tensor arena alignment/bounds",
            expected: arena_bytes,
            actual: end,
        });
    }
    Ok(TensorSlot {
        start: off / 4,
        len: blen / 4,
    })
}

fn build_state_slot(sd: &StateSlotDesc, bank_bytes: usize) -> Result<StateSlot, RuntimeError> {
    if DType::from_u8(sd.dtype)? != DType::F32 {
        return Err(RuntimeError::UnsupportedDType {
            context: "state_slot",
            dtype: sd.dtype,
        });
    }
    let _ = StateSlotKind::from_u8(sd.kind)?;
    let off = sd.bank_offset as usize;
    let blen = sd.byte_len as usize;
    let end = off
        .checked_add(blen)
        .ok_or(RuntimeError::ArithmeticOverflow {
            op_index: usize::MAX,
            context: "state bank end",
        })?;
    if off % 4 != 0 || blen % 4 != 0 || end > bank_bytes {
        return Err(RuntimeError::ShapeMismatch {
            context: "state bank alignment/bounds",
            expected: bank_bytes,
            actual: end,
        });
    }
    Ok(StateSlot {
        start: off / 4,
        len: blen / 4,
        rows: sd.rows as usize,
        cols: sd.cols as usize,
        pair_id: sd.pair_id,
        init_blob_offset: sd.init_blob_offset,
        byte_len: blen,
    })
}

fn get_tensor(slots: &[TensorSlot], id: u16, op_index: usize) -> Result<TensorSlot, RuntimeError> {
    if id == NO_TENSOR {
        return Err(RuntimeError::InvalidTensorId {
            op_index,
            tensor_id: id,
        });
    }
    slots
        .get(id as usize)
        .copied()
        .ok_or(RuntimeError::InvalidTensorId {
            op_index,
            tensor_id: id,
        })
}

fn get_state_idx(slots: &[StateSlot], id: u16, op_index: usize) -> Result<usize, RuntimeError> {
    if id == NO_STATE || id as usize >= slots.len() {
        return Err(RuntimeError::InvalidStateSlot {
            op_index,
            state_slot: id,
        });
    }
    Ok(id as usize)
}

#[inline]
fn checked_align_up_op(
    value: usize,
    align: usize,
    op_index: usize,
    context: &'static str,
) -> Result<usize, RuntimeError> {
    checked_align_up(value, align)
        .ok_or(RuntimeError::ArithmeticOverflow { op_index, context })
}

fn compute_staged_weights(
    raw_ops: &[ene_format::OpDesc],
    wb: &[u8],
    ab: &[u8],
    panel_nr: usize,
    panel_k_step: usize,
) -> Result<(usize, usize), RuntimeError> {
    let mut c_i8: usize = 0;
    let mut c_i16: usize = 0;
    for (op_idx, op) in raw_ops.iter().enumerate() {
        match op.op_code()? {
            OpCode::HybridGemmFused | OpCode::HybridConv2dFused => {
                let n_pad = checked_align_up_op(op.n as usize, panel_nr, op_idx, "staged n_pad")?;
                match DType::from_u8(op.quant_dtype)? {
                    DType::I8 => {
                        let k_pad = checked_align_up_op(
                            op.k as usize,
                            PANEL_K_STEP_I8,
                            op_idx,
                            "staged_i8 k_pad",
                        )?;
                        let elem_len = checked_mul(n_pad, k_pad, op_idx, "staged_i8 n_pad*k_pad")?;
                        let start_b =
                            u64_to_usize_checked(op.weight_off, wb.len(), op_idx, "weight_off")?;
                        let end_b = checked_add(start_b, elem_len, op_idx, "staged_i8 end_b")?;
                        if end_b > wb.len() {
                            return Err(RuntimeError::InvalidOffset {
                                op_index: op_idx,
                                field: "weight_off",
                                offset: op.weight_off,
                                len: wb.len(),
                            });
                        }
                        c_i8 = checked_align_up_op(c_i8, 64, op_idx, "staged_i8 align")?;
                        c_i8 = checked_add(c_i8, elem_len, op_idx, "staged_i8 cursor")?;
                    }
                    DType::I16 => {
                        let k_pad = checked_align_up_op(
                            op.k as usize,
                            PANEL_K_STEP_I16,
                            op_idx,
                            "staged_i16 k_pad",
                        )?;
                        let elem_len = checked_mul(n_pad, k_pad, op_idx, "staged_i16 n_pad*k_pad")?;
                        let byte_len = checked_mul(elem_len, 2, op_idx, "staged_i16 bytes")?;
                        let start_b =
                            u64_to_usize_checked(op.weight_off, wb.len(), op_idx, "weight_off")?;
                        let end_b = checked_add(start_b, byte_len, op_idx, "staged_i16 end_b")?;
                        if end_b > wb.len() {
                            return Err(RuntimeError::InvalidOffset {
                                op_index: op_idx,
                                field: "weight_off",
                                offset: op.weight_off,
                                len: wb.len(),
                            });
                        }
                        c_i16 = checked_align_up_op(c_i16, 32, op_idx, "staged_i16 align")?; // 32 * 2 B = 64 B
                        c_i16 = checked_add(c_i16, elem_len, op_idx, "staged_i16 cursor")?;
                    }
                    _ => {
                        return Err(RuntimeError::UnsupportedDType {
                            context: "compute_staged_weights",
                            dtype: op.quant_dtype,
                        });
                    }
                }
            }
            OpCode::LstmStepFused => {
                let n_gates = op.n as usize;
                let inp_d = op.k as usize;
                let h_dim = op.param0 as usize;
                let n_pad = checked_align_up_op(n_gates, panel_nr, op_idx, "lstm n_pad")?;
                let inp_pad =
                    checked_align_up_op(inp_d, panel_k_step, op_idx, "staged_weight inp_pad")?;
                let wx_len = checked_mul(n_pad, inp_pad, op_idx, "staged_weight wx")?;
                let wx_start_b =
                    u64_to_usize_checked(op.weight_off, wb.len(), op_idx, "wx weight_off")?;
                let wx_end_b = checked_add(wx_start_b, wx_len, op_idx, "staged_weight wx end_b")?;
                if wx_end_b > wb.len() {
                    return Err(RuntimeError::InvalidOffset {
                        op_index: op_idx,
                        field: "wx weight_off",
                        offset: op.weight_off,
                        len: wb.len(),
                    });
                }
                c_i8 = checked_align_up_op(c_i8, 64, op_idx, "staged_weight wx align")?;
                c_i8 = checked_add(c_i8, wx_len, op_idx, "staged_weight wx cursor")?;

                let h_pad =
                    checked_align_up_op(h_dim, panel_k_step, op_idx, "staged_weight h_pad")?;
                let wr_len = checked_mul(n_pad, h_pad, op_idx, "staged_weight wr")?;
                let aoff = u64_to_usize_checked(op.aux_off, ab.len(), op_idx, "lstm aux_off")?;
                let wr_w_off = read_u64_le(ab, aoff, op_idx, "wr_weight_off")?;
                let wr_start_b =
                    u64_to_usize_checked(wr_w_off, wb.len(), op_idx, "wr weight_off")?;
                let wr_end_b = checked_add(wr_start_b, wr_len, op_idx, "staged_weight wr end_b")?;
                if wr_end_b > wb.len() {
                    return Err(RuntimeError::InvalidOffset {
                        op_index: op_idx,
                        field: "wr weight_off",
                        offset: wr_w_off,
                        len: wb.len(),
                    });
                }
                c_i8 = checked_align_up_op(c_i8, 64, op_idx, "staged_weight wr align")?;
                c_i8 = checked_add(c_i8, wr_len, op_idx, "staged_weight wr cursor")?;
            }
            _ => {}
        }
    }
    Ok((c_i8, c_i16))
}

#[allow(clippy::too_many_arguments)]
fn stage_packed_i8(
    wb: &[u8],
    offset: u64,
    n: usize,
    k: usize,
    panel_nr: usize,
    panel_k_step: usize,
    op_index: usize,
    weights_out: &mut AlignedBuf<i8>,
    cursor: &mut usize,
) -> Result<(usize, usize), RuntimeError> {
    let n_pad = checked_align_up_op(n, panel_nr, op_index, "stage_packed_i8 n_pad")?;
    let k_pad = checked_align_up_op(k, panel_k_step, op_index, "stage_packed_i8 k_pad")?;
    let byte_len = checked_mul(n_pad, k_pad, op_index, "stage_packed_i8 n_pad*k_pad")?;
    let start_b = u64_to_usize_checked(offset, wb.len(), op_index, "weight_off")?;
    let end_b = checked_add(start_b, byte_len, op_index, "stage_packed_i8 end_b")?;
    if end_b > wb.len() {
        return Err(RuntimeError::InvalidOffset {
            op_index,
            field: "weight_off",
            offset,
            len: wb.len(),
        });
    }
    // Keep every staged matrix 64-byte aligned inside `weights_i8`.
    let w_start = checked_align_up_op(*cursor, 64, op_index, "stage_packed_i8 cursor")?;
    let w_end = checked_add(w_start, byte_len, op_index, "stage_packed_i8 w_end")?;
    debug_assert!(w_end <= weights_out.len());
    let dst = &mut weights_out.as_mut_slice()[w_start..w_end];
    for (d, &b) in dst.iter_mut().zip(&wb[start_b..end_b]) {
        *d = b as i8;
    }
    *cursor = w_end;
    Ok((w_start, byte_len))
}

#[allow(clippy::too_many_arguments)]
fn stage_packed_i16(
    wb: &[u8],
    offset: u64,
    n: usize,
    k: usize,
    panel_nr: usize,
    panel_k_step: usize,
    op_index: usize,
    weights_out: &mut AlignedBuf<i16>,
    cursor: &mut usize,
) -> Result<(usize, usize), RuntimeError> {
    let n_pad = checked_align_up_op(n, panel_nr, op_index, "stage_packed_i16 n_pad")?;
    let k_pad = checked_align_up_op(k, panel_k_step, op_index, "stage_packed_i16 k_pad")?;
    let elem_len = checked_mul(n_pad, k_pad, op_index, "stage_packed_i16 n_pad*k_pad")?;
    let byte_len = checked_mul(elem_len, 2, op_index, "stage_packed_i16 bytes")?;
    let start_b = u64_to_usize_checked(offset, wb.len(), op_index, "weight_off")?;
    let end_b = checked_add(start_b, byte_len, op_index, "stage_packed_i16 end_b")?;
    if end_b > wb.len() {
        return Err(RuntimeError::InvalidOffset {
            op_index,
            field: "weight_off",
            offset,
            len: wb.len(),
        });
    }
    // Keep every staged matrix 64-byte aligned (32 * 2 B = 64 B) inside `weights_i16`.
    let w_start = checked_align_up_op(*cursor, 32, op_index, "stage_packed_i16 cursor")?;
    let w_end = checked_add(w_start, elem_len, op_index, "stage_packed_i16 w_end")?;
    debug_assert!(w_end <= weights_out.len());
    let dst = &mut weights_out.as_mut_slice()[w_start..w_end];
    for (d, chunk) in dst.iter_mut().zip(wb[start_b..end_b].chunks_exact(2)) {
        *d = i16::from_le_bytes([chunk[0], chunk[1]]);
    }
    *cursor = w_end;
    Ok((w_start, elem_len))
}

fn read_cpunk_meta(
    wb: &[u8],
    meta_off: u64,
    n: usize,
    panel_nr: usize,
    op_index: usize,
) -> Result<CpunkMeta, RuntimeError> {
    let n_pad = checked_align_up_op(n, panel_nr, op_index, "cpunk meta n_pad")?;
    let stride = checked_mul(n_pad, 4, op_index, "cpunk meta stride")?;
    let total = checked_mul(stride, 4, op_index, "cpunk meta total")?;
    let base = u64_to_usize_checked(meta_off, wb.len(), op_index, "cpunk meta_off")?;
    let end = checked_add(base, total, op_index, "cpunk meta end")?;
    if end > wb.len() {
        return Err(RuntimeError::InvalidOffset {
            op_index,
            field: "cpunk meta_off",
            offset: meta_off,
            len: wb.len(),
        });
    }
    let o1 = checked_add(base, stride, op_index, "cpunk w_zp")?;
    let o2 = checked_add(o1, stride, op_index, "cpunk w_sums")?;
    let o3 = checked_add(o2, stride, op_index, "cpunk bias")?;
    Ok(CpunkMeta {
        w_s: read_f32_vec(wb, base, n, op_index, "w_s")?,
        w_zp: read_i32_vec(wb, o1, n, op_index, "w_zp")?,
        w_sums: read_i32_vec(wb, o2, n, op_index, "w_sums")?,
        bias: read_f32_vec(wb, o3, n, op_index, "bias")?,
    })
}

fn read_dnnrt_meta(
    wb: &[u8],
    meta_off: u64,
    n: usize,
    panel_nr: usize,
    op_index: usize,
) -> Result<DnnrtMeta, RuntimeError> {
    let n_pad = checked_align_up_op(n, panel_nr, op_index, "dnnrt meta n_pad")?;
    let stride = checked_mul(n_pad, 4, op_index, "dnnrt meta stride")?;
    let total = checked_mul(stride, 5, op_index, "dnnrt meta total")?;
    let base = u64_to_usize_checked(meta_off, wb.len(), op_index, "dnnrt meta_off")?;
    let end = checked_add(base, total, op_index, "dnnrt meta end")?;
    if end > wb.len() {
        return Err(RuntimeError::InvalidOffset {
            op_index,
            field: "dnnrt meta_off",
            offset: meta_off,
            len: wb.len(),
        });
    }
    let o1 = checked_add(base, stride, op_index, "dnnrt fv2")?;
    let o2 = checked_add(o1, stride, op_index, "dnnrt fv3")?;
    let o3 = checked_add(o2, stride, op_index, "dnnrt w_sums")?;
    let o4 = checked_add(o3, stride, op_index, "dnnrt bias")?;
    Ok(DnnrtMeta {
        fv1: read_f32_vec(wb, base, n, op_index, "fv1")?,
        fv2: read_f32_vec(wb, o1, n, op_index, "fv2")?,
        fv3: read_f32_vec(wb, o2, n, op_index, "fv3")?,
        w_sums: read_i32_vec(wb, o3, n, op_index, "w_sums")?,
        bias: read_f32_vec(wb, o4, n, op_index, "bias")?,
    })
}

fn read_f32_vec(
    buf: &[u8],
    offset: usize,
    count: usize,
    op_index: usize,
    field: &'static str,
) -> Result<Vec<f32>, RuntimeError> {
    let byte_len = checked_mul(count, 4, op_index, field)?;
    let end = checked_add(offset, byte_len, op_index, field)?;
    if end > buf.len() {
        return Err(RuntimeError::InvalidOffset {
            op_index,
            field,
            offset: offset as u64,
            len: buf.len(),
        });
    }
    Ok(buf[offset..end]
        .chunks_exact(4)
        .map(|c| f32::from_le_bytes([c[0], c[1], c[2], c[3]]))
        .collect())
}

fn read_i32_vec(
    buf: &[u8],
    offset: usize,
    count: usize,
    op_index: usize,
    field: &'static str,
) -> Result<Vec<i32>, RuntimeError> {
    let byte_len = checked_mul(count, 4, op_index, field)?;
    let end = checked_add(offset, byte_len, op_index, field)?;
    if end > buf.len() {
        return Err(RuntimeError::InvalidOffset {
            op_index,
            field,
            offset: offset as u64,
            len: buf.len(),
        });
    }
    Ok(buf[offset..end]
        .chunks_exact(4)
        .map(|c| i32::from_le_bytes([c[0], c[1], c[2], c[3]]))
        .collect())
}

fn read_u32_vec(
    buf: &[u8],
    offset: usize,
    count: usize,
    op_index: usize,
    field: &'static str,
) -> Result<Vec<u32>, RuntimeError> {
    let byte_len = checked_mul(count, 4, op_index, field)?;
    let end = checked_add(offset, byte_len, op_index, field)?;
    if end > buf.len() {
        return Err(RuntimeError::InvalidOffset {
            op_index,
            field,
            offset: offset as u64,
            len: buf.len(),
        });
    }
    Ok(buf[offset..end]
        .chunks_exact(4)
        .map(|c| u32::from_le_bytes([c[0], c[1], c[2], c[3]]))
        .collect())
}

fn read_u64_le(
    buf: &[u8],
    offset: usize,
    op_index: usize,
    field: &'static str,
) -> Result<u64, RuntimeError> {
    let end = checked_add(offset, 8, op_index, field)?;
    if end > buf.len() {
        return Err(RuntimeError::InvalidOffset {
            op_index,
            field,
            offset: offset as u64,
            len: buf.len(),
        });
    }
    let c = &buf[offset..end];
    Ok(u64::from_le_bytes([
        c[0], c[1], c[2], c[3], c[4], c[5], c[6], c[7],
    ]))
}
