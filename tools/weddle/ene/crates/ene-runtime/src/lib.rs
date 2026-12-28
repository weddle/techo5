//! Zero-dependency `ENE1` v1.0 runtime engine, Odyssey MSWW pipeline, and AED pipeline.

pub mod aed;
pub mod aligned;
pub mod meta;
pub mod odyssey;
pub mod session;

pub use aed::{
    causal_moving_median, decide_regular, default_aed_classes, update_energy_gate, AedClassInfo,
    AedPipeline, AedRegularDecision, AedRepeatConfig, AedRepeatEmission, AedRepeatPatternDetector,
    AedResult, CausalMedianFilter5, AED_ENERGY_THRESHOLD_DEFAULT, AED_ENERGY_THRESHOLD_DISABLED,
    AED_ENERGY_THRESHOLD_HUMAN_PRESENCE, AED_NUM_CLASSES, AED_RESET_INTERVAL_FRAMES_V1,
    AED_RESET_INTERVAL_MSEC_V1,
};
pub use aligned::{AlignedBuf, BUF_ALIGN};
pub use meta::JsonValue;
pub use odyssey::{
    cosine_similarity_rescaled, cosine_similarity_rescaled_scaled, l2_normalize_f64, DvadConfig,
    DvadSpan, DvadState, DvadTracker, ExponentialDecaySmoother, KeywordAlignment, OdysseyPipeline,
    OdysseyStepOutput, PredictedIndexCalculator, SidMatch, SidMatcher, SidProfile,
    SpotterClientState, SpotterComponentConfig, SpotterConfig, SpotterScore, WakeMachineState,
    WeightedGeometricAverageAggregator, DVAD_ACCEPT_THRESHOLD_PB, DVAD_ACCEPT_THRESHOLD_PB_SCD_TTS,
    DVAD_ACCEPT_THRESHOLD_PROMPT, DVAD_MAX_HISTORY_MSEC, DVAD_SOS_THRESHOLD, DVAD_WINDOW_FRAMES,
    ODYSSEY_EMB_DIM, ODYSSEY_FRAMES_PER_STEP, ODYSSEY_MSWW_CLASSES, SID_DIM, SID_MAX_PROFILES,
    SID_NO_TTS_THRESHOLD, SID_PROFILE_MAX_AGE_MSEC, SID_RING_CAPACITY, SID_SCD_THRESHOLD,
    SID_SOS_OFFSET_MSEC,
};
pub use session::{EneSession, RuntimeError};

#[cfg(test)]
mod tests {
    use super::*;
    use ene_format::{
        pack_i8_nr4_k16, ActKind, DType, EneBuilder, IoEntry, OpCode, OpDesc, StateSlotDesc,
        StateSlotKind, TensorDesc, EPILOGUE_RELU, NO_INIT_BLOB, NO_OFFSET, TENSOR_FLAG_INPUT,
        TENSOR_FLAG_OUTPUT,
    };
    use ene_kernels::ScalarRefBackend;

    #[test]
    fn aligned_buf_is_64_byte_aligned_and_handles_empty() {
        let empty = AlignedBuf::<f32>::zeroed(0);
        assert!(empty.is_empty());

        let mut buf = AlignedBuf::<f32>::zeroed(37);
        assert_eq!(buf.len(), 37);
        assert_eq!((buf.as_slice().as_ptr() as usize) % 64, 0);
        buf[5] = 42.0;
        buf.zero_fill();
        assert_eq!(buf[5], 0.0);
    }

    #[test]
    fn spotter_smoother_and_geo_avg_match_pryon() {
        let mut s = ExponentialDecaySmoother::new(0.6);
        // s0 = 0.6*0 + 0.4*1.0 = 0.4
        assert!((s.update(1.0) - 0.4).abs() <= 1e-6);
        // s1 = 0.6*0.4 + 0.4*0.5 = 0.44
        assert!((s.update(0.5) - 0.44).abs() <= 1e-6);

        let mut passthrough = ExponentialDecaySmoother::new(0.0);
        assert_eq!(passthrough.update(0.87), 0.87);
        assert_eq!(passthrough.update(0.12), 0.12);

        let agg = WeightedGeometricAverageAggregator::new(vec![1.0, 1.0]);
        assert!((agg.score(&[0.25, 0.81]) - (0.25_f32 * 0.81_f32).sqrt()).abs() <= 1e-6);
    }

    #[test]
    fn minimal_ene_session_executes_gemm_and_act_with_zero_errors() {
        let mut b = EneBuilder::new();
        b.peak_arena_bytes = 256;
        b.state_bank_bytes = 64;
        b.max_batch_m = 1;
        b.metadata_json = Some(r#"{"model_id":"tiny_test"}"#.to_string());
        // Tensor 0: input [1, 16] at offset 0 (64 B)
        b.tensors.push(TensorDesc {
            arena_offset: 0,
            byte_len: 64,
            dims: [1, 16, 0, 0],
            dtype: DType::F32 as u8,
            flags: TENSOR_FLAG_INPUT,
            reserved: 0,
            id: 0,
            name_hash: 1,
            reserved2: 0,
        });
        // Tensor 1: output [1, 4] at offset 64 (16 B)
        b.tensors.push(TensorDesc {
            arena_offset: 64,
            byte_len: 16,
            dims: [1, 4, 0, 0],
            dtype: DType::F32 as u8,
            flags: TENSOR_FLAG_OUTPUT,
            reserved: 0,
            id: 1,
            name_hash: 2,
            reserved2: 0,
        });
        b.io_table.extend_from_slice(
            &IoEntry {
                tensor_id: 0,
                direction: 0,
                rank: 2,
                reserved: 0,
                dims: [1, 16, 0, 0],
            }
            .to_le_bytes(),
        );
        b.io_table.extend_from_slice(
            &IoEntry {
                tensor_id: 1,
                direction: 1,
                rank: 2,
                reserved: 0,
                dims: [1, 4, 0, 0],
            }
            .to_le_bytes(),
        );
        b.state_slots.push(StateSlotDesc {
            bank_offset: 0,
            byte_len: 64,
            init_blob_offset: NO_INIT_BLOB,
            rows: 1,
            cols: 16,
            dtype: DType::F32 as u8,
            kind: StateSlotKind::RingConv as u8,
            reserved: 0,
            pair_id: u32::MAX,
            name_hash: 3,
            reserved2: 0,
        });

        let w = vec![1i8; 4 * 16];
        let packed = pack_i8_nr4_k16(&w, 4, 16);
        for v in packed {
            b.weight_blob.push(v as u8);
        }
        let meta_off = b.weight_blob.len() as u64;
        // w_s = [0.5; 4], w_zp = [0; 4], w_sums = [16; 4], bias = [0.25; 4]
        for _ in 0..4 {
            b.weight_blob.extend_from_slice(&0.5_f32.to_le_bytes());
        }
        for _ in 0..4 {
            b.weight_blob.extend_from_slice(&0_i32.to_le_bytes());
        }
        for _ in 0..4 {
            b.weight_blob.extend_from_slice(&16_i32.to_le_bytes());
        }
        for _ in 0..4 {
            b.weight_blob.extend_from_slice(&0.25_f32.to_le_bytes());
        }

        b.ops.push(OpDesc {
            opcode: OpCode::HybridGemmFused as u8,
            epilogue_flags: EPILOGUE_RELU,
            quant_dtype: DType::I8 as u8,
            src0: 0,
            dst: 1,
            m: 1,
            k: 16,
            n: 4,
            weight_off: 0,
            meta_off,
            aux_off: NO_OFFSET,
            ..OpDesc::default()
        });
        b.ops.push(OpDesc {
            opcode: OpCode::ElementwiseAct as u8,
            quant_dtype: DType::F32 as u8,
            src0: 1,
            dst: 1,
            m: 1,
            k: 4,
            n: 4,
            param0: ActKind::Softmax as u32,
            ..OpDesc::default()
        });

        let raw = b.build().expect("build tiny ENE1");
        let mut sess = EneSession::new(raw, ScalarRefBackend).expect("create session");
        assert_eq!((sess.arena_ptr() as usize) % 64, 0);
        assert_eq!((sess.state_bank_ptr() as usize) % 64, 0);
        assert_eq!(sess.input_len(0), 16);
        assert_eq!(sess.output_len(0), 4);
        let inp = vec![2.0_f32; 16];
        sess.step(&[&inp]).expect("step");
        let out = sess.output(0);
        // All 4 logits identical -> softmax yields exact 0.25 each.
        for &v in out {
            assert!((v - 0.25).abs() <= 1e-6);
        }
    }

    #[test]
    fn json_parser_handles_nested_structures() {
        let j = JsonValue::parse(r#"{"a":1,"b":[true,null,"hi\n"],"c":{"d":-2.5}}"#).unwrap();
        assert_eq!(j.get("a").and_then(JsonValue::as_usize), Some(1));
        assert_eq!(j.get("c").and_then(|c| c.get("d")).and_then(JsonValue::as_f64), Some(-2.5));
        assert_eq!(j.get("b").and_then(JsonValue::as_array).unwrap().len(), 3);

        let too_deep = "[".repeat(65) + &"]".repeat(65);
        assert!(JsonValue::parse(&too_deep).is_err());
    }

    #[test]
    fn session_rejects_bad_panel_geometry_and_partial_overlap() {
        let mut bad_panel = EneBuilder::new();
        bad_panel.panel_nr = 8;
        bad_panel.panel_k_step = 16;
        let raw = bad_panel.build().expect("valid power-of-two ENE1");
        assert!(matches!(
            EneSession::new(raw, ScalarRefBackend),
            Err(RuntimeError::InvalidPanelGeometry { actual_nr: 8, .. })
        ));

        // Partial overlap between src0 [0..32] and dst [16..48] must be rejected.
        let mut overlap = EneBuilder::new();
        overlap.peak_arena_bytes = 256;
        overlap.tensors.push(TensorDesc {
            arena_offset: 0,
            byte_len: 32,
            dims: [1, 8, 0, 0],
            dtype: DType::F32 as u8,
            flags: TENSOR_FLAG_INPUT,
            reserved: 0,
            id: 0,
            name_hash: 1,
            reserved2: 0,
        });
        overlap.tensors.push(TensorDesc {
            arena_offset: 16,
            byte_len: 32,
            dims: [1, 8, 0, 0],
            dtype: DType::F32 as u8,
            flags: TENSOR_FLAG_OUTPUT,
            reserved: 0,
            id: 1,
            name_hash: 2,
            reserved2: 0,
        });
        overlap.ops.push(OpDesc {
            opcode: OpCode::ElementwiseAct as u8,
            quant_dtype: DType::F32 as u8,
            src0: 0,
            dst: 1,
            m: 1,
            k: 8,
            n: 8,
            param0: ActKind::Relu as u32,
            ..OpDesc::default()
        });
        let raw_ov = overlap.build().expect("build overlap test ENE1");
        assert!(matches!(
            EneSession::new(raw_ov, ScalarRefBackend),
            Err(RuntimeError::OverlappingRange { op_index: 0, .. })
        ));
    }

    #[test]
    fn audit_hardening_checked_align_prealloc_u64_and_nonfinite() {
        use ene_format::checked_align_up;

        // 1. checked_align_up overflow and non-power-of-two.
        assert_eq!(checked_align_up(usize::MAX, 16), None);
        assert_eq!(checked_align_up(17, 3), None);
        assert_eq!(checked_align_up(17, 16), Some(32));

        // 2. Crafted tiny ENE1 with huge op.n/op.k must return Err BEFORE allocating weights.
        let mut crafted = EneBuilder::new();
        crafted.peak_arena_bytes = 64;
        crafted.weight_blob = vec![0u8; 64];
        crafted.ops.push(OpDesc {
            opcode: OpCode::HybridGemmFused as u8,
            quant_dtype: DType::I8 as u8,
            src0: 0,
            dst: 0,
            m: 1,
            k: u16::MAX,
            n: u16::MAX,
            weight_off: 0,
            meta_off: 0,
            aux_off: NO_OFFSET,
            ..OpDesc::default()
        });
        let raw_crafted = crafted.build().expect("build crafted ENE1");
        assert!(matches!(
            EneSession::new(raw_crafted, ScalarRefBackend),
            Err(RuntimeError::InvalidOffset { .. } | RuntimeError::ArithmeticOverflow { .. })
        ));

        // 3. u64 sample offsets avoid 32-bit wraparound (> 74.5 h @ 16 kHz).
        let calc = PredictedIndexCalculator::odyssey_default();
        let far = calc.calculate(30_000_000, 0.0, 1.0);
        assert_eq!(far.start_sample, 29_999_901_u64 * 160_u64);
        assert_eq!(far.end_sample, 30_000_000_u64 * 160_u64);
        assert!(far.end_sample > u32::MAX as u64);

        // 4. Non-finite guards across AED regular/repeat, DVAD, and SID L2 norm.
        let cls = &default_aed_classes()[0];
        for bad in [f32::NAN, f32::INFINITY, f32::NEG_INFINITY] {
            let dec = decide_regular(cls, bad, 100);
            assert!(!dec.detected && !dec.near_miss && dec.confidence == 0.0);
        }
        let mut clap = AedRepeatPatternDetector::handclap();
        assert!(clap.step_smoothed(0, f32::INFINITY, true).is_none());
        assert!(clap.step_smoothed(1, f32::NAN, true).is_none());
        assert!(clap.step_smoothed(100, 0.0, true).is_none());

        let mut dvad = DvadTracker::default();
        for bad in [f32::NAN, f32::INFINITY, f32::NEG_INFINITY] {
            let st = dvad.step(10, bad, 0.5);
            assert!(!st.in_span && !st.sos_active);
        }

        let mut inf_emb = [0.0_f32; SID_DIM];
        inf_emb[0] = f32::INFINITY;
        l2_normalize_f64(&mut inf_emb);
        assert_eq!(inf_emb[0], f32::INFINITY);
        let mut nan_emb = [0.0_f32; SID_DIM];
        nan_emb[0] = f32::NAN;
        l2_normalize_f64(&mut nan_emb);
        assert!(nan_emb[0].is_nan());
    }
}
