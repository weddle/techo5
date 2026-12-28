//! Zero-dependency `ENE1` binary plan format parser, builder, validator, and weight packer.
//!
//! All parsing is strictly bounds-checked, alignment-checked, IEEE-CRC32-verified, and
//! completely free of `unsafe` transmutes on untrusted byte slices.

#![forbid(unsafe_code)]

pub mod pack;

pub use pack::{
    align_up, checked_align_up, compute_row_sums_i16_i32, compute_row_sums_i32, pack_i16_nr4_k8,
    pack_i8_nr4_k16, packed_i16_len, packed_i8_len, pad_k16, pad_k8, pad_nr4, pad_to,
    unpack_i16_nr4_k8, unpack_i8_nr4_k16, CACHE_LINE_BYTES, PANEL_K_STEP_I16, PANEL_K_STEP_I8,
    PANEL_NR,
};

use core::fmt;

/// Magic bytes identifying an `ENE1` binary plan file.
pub const ENE_MAGIC: [u8; 4] = *b"ENE1";
/// Supported major version.
pub const ENE_VERSION_MAJOR: u16 = 1;
/// Current minor version.
pub const ENE_VERSION_MINOR: u16 = 0;

/// Exact byte sizes of binary records.
pub const HEADER_SIZE: usize = 64;
pub const SECTION_ENTRY_SIZE: usize = 32;
pub const TENSOR_DESC_SIZE: usize = 32;
pub const STATE_SLOT_DESC_SIZE: usize = 32;
pub const OP_DESC_SIZE: usize = 64;
pub const IO_ENTRY_SIZE: usize = 16;

/// Header flag: model contains non-zero primed initial state in `PrimedStateInit`.
pub const FLAG_HAS_PRIMED_STATE: u32 = 1 << 0;
/// Header flag: all multi-byte numeric fields are little-endian.
pub const FLAG_LITTLE_ENDIAN: u32 = 1 << 1;
/// Header flag: IEEE CRC32 checksums are populated and enforced.
pub const FLAG_HAS_CRC32: u32 = 1 << 2;
/// Header flag: plan contains Pryon `dnnrt` `pryon_i8` / `qmat` ops.
pub const FLAG_DNNRT_QMAT_LAYOUT: u32 = 1 << 3;

/// Architecture targets encoded in `EneHeader::arch_target`.
pub const ARCH_GENERIC: u16 = 0;
pub const ARCH_ARMV7_NEON_A53: u16 = 1;
pub const ARCH_AARCH64_SDOT: u16 = 2;
pub const ARCH_X86_64_AVX2: u16 = 3;
pub const ARCH_X86_64_VNNI: u16 = 4;

/// Epilogue bit flags stored in `OpDesc::epilogue_flags`.
pub const EPILOGUE_RELU: u8 = 1 << 0;
pub const EPILOGUE_RES_ADD: u8 = 1 << 1;
pub const EPILOGUE_SOFTMAX: u8 = 1 << 2;
pub const EPILOGUE_SIGMOID: u8 = 1 << 3;
pub const EPILOGUE_GATE_GIFO: u8 = 1 << 4;
pub const EPILOGUE_DNNRT_QMAT: u8 = 1 << 5;
pub const EPILOGUE_FOLDED_POOL: u8 = 1 << 6;
pub const EPILOGUE_TANH: u8 = 1 << 7;

/// Tensor descriptor flags stored in `TensorDesc::flags`.
pub const TENSOR_FLAG_INTERMEDIATE: u8 = 0;
pub const TENSOR_FLAG_INPUT: u8 = 1 << 0;
pub const TENSOR_FLAG_OUTPUT: u8 = 1 << 1;
pub const TENSOR_FLAG_SCRATCH: u8 = 1 << 2;

/// Sentinel `src0` / `src1` / `dst` / `state_slot` index meaning "not present".
pub const NO_INDEX: u16 = u16::MAX;
pub const NO_TENSOR: u16 = u16::MAX;
pub const NO_STATE: u16 = u16::MAX;
/// Sentinel `StateSlotDesc::init_blob_offset` meaning zero-initialized.
pub const NO_INIT_BLOB: u32 = u32::MAX;
/// Sentinel `OpDesc` `weight_off` / `meta_off` / `aux_off` meaning unused.
pub const NO_OFFSET: u64 = u64::MAX;

/// Additional epilogue flag placed in `OpDesc::pad_flags` for fused `LogSoftmax`.
pub const PAD_FLAG_LOG_SOFTMAX: u16 = 1 << 8;

/// Precomputed IEEE CRC32 lookup table (reflected polynomial `0xEDB8_8320`).
const CRC32_TABLE: [u32; 256] = {
    let mut table = [0u32; 256];
    let mut i = 0usize;
    while i < 256 {
        let mut crc = i as u32;
        let mut bit = 0;
        while bit < 8 {
            if crc & 1 != 0 {
                crc = (crc >> 1) ^ 0xEDB8_8320;
            } else {
                crc >>= 1;
            }
            bit += 1;
        }
        table[i] = crc;
        i += 1;
    }
    table
};

/// Computes the standard IEEE 802.3 CRC32 checksum of `data`.
pub fn crc32_ieee(data: &[u8]) -> u32 {
    let mut crc = 0xFFFF_FFFFu32;
    for &b in data {
        let idx = ((crc ^ (b as u32)) & 0xFF) as usize;
        crc = (crc >> 8) ^ CRC32_TABLE[idx];
    }
    !crc
}

/// Errors produced while building or parsing an `.ene` file.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum EneError {
    Truncated { expected: usize, actual: usize },
    InvalidMagic([u8; 4]),
    UnsupportedVersion { major: u16, minor: u16 },
    InvalidPanelGeometry { panel_nr: u8, panel_k_step: u8 },
    MissingLittleEndianFlag,
    TotalSizeMismatch { header: u64, actual: usize },
    HeaderCrcMismatch { expected: u32, actual: u32 },
    PayloadCrcMismatch { expected: u32, actual: u32 },
    SectionCrcMismatch { kind: u32, expected: u32, actual: u32 },
    InvalidSectionKind(u32),
    DuplicateSection(SectionKind),
    SectionOutOfBounds { kind: u32, offset: u64, size: u64 },
    SectionOverlapsTable { kind: u32, offset: u64 },
    SectionUnaligned { kind: u32, offset: u64, align: u64 },
    SectionSizeNotMultiple { kind: SectionKind, size: u64, elem_size: usize },
    CountMismatch { kind: SectionKind, header_count: u32, section_count: u32 },
    InvalidDType(u8),
    InvalidStateSlotKind(u8),
    InvalidOpCode(u8),
    InvalidActKind(u32),
    TensorOutOfArena { id: u32, end: u64, arena_bytes: u32 },
    StateOutOfBank { name_hash: u32, end: u64, bank_bytes: u32 },
    StateInitOutOfBounds { name_hash: u32, end: u64, blob_bytes: usize },
    InvalidUtf8Metadata,
    WeightOffsetUnaligned { op_index: usize, offset: u64 },
    WeightOffsetOutOfBounds { op_index: usize, offset: u64, blob_bytes: usize },
    AuxOffsetOutOfBounds { op_index: usize, offset: u64, blob_bytes: usize },
    Overflow(&'static str),
}

impl fmt::Display for EneError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{self:?}")
    }
}

impl std::error::Error for EneError {}

/// Section types carried in the `ENE1` section table (`docs/03` §5.2).
#[repr(u32)]
#[derive(Clone, Copy, Debug, PartialEq, Eq, Hash)]
pub enum SectionKind {
    MetadataJson = 1,
    Tensors = 2,
    StateSlots = 3,
    Ops = 4,
    IoTable = 5,
    WeightBlob = 6,
    PrimedStateInit = 7,
    AuxF32Blob = 8,
}

impl SectionKind {
    pub fn from_u32(v: u32) -> Result<Self, EneError> {
        match v {
            1 => Ok(Self::MetadataJson),
            2 => Ok(Self::Tensors),
            3 => Ok(Self::StateSlots),
            4 => Ok(Self::Ops),
            5 => Ok(Self::IoTable),
            6 => Ok(Self::WeightBlob),
            7 => Ok(Self::PrimedStateInit),
            8 => Ok(Self::AuxF32Blob),
            _ => Err(EneError::InvalidSectionKind(v)),
        }
    }

    /// Returns `true` if this section requires 64-byte alignment for direct mmap SIMD loads.
    #[inline]
    pub const fn requires_cache_line_align(self) -> bool {
        matches!(
            self,
            Self::WeightBlob | Self::PrimedStateInit | Self::AuxF32Blob
        )
    }
}

/// Element data types used in `TensorDesc`, `StateSlotDesc`, and `OpDesc`.
#[repr(u8)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum DType {
    F32 = 0,
    I8 = 1,
    U8 = 2,
    I16 = 3,
    I32 = 4,
}

impl DType {
    pub fn from_u8(v: u8) -> Result<Self, EneError> {
        match v {
            0 => Ok(Self::F32),
            1 => Ok(Self::I8),
            2 => Ok(Self::U8),
            3 => Ok(Self::I16),
            4 => Ok(Self::I32),
            _ => Err(EneError::InvalidDType(v)),
        }
    }

    #[inline]
    pub const fn byte_width(self) -> usize {
        match self {
            Self::F32 | Self::I32 => 4,
            Self::I16 => 2,
            Self::I8 | Self::U8 => 1,
        }
    }
}

/// Kind of persistent state buffer slot.
#[repr(u8)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum StateSlotKind {
    RingConv = 0,
    LstmH = 1,
    LstmC = 2,
    ConvWindowYPrev = 3,
}

impl StateSlotKind {
    pub fn from_u8(v: u8) -> Result<Self, EneError> {
        match v {
            0 => Ok(Self::RingConv),
            1 => Ok(Self::LstmH),
            2 => Ok(Self::LstmC),
            3 => Ok(Self::ConvWindowYPrev),
            _ => Err(EneError::InvalidStateSlotKind(v)),
        }
    }
}

/// Supported operator opcodes matching `tools/ene_format.py` and `docs/03` §5.3 verbatim.
#[repr(u8)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum OpCode {
    /// Global input mean/inv-std normalization.
    GlobalNorm = 0,
    /// Streaming 1D depthwise conv with explicit ring-buffer state slot, stride 1/2, optional ReLU.
    DepthwiseConv1d = 1,
    /// NeMoRt CPUNK (`EPILOGUE_DNNRT_QMAT == 0`) or Pryon `dnnrt` `pryon_i8` (`EPILOGUE_DNNRT_QMAT != 0`) fused matmul.
    HybridGemmFused = 2,
    /// Fused 2D streaming quantized convolution (`NCHW`, `I8`/`I16`, optional BN `post_bias` in `aux_off`).
    HybridConv2dFused = 3,
    /// 1D max pooling over time rows.
    MaxPool1d = 4,
    /// 2D max pooling (`NCHW`, `param0 = h_in | (w_in << 16)`, `param1 = h_out | (w_out << 16)`).
    MaxPool2d = 5,
    /// Kaldi `[g, i, f, o]` (`EPILOGUE_GATE_GIFO`) or ONNX `[i, o, f, c]` LSTM step with packed `Wi`/`Wr`.
    LstmStepFused = 6,
    /// Unquantized `f32` affine transform (`x @ W^T + b`), writing to `dst[param0 .. param0 + m*n]`.
    AffineF32 = 7,
    /// Standalone activation or reduction selected by `ActKind` in `param0`.
    ElementwiseAct = 8,
    /// Index gather (`dst[i] = src0[idxs[i]]`) using `u32` indices from `AuxF32Blob`.
    SelectorAlias = 9,
    /// Contiguous slice copy.
    SliceCopy = 10,
}

impl OpCode {
    pub fn from_u8(v: u8) -> Result<Self, EneError> {
        match v {
            0 => Ok(Self::GlobalNorm),
            1 => Ok(Self::DepthwiseConv1d),
            2 => Ok(Self::HybridGemmFused),
            3 => Ok(Self::HybridConv2dFused),
            4 => Ok(Self::MaxPool1d),
            5 => Ok(Self::MaxPool2d),
            6 => Ok(Self::LstmStepFused),
            7 => Ok(Self::AffineF32),
            8 => Ok(Self::ElementwiseAct),
            9 => Ok(Self::SelectorAlias),
            10 => Ok(Self::SliceCopy),
            _ => Err(EneError::InvalidOpCode(v)),
        }
    }

    #[inline]
    pub const fn uses_packed_weights(self) -> bool {
        matches!(
            self,
            Self::HybridGemmFused | Self::HybridConv2dFused | Self::LstmStepFused
        )
    }
}

/// Activation / reduction sub-opcode stored in `OpDesc::param0` for `OpCode::ElementwiseAct`.
#[repr(u8)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ActKind {
    Relu = 0,
    Sigmoid = 1,
    Tanh = 2,
    Softmax = 3,
    ReduceMax = 4,
}

impl ActKind {
    pub fn from_u32(v: u32) -> Result<Self, EneError> {
        match v {
            0 => Ok(Self::Relu),
            1 => Ok(Self::Sigmoid),
            2 => Ok(Self::Tanh),
            3 => Ok(Self::Softmax),
            4 => Ok(Self::ReduceMax),
            _ => Err(EneError::InvalidActKind(v)),
        }
    }
}

/// 64-byte `ENE1` file header (exact single Cortex-A53 cache line).
#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct EneHeader {
    pub magic: [u8; 4],
    pub version_major: u16,
    pub version_minor: u16,
    pub flags: u32,
    pub arch_target: u16,
    pub panel_nr: u8,
    pub panel_k_step: u8,
    pub section_count: u32,
    pub op_count: u32,
    pub tensor_count: u32,
    pub state_slot_count: u32,
    pub peak_arena_bytes: u32,
    pub state_bank_bytes: u32,
    pub max_batch_m: u16,
    pub step_ms_x10: u16,
    pub reserved: u32,
    pub total_file_bytes: u64,
    pub payload_crc32: u32,
    pub header_crc32: u32,
}

impl EneHeader {
    pub fn to_le_bytes(&self) -> [u8; HEADER_SIZE] {
        let mut buf = [0u8; HEADER_SIZE];
        buf[0x00..0x04].copy_from_slice(&self.magic);
        buf[0x04..0x06].copy_from_slice(&self.version_major.to_le_bytes());
        buf[0x06..0x08].copy_from_slice(&self.version_minor.to_le_bytes());
        buf[0x08..0x0C].copy_from_slice(&self.flags.to_le_bytes());
        buf[0x0C..0x0E].copy_from_slice(&self.arch_target.to_le_bytes());
        buf[0x0E] = self.panel_nr;
        buf[0x0F] = self.panel_k_step;
        buf[0x10..0x14].copy_from_slice(&self.section_count.to_le_bytes());
        buf[0x14..0x18].copy_from_slice(&self.op_count.to_le_bytes());
        buf[0x18..0x1C].copy_from_slice(&self.tensor_count.to_le_bytes());
        buf[0x1C..0x20].copy_from_slice(&self.state_slot_count.to_le_bytes());
        buf[0x20..0x24].copy_from_slice(&self.peak_arena_bytes.to_le_bytes());
        buf[0x24..0x28].copy_from_slice(&self.state_bank_bytes.to_le_bytes());
        buf[0x28..0x2A].copy_from_slice(&self.max_batch_m.to_le_bytes());
        buf[0x2A..0x2C].copy_from_slice(&self.step_ms_x10.to_le_bytes());
        buf[0x2C..0x30].copy_from_slice(&self.reserved.to_le_bytes());
        buf[0x30..0x38].copy_from_slice(&self.total_file_bytes.to_le_bytes());
        buf[0x38..0x3C].copy_from_slice(&self.payload_crc32.to_le_bytes());
        buf[0x3C..0x40].copy_from_slice(&self.header_crc32.to_le_bytes());
        buf
    }

    pub fn from_le_bytes(buf: &[u8]) -> Result<Self, EneError> {
        if buf.len() < HEADER_SIZE {
            return Err(EneError::Truncated {
                expected: HEADER_SIZE,
                actual: buf.len(),
            });
        }
        let magic = [buf[0], buf[1], buf[2], buf[3]];
        Ok(Self {
            magic,
            version_major: read_u16(buf, 0x04),
            version_minor: read_u16(buf, 0x06),
            flags: read_u32(buf, 0x08),
            arch_target: read_u16(buf, 0x0C),
            panel_nr: buf[0x0E],
            panel_k_step: buf[0x0F],
            section_count: read_u32(buf, 0x10),
            op_count: read_u32(buf, 0x14),
            tensor_count: read_u32(buf, 0x18),
            state_slot_count: read_u32(buf, 0x1C),
            peak_arena_bytes: read_u32(buf, 0x20),
            state_bank_bytes: read_u32(buf, 0x24),
            max_batch_m: read_u16(buf, 0x28),
            step_ms_x10: read_u16(buf, 0x2A),
            reserved: read_u32(buf, 0x2C),
            total_file_bytes: read_u64(buf, 0x30),
            payload_crc32: read_u32(buf, 0x38),
            header_crc32: read_u32(buf, 0x3C),
        })
    }
}

/// 32-byte section table entry immediately following `EneHeader`.
#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct SectionEntry {
    pub kind: u32,
    pub flags: u32,
    pub offset: u64,
    pub size_bytes: u64,
    pub elem_count: u32,
    pub crc32: u32,
}

impl SectionEntry {
    pub fn to_le_bytes(&self) -> [u8; SECTION_ENTRY_SIZE] {
        let mut buf = [0u8; SECTION_ENTRY_SIZE];
        buf[0x00..0x04].copy_from_slice(&self.kind.to_le_bytes());
        buf[0x04..0x08].copy_from_slice(&self.flags.to_le_bytes());
        buf[0x08..0x10].copy_from_slice(&self.offset.to_le_bytes());
        buf[0x10..0x18].copy_from_slice(&self.size_bytes.to_le_bytes());
        buf[0x18..0x1C].copy_from_slice(&self.elem_count.to_le_bytes());
        buf[0x1C..0x20].copy_from_slice(&self.crc32.to_le_bytes());
        buf
    }

    pub fn from_le_bytes(buf: &[u8]) -> Result<Self, EneError> {
        if buf.len() < SECTION_ENTRY_SIZE {
            return Err(EneError::Truncated {
                expected: SECTION_ENTRY_SIZE,
                actual: buf.len(),
            });
        }
        Ok(Self {
            kind: read_u32(buf, 0x00),
            flags: read_u32(buf, 0x04),
            offset: read_u64(buf, 0x08),
            size_bytes: read_u64(buf, 0x10),
            elem_count: read_u32(buf, 0x18),
            crc32: read_u32(buf, 0x1C),
        })
    }
}

/// 32-byte activation arena tensor descriptor.
#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct TensorDesc {
    pub arena_offset: u32,
    pub byte_len: u32,
    pub dims: [u16; 4],
    pub dtype: u8,
    pub flags: u8,
    pub reserved: u16,
    pub id: u32,
    pub name_hash: u32,
    pub reserved2: u32,
}

impl TensorDesc {
    pub fn to_le_bytes(&self) -> [u8; TENSOR_DESC_SIZE] {
        let mut buf = [0u8; TENSOR_DESC_SIZE];
        buf[0x00..0x04].copy_from_slice(&self.arena_offset.to_le_bytes());
        buf[0x04..0x08].copy_from_slice(&self.byte_len.to_le_bytes());
        buf[0x08..0x0A].copy_from_slice(&self.dims[0].to_le_bytes());
        buf[0x0A..0x0C].copy_from_slice(&self.dims[1].to_le_bytes());
        buf[0x0C..0x0E].copy_from_slice(&self.dims[2].to_le_bytes());
        buf[0x0E..0x10].copy_from_slice(&self.dims[3].to_le_bytes());
        buf[0x10] = self.dtype;
        buf[0x11] = self.flags;
        buf[0x12..0x14].copy_from_slice(&self.reserved.to_le_bytes());
        buf[0x14..0x18].copy_from_slice(&self.id.to_le_bytes());
        buf[0x18..0x1C].copy_from_slice(&self.name_hash.to_le_bytes());
        buf[0x1C..0x20].copy_from_slice(&self.reserved2.to_le_bytes());
        buf
    }

    pub fn from_le_bytes(buf: &[u8]) -> Result<Self, EneError> {
        if buf.len() < TENSOR_DESC_SIZE {
            return Err(EneError::Truncated {
                expected: TENSOR_DESC_SIZE,
                actual: buf.len(),
            });
        }
        Ok(Self {
            arena_offset: read_u32(buf, 0x00),
            byte_len: read_u32(buf, 0x04),
            dims: [
                read_u16(buf, 0x08),
                read_u16(buf, 0x0A),
                read_u16(buf, 0x0C),
                read_u16(buf, 0x0E),
            ],
            dtype: buf[0x10],
            flags: buf[0x11],
            reserved: read_u16(buf, 0x12),
            id: read_u32(buf, 0x14),
            name_hash: read_u32(buf, 0x18),
            reserved2: read_u32(buf, 0x1C),
        })
    }
}

/// 32-byte persistent state slot descriptor (ring buffer, LSTM `h`/`c`, or `ConvWindow`).
#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct StateSlotDesc {
    pub bank_offset: u32,
    pub byte_len: u32,
    pub init_blob_offset: u32,
    pub rows: u16,
    pub cols: u16,
    pub dtype: u8,
    pub kind: u8,
    pub reserved: u16,
    pub pair_id: u32,
    pub name_hash: u32,
    pub reserved2: u32,
}

impl StateSlotDesc {
    pub fn to_le_bytes(&self) -> [u8; STATE_SLOT_DESC_SIZE] {
        let mut buf = [0u8; STATE_SLOT_DESC_SIZE];
        buf[0x00..0x04].copy_from_slice(&self.bank_offset.to_le_bytes());
        buf[0x04..0x08].copy_from_slice(&self.byte_len.to_le_bytes());
        buf[0x08..0x0C].copy_from_slice(&self.init_blob_offset.to_le_bytes());
        buf[0x0C..0x0E].copy_from_slice(&self.rows.to_le_bytes());
        buf[0x0E..0x10].copy_from_slice(&self.cols.to_le_bytes());
        buf[0x10] = self.dtype;
        buf[0x11] = self.kind;
        buf[0x12..0x14].copy_from_slice(&self.reserved.to_le_bytes());
        buf[0x14..0x18].copy_from_slice(&self.pair_id.to_le_bytes());
        buf[0x18..0x1C].copy_from_slice(&self.name_hash.to_le_bytes());
        buf[0x1C..0x20].copy_from_slice(&self.reserved2.to_le_bytes());
        buf
    }

    pub fn from_le_bytes(buf: &[u8]) -> Result<Self, EneError> {
        if buf.len() < STATE_SLOT_DESC_SIZE {
            return Err(EneError::Truncated {
                expected: STATE_SLOT_DESC_SIZE,
                actual: buf.len(),
            });
        }
        Ok(Self {
            bank_offset: read_u32(buf, 0x00),
            byte_len: read_u32(buf, 0x04),
            init_blob_offset: read_u32(buf, 0x08),
            rows: read_u16(buf, 0x0C),
            cols: read_u16(buf, 0x0E),
            dtype: buf[0x10],
            kind: buf[0x11],
            reserved: read_u16(buf, 0x12),
            pair_id: read_u32(buf, 0x14),
            name_hash: read_u32(buf, 0x18),
            reserved2: read_u32(buf, 0x1C),
        })
    }
}

/// 64-byte static execution-plan operator descriptor.
///
/// For `OpCode::LstmStepFused`:
/// - `weight_off`: 64-byte-aligned offset of packed `Wi` weights in `WeightBlob`.
/// - `meta_off`: 64-byte-aligned offset of `Wi` metadata (`dnnrt` when `EPILOGUE_DNNRT_QMAT != 0`, else NeMoRt CPUNK).
/// - `aux_off`: offset into `AuxF32Blob` holding `<QQ` `(wr_weight_off, wr_meta_off)` in `WeightBlob`.
/// - `state_slot`: `h` state slot index (paired with `c` via `StateSlotDesc::pair_id`).
/// - `param0`: `hidden_size`.
/// - `param1`: scratch tensor ID for the `4 * hidden_size` gate buffer.
///
/// For `OpCode::HybridConv2dFused` (`NCHW`):
/// - `src0` `[1, C_in, H_in, W_in]`, `dst` `[1, C_out, H_out, W_out]`, `state_slot` (`RingConv` or `NO_STATE`).
/// - `m = H_out * W_out`, `k = C_in * k_h * k_w`, `n = C_out`.
/// - `aux_off`: optional 64-byte-aligned `f32[C_out]` BN `post_bias` offset added after ReLU (`NO_OFFSET` if absent).
/// - `param0 = c_in | (h_in << 16)`, `param1 = w_in | (h_out << 16)`, `reserved2 = w_out | (h_state << 16)`.
///
/// For `OpCode::MaxPool2d` (`NCHW`):
/// - `m = H_out * W_out`, `k = C`, `n = C`, `param0 = h_in | (w_in << 16)`, `param1 = h_out | (w_out << 16)`.
#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct OpDesc {
    pub opcode: u8,
    pub epilogue_flags: u8,
    pub quant_dtype: u8,
    pub reserved: u8,
    pub src0: u16,
    pub src1: u16,
    pub dst: u16,
    pub state_slot: u16,
    pub m: u16,
    pub k: u16,
    pub n: u16,
    pub k_h: u8,
    pub k_w: u8,
    pub s_h: u8,
    pub s_w: u8,
    pub pad_flags: u16,
    pub weight_off: u64,
    pub meta_off: u64,
    pub aux_off: u64,
    pub param0: u32,
    pub param1: u32,
    pub reserved2: u64,
}

impl Default for OpDesc {
    fn default() -> Self {
        Self {
            opcode: OpCode::SliceCopy as u8,
            epilogue_flags: 0,
            quant_dtype: DType::I8 as u8,
            reserved: 0,
            src0: NO_TENSOR,
            src1: NO_TENSOR,
            dst: NO_TENSOR,
            state_slot: NO_STATE,
            m: 0,
            k: 0,
            n: 0,
            k_h: 0,
            k_w: 0,
            s_h: 0,
            s_w: 0,
            pad_flags: 0,
            weight_off: NO_OFFSET,
            meta_off: NO_OFFSET,
            aux_off: NO_OFFSET,
            param0: 0,
            param1: 0,
            reserved2: 0,
        }
    }
}

impl OpDesc {
    pub fn to_le_bytes(&self) -> [u8; OP_DESC_SIZE] {
        let mut buf = [0u8; OP_DESC_SIZE];
        buf[0x00] = self.opcode;
        buf[0x01] = self.epilogue_flags;
        buf[0x02] = self.quant_dtype;
        buf[0x03] = self.reserved;
        buf[0x04..0x06].copy_from_slice(&self.src0.to_le_bytes());
        buf[0x06..0x08].copy_from_slice(&self.src1.to_le_bytes());
        buf[0x08..0x0A].copy_from_slice(&self.dst.to_le_bytes());
        buf[0x0A..0x0C].copy_from_slice(&self.state_slot.to_le_bytes());
        buf[0x0C..0x0E].copy_from_slice(&self.m.to_le_bytes());
        buf[0x0E..0x10].copy_from_slice(&self.k.to_le_bytes());
        buf[0x10..0x12].copy_from_slice(&self.n.to_le_bytes());
        buf[0x12] = self.k_h;
        buf[0x13] = self.k_w;
        buf[0x14] = self.s_h;
        buf[0x15] = self.s_w;
        buf[0x16..0x18].copy_from_slice(&self.pad_flags.to_le_bytes());
        buf[0x18..0x20].copy_from_slice(&self.weight_off.to_le_bytes());
        buf[0x20..0x28].copy_from_slice(&self.meta_off.to_le_bytes());
        buf[0x28..0x30].copy_from_slice(&self.aux_off.to_le_bytes());
        buf[0x30..0x34].copy_from_slice(&self.param0.to_le_bytes());
        buf[0x34..0x38].copy_from_slice(&self.param1.to_le_bytes());
        buf[0x38..0x40].copy_from_slice(&self.reserved2.to_le_bytes());
        buf
    }

    pub fn from_le_bytes(buf: &[u8]) -> Result<Self, EneError> {
        if buf.len() < OP_DESC_SIZE {
            return Err(EneError::Truncated {
                expected: OP_DESC_SIZE,
                actual: buf.len(),
            });
        }
        Ok(Self {
            opcode: buf[0x00],
            epilogue_flags: buf[0x01],
            quant_dtype: buf[0x02],
            reserved: buf[0x03],
            src0: read_u16(buf, 0x04),
            src1: read_u16(buf, 0x06),
            dst: read_u16(buf, 0x08),
            state_slot: read_u16(buf, 0x0A),
            m: read_u16(buf, 0x0C),
            k: read_u16(buf, 0x0E),
            n: read_u16(buf, 0x10),
            k_h: buf[0x12],
            k_w: buf[0x13],
            s_h: buf[0x14],
            s_w: buf[0x15],
            pad_flags: read_u16(buf, 0x16),
            weight_off: read_u64(buf, 0x18),
            meta_off: read_u64(buf, 0x20),
            aux_off: read_u64(buf, 0x28),
            param0: read_u32(buf, 0x30),
            param1: read_u32(buf, 0x34),
            reserved2: read_u64(buf, 0x38),
        })
    }

    #[inline]
    pub fn op_code(&self) -> Result<OpCode, EneError> {
        OpCode::from_u8(self.opcode)
    }

    #[inline]
    pub fn has_relu(&self) -> bool {
        self.epilogue_flags & EPILOGUE_RELU != 0
    }

    #[inline]
    pub fn has_residual(&self) -> bool {
        self.epilogue_flags & EPILOGUE_RES_ADD != 0
    }

    #[inline]
    pub fn has_softmax(&self) -> bool {
        self.epilogue_flags & EPILOGUE_SOFTMAX != 0
    }

    #[inline]
    pub fn has_sigmoid(&self) -> bool {
        self.epilogue_flags & EPILOGUE_SIGMOID != 0
    }

    #[inline]
    pub fn has_dnnrt_qmat(&self) -> bool {
        self.epilogue_flags & EPILOGUE_DNNRT_QMAT != 0
    }

    #[inline]
    pub fn has_log_softmax(&self) -> bool {
        self.pad_flags & PAD_FLAG_LOG_SOFTMAX != 0
    }
}

/// 16-byte input/output table record matching `tools/ene_format.py` (`<IBBH4H`).
#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct IoEntry {
    pub tensor_id: u32,
    pub direction: u8,
    pub rank: u8,
    pub reserved: u16,
    pub dims: [u16; 4],
}

impl IoEntry {
    pub fn to_le_bytes(&self) -> [u8; IO_ENTRY_SIZE] {
        let mut buf = [0u8; IO_ENTRY_SIZE];
        buf[0x00..0x04].copy_from_slice(&self.tensor_id.to_le_bytes());
        buf[0x04] = self.direction;
        buf[0x05] = self.rank;
        buf[0x06..0x08].copy_from_slice(&self.reserved.to_le_bytes());
        buf[0x08..0x0A].copy_from_slice(&self.dims[0].to_le_bytes());
        buf[0x0A..0x0C].copy_from_slice(&self.dims[1].to_le_bytes());
        buf[0x0C..0x0E].copy_from_slice(&self.dims[2].to_le_bytes());
        buf[0x0E..0x10].copy_from_slice(&self.dims[3].to_le_bytes());
        buf
    }

    pub fn from_le_bytes(buf: &[u8]) -> Result<Self, EneError> {
        if buf.len() < IO_ENTRY_SIZE {
            return Err(EneError::Truncated {
                expected: IO_ENTRY_SIZE,
                actual: buf.len(),
            });
        }
        Ok(Self {
            tensor_id: read_u32(buf, 0x00),
            direction: buf[0x04],
            rank: buf[0x05],
            reserved: read_u16(buf, 0x06),
            dims: [
                read_u16(buf, 0x08),
                read_u16(buf, 0x0A),
                read_u16(buf, 0x0C),
                read_u16(buf, 0x0E),
            ],
        })
    }
}

// Compile-time checks guaranteeing exact C-layout record sizes.
const _: () = {
    assert!(core::mem::size_of::<EneHeader>() == HEADER_SIZE);
    assert!(core::mem::size_of::<SectionEntry>() == SECTION_ENTRY_SIZE);
    assert!(core::mem::size_of::<TensorDesc>() == TENSOR_DESC_SIZE);
    assert!(core::mem::size_of::<StateSlotDesc>() == STATE_SLOT_DESC_SIZE);
    assert!(core::mem::size_of::<OpDesc>() == OP_DESC_SIZE);
    assert!(core::mem::size_of::<IoEntry>() == IO_ENTRY_SIZE);
};

#[inline]
fn read_u16(buf: &[u8], off: usize) -> u16 {
    u16::from_le_bytes([buf[off], buf[off + 1]])
}

#[inline]
fn read_u32(buf: &[u8], off: usize) -> u32 {
    u32::from_le_bytes([buf[off], buf[off + 1], buf[off + 2], buf[off + 3]])
}

#[inline]
fn read_u64(buf: &[u8], off: usize) -> u64 {
    u64::from_le_bytes([
        buf[off],
        buf[off + 1],
        buf[off + 2],
        buf[off + 3],
        buf[off + 4],
        buf[off + 5],
        buf[off + 6],
        buf[off + 7],
    ])
}

/// Validated zero-copy view over an `ENE1` byte buffer (e.g., from `mmap`).
#[derive(Clone, Debug)]
pub struct EneFile<'a> {
    bytes: &'a [u8],
    header: EneHeader,
    sections: Vec<SectionEntry>,
}

impl<'a> EneFile<'a> {
    /// Parses and strictly validates an `ENE1` binary plan buffer.
    pub fn parse(bytes: &'a [u8]) -> Result<Self, EneError> {
        let header = EneHeader::from_le_bytes(bytes)?;
        if header.magic != ENE_MAGIC {
            return Err(EneError::InvalidMagic(header.magic));
        }
        if header.version_major != ENE_VERSION_MAJOR {
            return Err(EneError::UnsupportedVersion {
                major: header.version_major,
                minor: header.version_minor,
            });
        }
        if header.panel_nr == 0
            || !header.panel_nr.is_power_of_two()
            || header.panel_k_step == 0
            || !header.panel_k_step.is_power_of_two()
        {
            return Err(EneError::InvalidPanelGeometry {
                panel_nr: header.panel_nr,
                panel_k_step: header.panel_k_step,
            });
        }
        if header.flags & FLAG_LITTLE_ENDIAN == 0 {
            return Err(EneError::MissingLittleEndianFlag);
        }
        if header.total_file_bytes != bytes.len() as u64 {
            return Err(EneError::TotalSizeMismatch {
                header: header.total_file_bytes,
                actual: bytes.len(),
            });
        }

        let check_crc = header.flags & FLAG_HAS_CRC32 != 0;
        if check_crc {
            let actual_hdr_crc = crc32_ieee(&bytes[..0x3C]);
            if actual_hdr_crc != header.header_crc32 {
                return Err(EneError::HeaderCrcMismatch {
                    expected: header.header_crc32,
                    actual: actual_hdr_crc,
                });
            }
            let actual_payload_crc = crc32_ieee(&bytes[HEADER_SIZE..]);
            if actual_payload_crc != header.payload_crc32 {
                return Err(EneError::PayloadCrcMismatch {
                    expected: header.payload_crc32,
                    actual: actual_payload_crc,
                });
            }
        }

        let sec_table_len = (header.section_count as usize)
            .checked_mul(SECTION_ENTRY_SIZE)
            .ok_or(EneError::Overflow("section table size"))?;
        let table_end = HEADER_SIZE
            .checked_add(sec_table_len)
            .ok_or(EneError::Overflow("section table end"))?;
        if table_end > bytes.len() {
            return Err(EneError::Truncated {
                expected: table_end,
                actual: bytes.len(),
            });
        }

        let mut sections = Vec::with_capacity(header.section_count as usize);
        let mut seen = [false; 9];
        let mut tensor_sec: Option<SectionEntry> = None;
        let mut state_sec: Option<SectionEntry> = None;
        let mut op_sec: Option<SectionEntry> = None;
        let mut io_sec: Option<SectionEntry> = None;
        let mut weight_sec: Option<SectionEntry> = None;
        let mut init_sec: Option<SectionEntry> = None;
        let mut aux_sec: Option<SectionEntry> = None;
        let mut meta_sec: Option<SectionEntry> = None;

        for i in 0..header.section_count as usize {
            let off = HEADER_SIZE + i * SECTION_ENTRY_SIZE;
            let entry = SectionEntry::from_le_bytes(&bytes[off..off + SECTION_ENTRY_SIZE])?;
            let kind = SectionKind::from_u32(entry.kind)?;
            let kind_idx = kind as usize;
            if seen[kind_idx] {
                return Err(EneError::DuplicateSection(kind));
            }
            seen[kind_idx] = true;

            if entry.size_bytes > 0 && entry.offset < table_end as u64 {
                return Err(EneError::SectionOverlapsTable {
                    kind: entry.kind,
                    offset: entry.offset,
                });
            }
            let end = entry
                .offset
                .checked_add(entry.size_bytes)
                .ok_or(EneError::Overflow("section end"))?;
            if end > bytes.len() as u64 {
                return Err(EneError::SectionOutOfBounds {
                    kind: entry.kind,
                    offset: entry.offset,
                    size: entry.size_bytes,
                });
            }
            if kind.requires_cache_line_align() && entry.offset % (CACHE_LINE_BYTES as u64) != 0 {
                return Err(EneError::SectionUnaligned {
                    kind: entry.kind,
                    offset: entry.offset,
                    align: CACHE_LINE_BYTES as u64,
                });
            }
            if check_crc {
                let slice = &bytes[entry.offset as usize..end as usize];
                let actual_crc = crc32_ieee(slice);
                if actual_crc != entry.crc32 {
                    return Err(EneError::SectionCrcMismatch {
                        kind: entry.kind,
                        expected: entry.crc32,
                        actual: actual_crc,
                    });
                }
            }

            match kind {
                SectionKind::Tensors => tensor_sec = Some(entry),
                SectionKind::StateSlots => state_sec = Some(entry),
                SectionKind::Ops => op_sec = Some(entry),
                SectionKind::IoTable => io_sec = Some(entry),
                SectionKind::WeightBlob => weight_sec = Some(entry),
                SectionKind::PrimedStateInit => init_sec = Some(entry),
                SectionKind::AuxF32Blob => aux_sec = Some(entry),
                SectionKind::MetadataJson => meta_sec = Some(entry),
            }
            sections.push(entry);
        }

        // Validate counts and record alignment against header declarations.
        validate_record_section(
            SectionKind::Tensors,
            tensor_sec,
            TENSOR_DESC_SIZE,
            header.tensor_count,
        )?;
        validate_record_section(
            SectionKind::StateSlots,
            state_sec,
            STATE_SLOT_DESC_SIZE,
            header.state_slot_count,
        )?;
        validate_record_section(
            SectionKind::Ops,
            op_sec,
            OP_DESC_SIZE,
            header.op_count,
        )?;
        if let Some(sec) = io_sec {
            if sec.size_bytes % (IO_ENTRY_SIZE as u64) != 0 {
                return Err(EneError::SectionSizeNotMultiple {
                    kind: SectionKind::IoTable,
                    size: sec.size_bytes,
                    elem_size: IO_ENTRY_SIZE,
                });
            }
            let count = (sec.size_bytes / IO_ENTRY_SIZE as u64) as u32;
            if sec.elem_count != count {
                return Err(EneError::CountMismatch {
                    kind: SectionKind::IoTable,
                    header_count: sec.elem_count,
                    section_count: count,
                });
            }
        }

        if let Some(sec) = meta_sec {
            let slice = section_slice(bytes, sec);
            core::str::from_utf8(slice).map_err(|_| EneError::InvalidUtf8Metadata)?;
        }

        let weight_len = weight_sec.map_or(0usize, |s| s.size_bytes as usize);
        let init_len = init_sec.map_or(0usize, |s| s.size_bytes as usize);
        let aux_len = aux_sec.map_or(0usize, |s| s.size_bytes as usize);

        if let Some(sec) = tensor_sec {
            for chunk in section_slice(bytes, sec).chunks_exact(TENSOR_DESC_SIZE) {
                let td = TensorDesc::from_le_bytes(chunk)?;
                let _ = DType::from_u8(td.dtype)?;
                let end = (td.arena_offset as u64) + (td.byte_len as u64);
                if end > header.peak_arena_bytes as u64 {
                    return Err(EneError::TensorOutOfArena {
                        id: td.id,
                        end,
                        arena_bytes: header.peak_arena_bytes,
                    });
                }
            }
        }

        if let Some(sec) = state_sec {
            for chunk in section_slice(bytes, sec).chunks_exact(STATE_SLOT_DESC_SIZE) {
                let sd = StateSlotDesc::from_le_bytes(chunk)?;
                let _ = DType::from_u8(sd.dtype)?;
                let _ = StateSlotKind::from_u8(sd.kind)?;
                let end = (sd.bank_offset as u64) + (sd.byte_len as u64);
                if end > header.state_bank_bytes as u64 {
                    return Err(EneError::StateOutOfBank {
                        name_hash: sd.name_hash,
                        end,
                        bank_bytes: header.state_bank_bytes,
                    });
                }
                if sd.init_blob_offset != NO_INIT_BLOB {
                    let init_end = (sd.init_blob_offset as u64) + (sd.byte_len as u64);
                    if init_end > init_len as u64 {
                        return Err(EneError::StateInitOutOfBounds {
                            name_hash: sd.name_hash,
                            end: init_end,
                            blob_bytes: init_len,
                        });
                    }
                }
            }
        }

        if let Some(sec) = op_sec {
            for (idx, chunk) in section_slice(bytes, sec)
                .chunks_exact(OP_DESC_SIZE)
                .enumerate()
            {
                let op = OpDesc::from_le_bytes(chunk)?;
                let code = op.op_code()?;
                let _ = DType::from_u8(op.quant_dtype)?;
                if code.uses_packed_weights() {
                    if op.weight_off != NO_OFFSET {
                        if weight_len == 0 || op.weight_off >= weight_len as u64 {
                            return Err(EneError::WeightOffsetOutOfBounds {
                                op_index: idx,
                                offset: op.weight_off,
                                blob_bytes: weight_len,
                            });
                        }
                        if op.weight_off % (CACHE_LINE_BYTES as u64) != 0 {
                            return Err(EneError::WeightOffsetUnaligned {
                                op_index: idx,
                                offset: op.weight_off,
                            });
                        }
                    }
                    // In canonical ENE1 v1.0 (`tools/pack_ene.py` `add_packed_nemort_gemm_weights` /
                    // `add_packed_dnnrt_weights`), `meta_off` is stored 64-byte aligned in WeightBlob.
                    if op.meta_off != NO_OFFSET {
                        if weight_len == 0 || op.meta_off >= weight_len as u64 {
                            return Err(EneError::WeightOffsetOutOfBounds {
                                op_index: idx,
                                offset: op.meta_off,
                                blob_bytes: weight_len,
                            });
                        }
                        if op.meta_off % (CACHE_LINE_BYTES as u64) != 0 {
                            return Err(EneError::WeightOffsetUnaligned {
                                op_index: idx,
                                offset: op.meta_off,
                            });
                        }
                    }
                }
                if code == OpCode::LstmStepFused && op.aux_off != NO_OFFSET {
                    let aux_end = op
                        .aux_off
                        .checked_add(16)
                        .ok_or(EneError::Overflow("lstm aux_off"))?;
                    if aux_end > aux_len as u64 {
                        return Err(EneError::AuxOffsetOutOfBounds {
                            op_index: idx,
                            offset: op.aux_off,
                            blob_bytes: aux_len,
                        });
                    }
                    if let Some(asec) = aux_sec {
                        let aux_slice = section_slice(bytes, asec);
                        let aoff = op.aux_off as usize;
                        let wr_weight_off = read_u64(aux_slice, aoff);
                        let wr_meta_off = read_u64(aux_slice, aoff + 8);
                        if wr_weight_off != NO_OFFSET {
                            if weight_len == 0 || wr_weight_off >= weight_len as u64 {
                                return Err(EneError::WeightOffsetOutOfBounds {
                                    op_index: idx,
                                    offset: wr_weight_off,
                                    blob_bytes: weight_len,
                                });
                            }
                            if wr_weight_off % (CACHE_LINE_BYTES as u64) != 0 {
                                return Err(EneError::WeightOffsetUnaligned {
                                    op_index: idx,
                                    offset: wr_weight_off,
                                });
                            }
                        }
                        if wr_meta_off != NO_OFFSET {
                            if weight_len == 0 || wr_meta_off >= weight_len as u64 {
                                return Err(EneError::WeightOffsetOutOfBounds {
                                    op_index: idx,
                                    offset: wr_meta_off,
                                    blob_bytes: weight_len,
                                });
                            }
                            if wr_meta_off % (CACHE_LINE_BYTES as u64) != 0 {
                                return Err(EneError::WeightOffsetUnaligned {
                                    op_index: idx,
                                    offset: wr_meta_off,
                                });
                            }
                        }
                    }
                }
                if code == OpCode::HybridConv2dFused && op.aux_off != NO_OFFSET {
                    let post_bytes = (op.n as u64)
                        .checked_mul(4)
                        .ok_or(EneError::Overflow("conv2d post_bias bytes"))?;
                    let aux_end = op
                        .aux_off
                        .checked_add(post_bytes)
                        .ok_or(EneError::Overflow("conv2d aux_off"))?;
                    if aux_end > aux_len as u64 {
                        return Err(EneError::AuxOffsetOutOfBounds {
                            op_index: idx,
                            offset: op.aux_off,
                            blob_bytes: aux_len,
                        });
                    }
                }
                if code == OpCode::ElementwiseAct {
                    let _ = ActKind::from_u32(op.param0)?;
                }
            }
        }

        Ok(Self {
            bytes,
            header,
            sections,
        })
    }

    #[inline]
    pub fn header(&self) -> &EneHeader {
        &self.header
    }

    #[inline]
    pub fn sections(&self) -> &[SectionEntry] {
        &self.sections
    }

    pub fn section(&self, kind: SectionKind) -> Option<&'a [u8]> {
        self.sections
            .iter()
            .find(|s| s.kind == kind as u32)
            .map(|s| section_slice(self.bytes, *s))
    }

    pub fn weight_blob(&self) -> &'a [u8] {
        self.section(SectionKind::WeightBlob).unwrap_or(&[])
    }

    pub fn aux_f32_blob(&self) -> &'a [u8] {
        self.section(SectionKind::AuxF32Blob).unwrap_or(&[])
    }

    pub fn primed_state_init(&self) -> &'a [u8] {
        self.section(SectionKind::PrimedStateInit).unwrap_or(&[])
    }

    pub fn metadata_json(&self) -> Option<&'a str> {
        self.section(SectionKind::MetadataJson)
            .and_then(|s| core::str::from_utf8(s).ok())
    }

    pub fn tensors(&self) -> Result<Vec<TensorDesc>, EneError> {
        let Some(slice) = self.section(SectionKind::Tensors) else {
            return Ok(Vec::new());
        };
        let mut out = Vec::with_capacity(slice.len() / TENSOR_DESC_SIZE);
        for chunk in slice.chunks_exact(TENSOR_DESC_SIZE) {
            out.push(TensorDesc::from_le_bytes(chunk)?);
        }
        Ok(out)
    }

    pub fn state_slots(&self) -> Result<Vec<StateSlotDesc>, EneError> {
        let Some(slice) = self.section(SectionKind::StateSlots) else {
            return Ok(Vec::new());
        };
        let mut out = Vec::with_capacity(slice.len() / STATE_SLOT_DESC_SIZE);
        for chunk in slice.chunks_exact(STATE_SLOT_DESC_SIZE) {
            out.push(StateSlotDesc::from_le_bytes(chunk)?);
        }
        Ok(out)
    }

    pub fn ops(&self) -> Result<Vec<OpDesc>, EneError> {
        let Some(slice) = self.section(SectionKind::Ops) else {
            return Ok(Vec::new());
        };
        let mut out = Vec::with_capacity(slice.len() / OP_DESC_SIZE);
        for chunk in slice.chunks_exact(OP_DESC_SIZE) {
            out.push(OpDesc::from_le_bytes(chunk)?);
        }
        Ok(out)
    }

    pub fn io_entries(&self) -> Result<Vec<IoEntry>, EneError> {
        let Some(slice) = self.section(SectionKind::IoTable) else {
            return Ok(Vec::new());
        };
        if slice.len() % IO_ENTRY_SIZE != 0 {
            return Err(EneError::SectionSizeNotMultiple {
                kind: SectionKind::IoTable,
                size: slice.len() as u64,
                elem_size: IO_ENTRY_SIZE,
            });
        }
        let mut out = Vec::with_capacity(slice.len() / IO_ENTRY_SIZE);
        for chunk in slice.chunks_exact(IO_ENTRY_SIZE) {
            out.push(IoEntry::from_le_bytes(chunk)?);
        }
        Ok(out)
    }
}

#[inline]
fn section_slice<'a>(bytes: &'a [u8], entry: SectionEntry) -> &'a [u8] {
    let start = entry.offset as usize;
    let end = start + entry.size_bytes as usize;
    &bytes[start..end]
}

fn validate_record_section(
    kind: SectionKind,
    sec: Option<SectionEntry>,
    elem_size: usize,
    header_count: u32,
) -> Result<(), EneError> {
    match sec {
        Some(entry) => {
            if entry.size_bytes % (elem_size as u64) != 0 {
                return Err(EneError::SectionSizeNotMultiple {
                    kind,
                    size: entry.size_bytes,
                    elem_size,
                });
            }
            let count = (entry.size_bytes / elem_size as u64) as u32;
            if count != header_count {
                return Err(EneError::CountMismatch {
                    kind,
                    header_count,
                    section_count: count,
                });
            }
            Ok(())
        }
        None if header_count == 0 => Ok(()),
        None => Err(EneError::CountMismatch {
            kind,
            header_count,
            section_count: 0,
        }),
    }
}

/// Builder for valid, cache-line-aligned, CRC32-protected `ENE1` binary plans.
#[derive(Clone, Debug)]
pub struct EneBuilder {
    pub flags: u32,
    pub arch_target: u16,
    pub panel_nr: u8,
    pub panel_k_step: u8,
    pub peak_arena_bytes: u32,
    pub state_bank_bytes: u32,
    pub max_batch_m: u16,
    pub step_ms_x10: u16,
    pub metadata_json: Option<String>,
    pub tensors: Vec<TensorDesc>,
    pub state_slots: Vec<StateSlotDesc>,
    pub ops: Vec<OpDesc>,
    pub io_table: Vec<u8>,
    pub weight_blob: Vec<u8>,
    pub primed_state_init: Vec<u8>,
    pub aux_f32_blob: Vec<u8>,
}

impl Default for EneBuilder {
    fn default() -> Self {
        Self {
            flags: FLAG_LITTLE_ENDIAN | FLAG_HAS_CRC32,
            arch_target: ARCH_ARMV7_NEON_A53,
            panel_nr: PANEL_NR as u8,
            panel_k_step: PANEL_K_STEP_I8 as u8,
            peak_arena_bytes: 0,
            state_bank_bytes: 0,
            max_batch_m: 1,
            step_ms_x10: 800,
            metadata_json: None,
            tensors: Vec::new(),
            state_slots: Vec::new(),
            ops: Vec::new(),
            io_table: Vec::new(),
            weight_blob: Vec::new(),
            primed_state_init: Vec::new(),
            aux_f32_blob: Vec::new(),
        }
    }
}

impl EneBuilder {
    pub fn new() -> Self {
        Self::default()
    }

    /// Serializes the plan into an aligned, checksummed `ENE1` byte vector.
    pub fn build(&self) -> Result<Vec<u8>, EneError> {
        let mut raw_sections: Vec<(SectionKind, u32, Vec<u8>)> = Vec::new();

        if let Some(ref meta) = self.metadata_json {
            raw_sections.push((SectionKind::MetadataJson, 1, meta.as_bytes().to_vec()));
        }
        if !self.tensors.is_empty() {
            let mut buf = Vec::with_capacity(self.tensors.len() * TENSOR_DESC_SIZE);
            for t in &self.tensors {
                buf.extend_from_slice(&t.to_le_bytes());
            }
            raw_sections.push((SectionKind::Tensors, self.tensors.len() as u32, buf));
        }
        if !self.state_slots.is_empty() {
            let mut buf = Vec::with_capacity(self.state_slots.len() * STATE_SLOT_DESC_SIZE);
            for s in &self.state_slots {
                buf.extend_from_slice(&s.to_le_bytes());
            }
            raw_sections.push((SectionKind::StateSlots, self.state_slots.len() as u32, buf));
        }
        if !self.ops.is_empty() {
            let mut buf = Vec::with_capacity(self.ops.len() * OP_DESC_SIZE);
            for op in &self.ops {
                buf.extend_from_slice(&op.to_le_bytes());
            }
            raw_sections.push((SectionKind::Ops, self.ops.len() as u32, buf));
        }
        if !self.io_table.is_empty() {
            if self.io_table.len() % IO_ENTRY_SIZE != 0 {
                return Err(EneError::SectionSizeNotMultiple {
                    kind: SectionKind::IoTable,
                    size: self.io_table.len() as u64,
                    elem_size: IO_ENTRY_SIZE,
                });
            }
            raw_sections.push((
                SectionKind::IoTable,
                (self.io_table.len() / IO_ENTRY_SIZE) as u32,
                self.io_table.clone(),
            ));
        }
        if !self.weight_blob.is_empty() {
            raw_sections.push((
                SectionKind::WeightBlob,
                self.weight_blob.len() as u32,
                self.weight_blob.clone(),
            ));
        }
        if !self.primed_state_init.is_empty() {
            raw_sections.push((
                SectionKind::PrimedStateInit,
                self.primed_state_init.len() as u32,
                self.primed_state_init.clone(),
            ));
        }
        if !self.aux_f32_blob.is_empty() {
            raw_sections.push((
                SectionKind::AuxF32Blob,
                self.aux_f32_blob.len() as u32,
                self.aux_f32_blob.clone(),
            ));
        }

        let section_count = raw_sections.len() as u32;
        let payload_start = HEADER_SIZE + raw_sections.len() * SECTION_ENTRY_SIZE;
        let mut out = vec![0u8; payload_start];
        let mut entries = Vec::with_capacity(raw_sections.len());

        for (kind, elem_count, data) in raw_sections {
            if kind.requires_cache_line_align() {
                let aligned = align_up(out.len(), CACHE_LINE_BYTES);
                if aligned > out.len() {
                    out.resize(aligned, 0);
                }
            }
            let offset = out.len() as u64;
            let crc = crc32_ieee(&data);
            out.extend_from_slice(&data);
            entries.push(SectionEntry {
                kind: kind as u32,
                flags: 0,
                offset,
                size_bytes: data.len() as u64,
                elem_count,
                crc32: crc,
            });
        }

        for (i, entry) in entries.iter().enumerate() {
            let off = HEADER_SIZE + i * SECTION_ENTRY_SIZE;
            out[off..off + SECTION_ENTRY_SIZE].copy_from_slice(&entry.to_le_bytes());
        }

        let mut flags = self.flags | FLAG_LITTLE_ENDIAN | FLAG_HAS_CRC32;
        if !self.primed_state_init.is_empty() {
            flags |= FLAG_HAS_PRIMED_STATE;
        }
        let payload_crc32 = crc32_ieee(&out[HEADER_SIZE..]);

        let mut header = EneHeader {
            magic: ENE_MAGIC,
            version_major: ENE_VERSION_MAJOR,
            version_minor: ENE_VERSION_MINOR,
            flags,
            arch_target: self.arch_target,
            panel_nr: self.panel_nr,
            panel_k_step: self.panel_k_step,
            section_count,
            op_count: self.ops.len() as u32,
            tensor_count: self.tensors.len() as u32,
            state_slot_count: self.state_slots.len() as u32,
            peak_arena_bytes: self.peak_arena_bytes,
            state_bank_bytes: self.state_bank_bytes,
            max_batch_m: self.max_batch_m,
            step_ms_x10: self.step_ms_x10,
            reserved: 0,
            total_file_bytes: out.len() as u64,
            payload_crc32,
            header_crc32: 0,
        };
        let hdr_bytes_pre = header.to_le_bytes();
        header.header_crc32 = crc32_ieee(&hdr_bytes_pre[..0x3C]);
        out[..HEADER_SIZE].copy_from_slice(&header.to_le_bytes());

        // Self-verify the emitted buffer before returning.
        let _ = EneFile::parse(&out)?;
        Ok(out)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample_builder() -> EneBuilder {
        let mut b = EneBuilder::new();
        b.peak_arena_bytes = 13_824;
        b.state_bank_bytes = 18_944;
        b.max_batch_m = 8;
        b.step_ms_x10 = 800;
        b.metadata_json = Some(r#"{"model":"odyssey_encoder"}"#.to_string());
        b.tensors.push(TensorDesc {
            arena_offset: 0,
            byte_len: 4608,
            dims: [1, 2, 576, 1],
            dtype: DType::F32 as u8,
            flags: 0,
            reserved: 0,
            id: 0,
            name_hash: 0xDEAD_BEEF,
            reserved2: 0,
        });
        b.state_slots.push(StateSlotDesc {
            bank_offset: 0,
            byte_len: 512,
            init_blob_offset: 0,
            rows: 2,
            cols: 64,
            dtype: DType::F32 as u8,
            kind: StateSlotKind::RingConv as u8,
            reserved: 0,
            pair_id: 0,
            name_hash: 0x1234_5678,
            reserved2: 0,
        });
        b.ops.push(OpDesc {
            opcode: OpCode::HybridGemmFused as u8,
            epilogue_flags: EPILOGUE_RELU | EPILOGUE_RES_ADD,
            quant_dtype: DType::I8 as u8,
            src0: 0,
            src1: 0,
            dst: 0,
            m: 2,
            k: 576,
            n: 576,
            weight_off: 0,
            meta_off: 0,
            aux_off: NO_OFFSET,
            ..OpDesc::default()
        });
        b.ops.push(OpDesc {
            opcode: OpCode::LstmStepFused as u8,
            epilogue_flags: EPILOGUE_GATE_GIFO | EPILOGUE_DNNRT_QMAT,
            quant_dtype: DType::I8 as u8,
            src0: 0,
            dst: 0,
            state_slot: 0,
            m: 1,
            k: 64,
            n: 384,
            weight_off: 64,
            meta_off: 0,
            aux_off: 0,
            param0: 96,
            param1: 0,
            ..OpDesc::default()
        });
        b.io_table.extend_from_slice(
            &IoEntry {
                tensor_id: 0,
                direction: 0,
                rank: 3,
                reserved: 0,
                dims: [1, 2, 576, 0],
            }
            .to_le_bytes(),
        );
        b.weight_blob = vec![7u8; 256];
        b.primed_state_init = vec![3u8; 512];
        // aux_f32_blob[0..16] holds <QQ (wr_weight_off=128, wr_meta_off=192) in WeightBlob.
        b.aux_f32_blob = vec![0u8; 128];
        b.aux_f32_blob[0..8].copy_from_slice(&128u64.to_le_bytes());
        b.aux_f32_blob[8..16].copy_from_slice(&192u64.to_le_bytes());
        b
    }

    #[test]
    fn crc32_known_vector() {
        assert_eq!(crc32_ieee(b"123456789"), 0xCBF4_3926);
        assert_eq!(crc32_ieee(b""), 0x0000_0000);
    }

    #[test]
    fn round_trip_ene_encode_decode_and_alignment() {
        let bytes = sample_builder().build().expect("build valid ENE1");
        let parsed = EneFile::parse(&bytes).expect("parse valid ENE1");

        assert_eq!(parsed.header().magic, ENE_MAGIC);
        assert_eq!(parsed.header().version_major, 1);
        assert_eq!(parsed.header().version_minor, 0);
        assert_eq!(parsed.header().peak_arena_bytes, 13_824);
        assert_eq!(parsed.header().state_bank_bytes, 18_944);
        assert_eq!(parsed.header().panel_nr, 4);
        assert_eq!(parsed.header().panel_k_step, 16);
        assert_ne!(parsed.header().flags & FLAG_HAS_PRIMED_STATE, 0);
        assert_eq!(parsed.metadata_json(), Some(r#"{"model":"odyssey_encoder"}"#));

        for entry in parsed.sections() {
            let kind = SectionKind::from_u32(entry.kind).unwrap();
            if kind.requires_cache_line_align() {
                assert_eq!(
                    entry.offset % 64,
                    0,
                    "{kind:?} offset {} must be 64-byte aligned",
                    entry.offset
                );
            }
        }

        let tensors = parsed.tensors().unwrap();
        assert_eq!(tensors.len(), 1);
        assert_eq!(tensors[0].dims, [1, 2, 576, 1]);
        assert_eq!(tensors[0].name_hash, 0xDEAD_BEEF);

        let slots = parsed.state_slots().unwrap();
        assert_eq!(slots.len(), 1);
        assert_eq!(slots[0].rows, 2);
        assert_eq!(slots[0].cols, 64);

        let ios = parsed.io_entries().unwrap();
        assert_eq!(ios.len(), 1);
        assert_eq!(ios[0].tensor_id, 0);
        assert_eq!(ios[0].direction, 0);
        assert_eq!(ios[0].rank, 3);
        assert_eq!(ios[0].dims, [1, 2, 576, 0]);

        let ops = parsed.ops().unwrap();
        assert_eq!(ops.len(), 2);
        assert_eq!(ops[0].op_code().unwrap(), OpCode::HybridGemmFused);
        assert_eq!(ops[0].opcode, 2);
        assert!(ops[0].has_relu() && ops[0].has_residual());
        assert_eq!(ops[1].op_code().unwrap(), OpCode::LstmStepFused);
        assert_eq!(ops[1].opcode, 6);
        assert_eq!(ops[1].param0, 96);
    }

    #[test]
    fn lstm_aux_validation_and_no_offset_sentinel() {
        // NO_OFFSET weight_off and aux_off skip validation cleanly.
        let mut ok_b = sample_builder();
        ok_b.ops[1].weight_off = NO_OFFSET;
        ok_b.ops[1].aux_off = NO_OFFSET;
        ok_b.ops.push(OpDesc {
            opcode: OpCode::ElementwiseAct as u8,
            param0: ActKind::Sigmoid as u32,
            ..OpDesc::default()
        });
        assert!(ok_b.build().is_ok());

        // aux_off + 16 out of bounds in AuxF32Blob is rejected.
        let mut bad_aux = sample_builder();
        bad_aux.ops[1].aux_off = 120;
        assert!(matches!(
            bad_aux.build().unwrap_err(),
            EneError::AuxOffsetOutOfBounds { op_index: 1, .. }
        ));

        // Unaligned wr_weight_off inside AuxF32Blob <QQ is rejected.
        let mut bad_wr = sample_builder();
        bad_wr.aux_f32_blob[0..8].copy_from_slice(&130u64.to_le_bytes());
        assert!(matches!(
            bad_wr.build().unwrap_err(),
            EneError::WeightOffsetUnaligned { op_index: 1, offset: 130 }
        ));

        // Invalid ActKind is rejected.
        let mut bad_act = sample_builder();
        bad_act.ops.push(OpDesc {
            opcode: OpCode::ElementwiseAct as u8,
            param0: 99,
            ..OpDesc::default()
        });
        assert!(matches!(
            bad_act.build().unwrap_err(),
            EneError::InvalidActKind(99)
        ));

        // Zero or non-power-of-two panel geometry is rejected.
        let mut bad_panel = sample_builder();
        bad_panel.panel_nr = 3;
        assert!(matches!(
            bad_panel.build().unwrap_err(),
            EneError::InvalidPanelGeometry { panel_nr: 3, .. }
        ));

        // Non-NO_OFFSET weight_off with empty WeightBlob is rejected.
        let mut empty_wb = sample_builder();
        empty_wb.weight_blob.clear();
        empty_wb.ops[1].aux_off = NO_OFFSET;
        assert!(matches!(
            empty_wb.build().unwrap_err(),
            EneError::WeightOffsetOutOfBounds { op_index: 0, blob_bytes: 0, .. }
        ));

        // Out-of-bounds meta_off in WeightBlob is rejected.
        let mut bad_meta = sample_builder();
        bad_meta.ops[0].meta_off = 512;
        assert!(matches!(
            bad_meta.build().unwrap_err(),
            EneError::WeightOffsetOutOfBounds { op_index: 0, offset: 512, .. }
        ));
    }

    #[test]
    fn rejects_header_crc_corruption() {
        let mut bytes = sample_builder().build().unwrap();
        bytes[0x10] ^= 0x01; // mutate section_count
        let err = EneFile::parse(&bytes).unwrap_err();
        assert!(matches!(err, EneError::HeaderCrcMismatch { .. }));
    }

    #[test]
    fn rejects_payload_crc_corruption() {
        let mut bytes = sample_builder().build().unwrap();
        let last = bytes.len() - 1;
        bytes[last] ^= 0x80;
        let err = EneFile::parse(&bytes).unwrap_err();
        assert!(matches!(err, EneError::PayloadCrcMismatch { .. }));
    }

    #[test]
    fn rejects_section_crc_corruption_even_with_updated_outer_crcs() {
        let mut bytes = sample_builder().build().unwrap();
        let last = bytes.len() - 1;
        bytes[last] ^= 0x01;
        let new_payload_crc = crc32_ieee(&bytes[HEADER_SIZE..]);
        bytes[0x38..0x3C].copy_from_slice(&new_payload_crc.to_le_bytes());
        let new_hdr_crc = crc32_ieee(&bytes[..0x3C]);
        bytes[0x3C..0x40].copy_from_slice(&new_hdr_crc.to_le_bytes());

        let err = EneFile::parse(&bytes).unwrap_err();
        assert!(matches!(err, EneError::SectionCrcMismatch { .. }));
    }

    #[test]
    fn rejects_bad_magic_and_truncated_input() {
        let mut bytes = sample_builder().build().unwrap();
        assert!(matches!(
            EneFile::parse(&bytes[..16]).unwrap_err(),
            EneError::Truncated { .. }
        ));
        bytes[0..4].copy_from_slice(b"NOPE");
        assert_eq!(
            EneFile::parse(&bytes).unwrap_err(),
            EneError::InvalidMagic(*b"NOPE")
        );
    }

    #[test]
    fn rejects_unaligned_weight_section() {
        let mut bytes = sample_builder().build().unwrap();
        // Force WeightBlob entry offset to an unaligned value and fix CRCs.
        let sec_count = read_u32(&bytes, 0x10) as usize;
        let mut found = false;
        for i in 0..sec_count {
            let off = HEADER_SIZE + i * SECTION_ENTRY_SIZE;
            if read_u32(&bytes, off) == SectionKind::WeightBlob as u32 {
                let cur = read_u64(&bytes, off + 8);
                bytes[off + 8..off + 16].copy_from_slice(&(cur - 1).to_le_bytes());
                found = true;
            }
        }
        assert!(found);
        let new_payload_crc = crc32_ieee(&bytes[HEADER_SIZE..]);
        bytes[0x38..0x3C].copy_from_slice(&new_payload_crc.to_le_bytes());
        let new_hdr_crc = crc32_ieee(&bytes[..0x3C]);
        bytes[0x3C..0x40].copy_from_slice(&new_hdr_crc.to_le_bytes());

        assert!(matches!(
            EneFile::parse(&bytes).unwrap_err(),
            EneError::SectionUnaligned { .. }
        ));
    }

    #[test]
    fn pack_i8_nr4_k16_invariants_and_roundtrip() {
        for &(rows, cols) in &[(1, 1), (4, 16), (5, 20), (15, 512), (100, 576), (384, 96)] {
            let mut w = Vec::with_capacity(rows * cols);
            for r in 0..rows {
                for c in 0..cols {
                    let val = (((r * 31 + c * 17) % 255) as i32 - 127) as i8;
                    w.push(val);
                }
            }
            let packed = pack_i8_nr4_k16(&w, rows, cols);
            let n_panels = rows.div_ceil(4);
            let k_blocks = cols.div_ceil(16);
            assert_eq!(packed.len(), n_panels * k_blocks * 64);

            // Check exact cache-line layout for every valid element.
            for r in 0..rows {
                let np = r / 4;
                let n_sub = r % 4;
                for c in 0..cols {
                    let kb = c / 16;
                    let k_sub = c % 16;
                    let idx = ((np * k_blocks + kb) * 4 + n_sub) * 16 + k_sub;
                    assert_eq!(packed[idx], w[r * cols + c]);
                }
            }

            // Check zero padding for out-of-bounds rows/cols.
            for np in 0..n_panels {
                for kb in 0..k_blocks {
                    for n_sub in 0..4 {
                        let r = np * 4 + n_sub;
                        for k_sub in 0..16 {
                            let c = kb * 16 + k_sub;
                            if r >= rows || c >= cols {
                                let idx = ((np * k_blocks + kb) * 4 + n_sub) * 16 + k_sub;
                                assert_eq!(packed[idx], 0);
                            }
                        }
                    }
                }
            }

            // Unpack round-trip matches byte-for-byte.
            assert_eq!(unpack_i8_nr4_k16(&packed, rows, cols), w);

            // Row sums match direct accumulation.
            let sums = compute_row_sums_i32(&w, rows, cols);
            assert_eq!(sums.len(), rows);
            for r in 0..rows {
                let expected: i32 = w[r * cols..(r + 1) * cols].iter().map(|&x| x as i32).sum();
                assert_eq!(sums[r], expected);
            }
        }
    }

    #[test]
    fn pack_i16_nr4_k8_invariants() {
        for &(rows, cols) in &[(1, 1), (4, 8), (5, 11), (15, 200), (96, 35), (128, 1440)] {
            let w: Vec<i16> = (0..(rows * cols) as i32)
                .map(|i| (((i * 193) % 20001) - 10000) as i16)
                .collect();
            let packed = pack_i16_nr4_k8(&w, rows, cols);
            let n_panels = rows.div_ceil(4);
            let k_blocks = cols.div_ceil(8);
            assert_eq!(packed.len(), n_panels * k_blocks * 4 * 8);
            assert_eq!(unpack_i16_nr4_k8(&packed, rows, cols), w);
            let sums = compute_row_sums_i16_i32(&w, rows, cols);
            for r in 0..rows {
                let expected: i32 = w[r * cols..(r + 1) * cols].iter().map(|&x| x as i32).sum();
                assert_eq!(sums[r], expected);
            }
        }
    }
}
