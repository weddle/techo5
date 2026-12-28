//! Acoustic Event Detection (`aed_qmlp`) streaming pipeline and exact `libpryon.so`
//! post-processors (`docs/01` §2.2, `docs/05` §1).

use std::collections::VecDeque;

use ene_frontend::{CmnState, AED_NUM_BINS};
use ene_kernels::EneBackend;

use crate::meta::JsonValue;
use crate::session::{EneSession, RuntimeError};

/// Number of AED Guard classes output by `model_gcmvn.cpu.v1.q.mlp`.
pub const AED_NUM_CLASSES: usize = 12;

/// `humanPresence` signed `int16` energy gate threshold (`AED.json`, `docs/05` §1.3A).
pub const AED_ENERGY_THRESHOLD_HUMAN_PRESENCE: f32 = 108.0;
/// Default signed `int16` energy gate threshold for non-`humanPresence` classes (`docs/05` §1.3A).
pub const AED_ENERGY_THRESHOLD_DEFAULT: f32 = 82.0;
/// Sentinel energy threshold disabling a class (impossible signed `int16` abs value).
pub const AED_ENERGY_THRESHOLD_DISABLED: f32 = 32768.0;
/// Default v1 `AcousticEventDetector` reset period in milliseconds (`docs/05` §1.3A).
pub const AED_RESET_INTERVAL_MSEC_V1: u64 = 9980;
/// Default v1 `AcousticEventDetector` reset period in 10 ms frames (`9980 / 10 = 998`).
pub const AED_RESET_INTERVAL_FRAMES_V1: u64 = 998;

/// Repeat-pattern parameters for AED v2 `aed_type: "immediate"` events (`docs/05` §1.3C).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct AedRepeatConfig {
    /// Minimum silent gap between consecutive events (`cooldown_period_msec / frame_shift_msec`).
    pub cooldown_frames: i64,
    /// Silence after last event before emitting sequence result (`timeout_period_msec / frame_shift_msec`).
    pub timeout_frames: i64,
    /// Causal trailing median filter length (`5` for `handclap` / `knock`).
    pub median_window: usize,
    /// Inclusive `(min, max)` count of accepted events in a sequence.
    pub accept_range: (u32, u32),
    /// Inclusive `(min, max)` count of near-miss events in a sequence.
    pub nm_range: (u32, u32),
}

impl AedRepeatConfig {
    /// Stock AED v2 `handclap` config (`cooldown=5`, `timeout=75`, `accept=(2,2)`, `nm=(1,2)`).
    pub const fn handclap() -> Self {
        Self {
            cooldown_frames: 5,
            timeout_frames: 75,
            median_window: 5,
            accept_range: (2, 2),
            nm_range: (1, 2),
        }
    }

    /// Stock AED v2 `knock` config (`cooldown=5`, `timeout=75`, `accept=(2,5)`, `nm=(1,5)`).
    pub const fn knock() -> Self {
        Self {
            cooldown_frames: 5,
            timeout_frames: 75,
            median_window: 5,
            accept_range: (2, 5),
            nm_range: (1, 5),
        }
    }
}

/// Metadata for one AED output class (`docs/05` §1.3A).
#[derive(Clone, Debug)]
pub struct AedClassInfo {
    pub index: usize,
    pub name: String,
    pub threshold: f32,
    pub near_miss_threshold: f32,
    pub energy_threshold: f32,
    pub energy_min_samples: u32,
    pub scale_factor: f32,
    pub repeat: Option<AedRepeatConfig>,
}

/// Decision returned by [`decide_regular`] matching `AcousticEventDetector` (`0x009c0a90`).
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct AedRegularDecision {
    pub detected: bool,
    pub near_miss: bool,
    pub confidence: f32,
}

/// Emission produced by [`AedRepeatPatternDetector`] when a repeat sequence times out.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct AedRepeatEmission {
    pub detected: bool,
    pub near_miss: bool,
    pub score: f32,
    pub confidence: f32,
}

/// Result produced after stepping `AedPipeline` (either single frame or end of batch).
#[derive(Clone, Debug)]
pub struct AedResult {
    pub frame_index: u64,
    pub probs: [f32; AED_NUM_CLASSES],
    pub max_probs: [f32; AED_NUM_CLASSES],
    pub detections: Vec<(String, f32)>,
    pub near_misses: Vec<(String, f32)>,
    pub interval_reset: bool,
    pub max_energy_level: i16,
}

/// Stock 12-class names, thresholds, and energy gates matching `AED.json` (`docs/05` §1.3A).
pub fn default_aed_classes() -> Vec<AedClassInfo> {
    const DEFAULTS: &[(usize, &str, f32, f32, f32)] = &[
        (0, "humanPresence", 0.79, 0.6, AED_ENERGY_THRESHOLD_HUMAN_PRESENCE),
        (1, "smokeAlarm", 0.825, 0.4, AED_ENERGY_THRESHOLD_DEFAULT),
        (2, "glassBreak", 0.80, 0.4, AED_ENERGY_THRESHOLD_DEFAULT),
        (3, "dogBark", 0.991, 0.88, AED_ENERGY_THRESHOLD_DEFAULT),
        (4, "babyCry", 0.955, 0.6, AED_ENERGY_THRESHOLD_DEFAULT),
        (5, "snore", 0.964, 0.8, AED_ENERGY_THRESHOLD_DEFAULT),
        (6, "cough", 0.982, 0.8, AED_ENERGY_THRESHOLD_DEFAULT),
        (7, "waterSounds", 0.901, 0.85, AED_ENERGY_THRESHOLD_DEFAULT),
        (8, "beepingAppliance", 0.953, 0.75, AED_ENERGY_THRESHOLD_DEFAULT),
        (9, "smokeSiren", 0.825, 0.4, AED_ENERGY_THRESHOLD_DEFAULT),
        (10, "carbonMonoxideSiren", 0.825, 0.4, AED_ENERGY_THRESHOLD_DEFAULT),
        (11, "runningWater", 0.982, 0.8, AED_ENERGY_THRESHOLD_DEFAULT),
    ];
    DEFAULTS
        .iter()
        .map(
            |&(index, name, threshold, near_miss_threshold, energy_threshold)| AedClassInfo {
                index,
                name: name.to_string(),
                threshold,
                near_miss_threshold,
                energy_threshold,
                energy_min_samples: 1,
                scale_factor: 1.0,
                repeat: None,
            },
        )
        .collect()
}

/// Exact `libpryon.so` signed `int16` energy gate update (`0x009c0470..0x009c050a`).
///
/// Replicates ARM `sxth; eor asr #15; sub asr #15; sxth` via [`i16::wrapping_abs`]:
/// `-32768i16` wraps back to `-32768i16` before converting to `f32` and comparing against
/// `energy_threshold`.
pub fn update_energy_gate(
    pcm: &[i16],
    classes: &[AedClassInfo],
    counts: &mut [u32],
    max_amp: &mut i16,
) {
    for &s in pcm {
        let abs_s16 = s.wrapping_abs();
        let abs_f32 = abs_s16 as f32;
        for (cls, cnt) in classes.iter().zip(counts.iter_mut()) {
            if abs_f32 >= cls.energy_threshold {
                *cnt = cnt.saturating_add(1);
            }
        }
        if abs_s16 > *max_amp {
            *max_amp = abs_s16;
        }
    }
}

/// Exact `libpryon.so` regular AED event decision (`0x009c0a90..0x009c0b16`).
#[inline]
pub fn decide_regular(cls: &AedClassInfo, score: f32, energy_samples: u32) -> AedRegularDecision {
    if !score.is_finite() {
        return AedRegularDecision {
            detected: false,
            near_miss: false,
            confidence: 0.0,
        };
    }
    let confidence = score * cls.scale_factor;
    if score < cls.near_miss_threshold {
        AedRegularDecision {
            detected: false,
            near_miss: false,
            confidence,
        }
    } else if energy_samples < cls.energy_min_samples {
        AedRegularDecision {
            detected: false,
            near_miss: true,
            confidence,
        }
    } else if score >= cls.threshold {
        AedRegularDecision {
            detected: true,
            near_miss: false,
            confidence,
        }
    } else {
        AedRegularDecision {
            detected: false,
            near_miss: true,
            confidence,
        }
    }
}

/// Exact causal trailing moving median filter matching `libpryon.so 0x00bf2b7c..0x00bf2c96`.
pub fn causal_moving_median(scores: &[f32], k: usize) -> Vec<f32> {
    if k <= 1 {
        return scores.to_vec();
    }
    assert!(k <= scores.len(), "causal_moving_median requires k <= scores.len()");
    let mut out = vec![0.0_f32; scores.len()];
    let mut buf = vec![0.0_f32; k];
    for i in 0..scores.len() {
        let win = (i + 1).min(k);
        for j in 0..win {
            buf[j] = scores[i - j];
        }
        buf[..win].sort_by(|a, b| a.total_cmp(b));
        out[i] = if win % 2 == 1 {
            buf[win / 2]
        } else {
            0.5_f32 * (buf[win / 2 - 1] + buf[win / 2])
        };
    }
    out
}

/// Zero-allocation streaming causal trailing `k=5` median filter (`0x00bf2b7c..0x00bf2c96`).
#[derive(Clone, Debug)]
pub struct CausalMedianFilter5 {
    buf: [f32; 5],
    head: usize,
    filled: usize,
}

impl Default for CausalMedianFilter5 {
    fn default() -> Self {
        Self::new()
    }
}

impl CausalMedianFilter5 {
    pub const fn new() -> Self {
        Self {
            buf: [0.0; 5],
            head: 0,
            filled: 0,
        }
    }

    pub fn reset(&mut self) {
        self.buf = [0.0; 5];
        self.head = 0;
        self.filled = 0;
    }

    /// Pushes one sample and returns the median over the trailing `min(count, 5)` samples.
    #[inline]
    pub fn push(&mut self, score: f32) -> f32 {
        self.buf[self.head] = score;
        self.head = (self.head + 1) % 5;
        if self.filled < 5 {
            self.filled += 1;
        }
        let win = self.filled;
        let mut tmp = [0.0_f32; 5];
        for j in 0..win {
            let idx = (self.head + 5 - 1 - j) % 5;
            tmp[j] = self.buf[idx];
        }
        tmp[..win].sort_by(|a, b| a.total_cmp(b));
        if win % 2 == 1 {
            tmp[win / 2]
        } else {
            0.5_f32 * (tmp[win / 2 - 1] + tmp[win / 2])
        }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum RepeatEventState {
    TentativeAccept,   // 0
    CompletedAccept,   // 1
    TentativeNearMiss, // 2
    CompletedNearMiss, // 3
}

#[derive(Clone, Copy, Debug)]
struct RepeatEvent {
    state: RepeatEventState,
    max_score: f32,
    #[allow(dead_code)]
    start_frame: i64,
    end_frame: i64,
}

/// Exact 4-state `AedRepeatPatternDetector` (`libpryon.so 0x00a3962c..0x00a39b46`) for AED v2
/// immediate events (`handclap`, `knock`).
#[derive(Clone, Debug)]
pub struct AedRepeatPatternDetector {
    config: AedRepeatConfig,
    det_threshold: f32,
    near_miss_threshold: f32,
    scale_factor: f32,
    median: CausalMedianFilter5,
    events: VecDeque<RepeatEvent>,
    accept_count: u32,
    nm_count: u32,
    accept_min_score: f32,
    nm_min_score: f32,
    last_accept: Option<RepeatEvent>,
}

impl AedRepeatPatternDetector {
    pub fn new(
        config: AedRepeatConfig,
        det_threshold: f32,
        near_miss_threshold: f32,
        scale_factor: f32,
    ) -> Self {
        assert!(
            config.accept_range.0 <= config.accept_range.1,
            "accept_range min must be <= max"
        );
        assert!(
            config.nm_range.0 <= config.nm_range.1,
            "nm_range min must be <= max"
        );
        let max_q = config.accept_range.1.max(config.nm_range.1) as usize;
        Self {
            config,
            det_threshold,
            near_miss_threshold,
            scale_factor,
            median: CausalMedianFilter5::new(),
            events: VecDeque::with_capacity(max_q.saturating_add(1)),
            accept_count: 0,
            nm_count: 0,
            accept_min_score: f32::MAX,
            nm_min_score: f32::MAX,
            last_accept: None,
        }
    }

    /// Stock AED v2 `handclap` immediate detector (`det=0.915`, `nm=0.80`, `accept=(2,2)`, `nm=(1,2)`).
    pub fn handclap() -> Self {
        Self::new(AedRepeatConfig::handclap(), 0.915, 0.80, 1.0)
    }

    /// Stock AED v2 `knock` immediate detector (`det=0.945`, `nm=0.81`, `accept=(2,5)`, `nm=(1,5)`).
    pub fn knock() -> Self {
        Self::new(AedRepeatConfig::knock(), 0.945, 0.81, 1.0)
    }

    #[inline]
    pub fn config(&self) -> AedRepeatConfig {
        self.config
    }

    /// Resets both the repeat-sequence state and the causal median filter.
    pub fn reset(&mut self) {
        self.reset_sequence();
        self.median.reset();
    }

    /// Resets only the event sequence counters/deque (`libpryon.so 0x00a39f1c`).
    pub fn reset_sequence(&mut self) {
        self.events.clear();
        self.accept_count = 0;
        self.nm_count = 0;
        self.accept_min_score = f32::MAX;
        self.nm_min_score = f32::MAX;
        self.last_accept = None;
    }

    /// Filters `raw_score` through [`CausalMedianFilter5`] and steps the 4-state detector.
    pub fn step_raw(
        &mut self,
        frame_idx: i64,
        raw_score: f32,
        energy_ok: bool,
    ) -> Option<AedRepeatEmission> {
        let smoothed = self.median.push(raw_score);
        self.step_smoothed(frame_idx, smoothed, energy_ok)
    }

    /// Steps the 4-state detector with an already median-filtered score (`docs/05` §1.5).
    pub fn step_smoothed(
        &mut self,
        frame_idx: i64,
        smoothed_score: f32,
        energy_ok: bool,
    ) -> Option<AedRepeatEmission> {
        let score = if smoothed_score.is_finite() {
            smoothed_score
        } else {
            f32::NEG_INFINITY
        };
        let mut emitted = None;
        let mut accept_handled = false;

        if self.accept_count > 0 {
            if let Some(last) = self.last_accept {
                if frame_idx.saturating_sub(last.end_frame) >= self.config.timeout_frames {
                    if energy_ok
                        && self.accept_count >= self.config.accept_range.0
                        && self.accept_count <= self.config.accept_range.1
                    {
                        emitted = Some(AedRepeatEmission {
                            detected: true,
                            near_miss: false,
                            score: self.accept_min_score,
                            confidence: self.accept_min_score * self.scale_factor,
                        });
                        accept_handled = true;
                    }
                    self.reset_sequence();
                }
            }
        }
        if !accept_handled && self.nm_count > 0 {
            if let Some(last) = self.events.back() {
                if frame_idx.saturating_sub(last.end_frame) >= self.config.timeout_frames {
                    if self.nm_count >= self.config.nm_range.0
                        && self.nm_count <= self.config.nm_range.1
                    {
                        emitted = Some(AedRepeatEmission {
                            detected: false,
                            near_miss: true,
                            score: self.nm_min_score,
                            confidence: self.nm_min_score * self.scale_factor,
                        });
                    }
                    self.nm_count = 0;
                    self.nm_min_score = f32::MAX;
                }
            }
        }

        let max_q = self.config.accept_range.1.max(self.config.nm_range.1) as usize;
        match self.events.back().map(|e| e.state) {
            Some(RepeatEventState::TentativeAccept) => {
                if score >= self.det_threshold {
                    if let Some(ev) = self.events.back_mut() {
                        ev.end_frame = frame_idx;
                        ev.max_score = ev.max_score.max(score);
                    }
                } else {
                    let finalized = if let Some(ev) = self.events.back_mut() {
                        ev.state = RepeatEventState::CompletedAccept;
                        *ev
                    } else {
                        return emitted;
                    };
                    self.accept_count = self.accept_count.saturating_add(1);
                    self.accept_min_score = self.accept_min_score.min(finalized.max_score);
                    self.nm_min_score = self.nm_min_score.min(finalized.max_score);
                    self.last_accept = Some(finalized);
                    if self.events.len() > max_q {
                        self.events.pop_front();
                    }
                }
            }
            Some(RepeatEventState::TentativeNearMiss) => {
                if score >= self.near_miss_threshold {
                    if let Some(ev) = self.events.back_mut() {
                        ev.end_frame = frame_idx;
                        ev.max_score = ev.max_score.max(score);
                        if score >= self.det_threshold {
                            ev.state = RepeatEventState::TentativeAccept;
                        }
                    }
                } else {
                    let max_score = if let Some(ev) = self.events.back_mut() {
                        ev.state = RepeatEventState::CompletedNearMiss;
                        ev.max_score
                    } else {
                        return emitted;
                    };
                    self.nm_count = self.nm_count.saturating_add(1);
                    self.nm_min_score = self.nm_min_score.min(max_score);
                    if self.events.len() > max_q {
                        self.events.pop_front();
                    }
                }
            }
            _ => {
                let cooled = self.events.back().map_or(true, |e| {
                    frame_idx.saturating_sub(e.end_frame) >= self.config.cooldown_frames
                });
                if score >= self.near_miss_threshold && cooled {
                    let state = if score >= self.det_threshold {
                        RepeatEventState::TentativeAccept
                    } else {
                        RepeatEventState::TentativeNearMiss
                    };
                    self.events.push_back(RepeatEvent {
                        state,
                        max_score: score,
                        start_frame: frame_idx,
                        end_frame: frame_idx,
                    });
                }
            }
        }
        emitted
    }
}

/// Streaming AED pipeline wrapping `aed_qmlp.ene` with `CmnState<20>`, branch-major batch
/// execution (`batch_size > 1`), signed `int16` energy gating, and `9980 ms` single-emission
/// reset-interval tracking.
pub struct AedPipeline<B: EneBackend> {
    session: EneSession<B>,
    cmn: CmnState<AED_NUM_BINS>,
    classes: Vec<AedClassInfo>,
    batch_size: usize,
    skip_frame_count: usize,
    frames_seen: u64,
    batch_inputs_flat: Vec<f32>,
    batch_outputs_flat: Vec<f32>,
    batch_filled: usize,
    batch_max: [f32; AED_NUM_CLASSES],
    last_probs: [f32; AED_NUM_CLASSES],
    // Exact `AcousticEventDetector` energy gate & 998-frame reset-interval tracking (`docs/05` §1.4).
    energy_counts: Vec<u32>,
    max_energy_level: i16,
    pcm_energy_fed: bool,
    reset_interval_frames: u64,
    interval_frames: u64,
    interval_emitted: Vec<bool>,
}

impl<B: EneBackend> AedPipeline<B> {
    /// Creates an `AedPipeline` from `aed_qmlp.ene` bytes with `batch_size` (`1` or `6`).
    pub fn new(ene_bytes: Vec<u8>, backend: B, batch_size: usize) -> Result<Self, RuntimeError> {
        Self::from_bytes(&ene_bytes, backend, batch_size)
    }

    /// Creates an `AedPipeline` from a borrowed `aed_qmlp.ene` slice (e.g. `mmap` or short-lived read).
    pub fn from_bytes(ene_bytes: &[u8], backend: B, batch_size: usize) -> Result<Self, RuntimeError> {
        if batch_size == 0 {
            return Err(RuntimeError::Pipeline("AED batch_size must be >= 1".to_string()));
        }
        let session = EneSession::from_bytes(ene_bytes, backend)?;
        if session.input_count() < 1 || session.output_count() < 1 {
            return Err(RuntimeError::Pipeline(
                "aed_qmlp must have >= 1 input and >= 1 output".to_string(),
            ));
        }
        if session.input_len(0) != AED_NUM_BINS {
            return Err(RuntimeError::ShapeMismatch {
                context: "aed_qmlp input dim",
                expected: AED_NUM_BINS,
                actual: session.input_len(0),
            });
        }
        if session.output_len(0) != AED_NUM_CLASSES {
            return Err(RuntimeError::ShapeMismatch {
                context: "aed_qmlp output dim",
                expected: AED_NUM_CLASSES,
                actual: session.output_len(0),
            });
        }
        let classes = load_classes_from_metadata(session.metadata());
        let num_classes = classes.len();
        let skip_frame_count = session
            .metadata()
            .and_then(|m| m.get("skip_frame_count_hint"))
            .and_then(JsonValue::as_usize)
            .unwrap_or(0);

        Ok(Self {
            session,
            cmn: CmnState::aed_default(),
            classes,
            batch_size,
            skip_frame_count,
            frames_seen: 0,
            batch_inputs_flat: vec![0.0_f32; batch_size * AED_NUM_BINS],
            batch_outputs_flat: vec![0.0_f32; batch_size * AED_NUM_CLASSES],
            batch_filled: 0,
            batch_max: [0.0_f32; AED_NUM_CLASSES],
            last_probs: [0.0_f32; AED_NUM_CLASSES],
            energy_counts: vec![0_u32; num_classes],
            max_energy_level: 0,
            pcm_energy_fed: false,
            reset_interval_frames: AED_RESET_INTERVAL_FRAMES_V1,
            interval_frames: 0,
            interval_emitted: vec![false; num_classes],
        })
    }

    #[inline]
    pub fn batch_size(&self) -> usize {
        self.batch_size
    }

    #[inline]
    pub fn is_branch_major(&self) -> bool {
        self.session.is_branch_major()
    }

    #[inline]
    pub fn classes(&self) -> &[AedClassInfo] {
        &self.classes
    }

    #[inline]
    pub fn set_skip_frame_count(&mut self, skip: usize) {
        self.skip_frame_count = skip;
    }

    #[inline]
    pub fn reset_interval_frames(&self) -> u64 {
        self.reset_interval_frames
    }

    #[inline]
    pub fn set_reset_interval_frames(&mut self, frames: u64) {
        assert!(frames > 0, "reset_interval_frames must be > 0");
        self.reset_interval_frames = frames;
    }

    #[inline]
    pub fn interval_frames(&self) -> u64 {
        self.interval_frames
    }

    #[inline]
    pub fn energy_counts(&self) -> &[u32] {
        &self.energy_counts
    }

    #[inline]
    pub fn max_energy_level(&self) -> i16 {
        self.max_energy_level
    }

    #[inline]
    pub fn interval_emitted(&self) -> &[bool] {
        &self.interval_emitted
    }

    #[inline]
    pub fn cmn_state(&self) -> &CmnState<AED_NUM_BINS> {
        &self.cmn
    }

    #[inline]
    pub fn cmn_state_mut(&mut self) -> &mut CmnState<AED_NUM_BINS> {
        &mut self.cmn
    }

    pub fn reset(&mut self) {
        self.session.reset_state();
        self.cmn.reset();
        self.frames_seen = 0;
        self.batch_inputs_flat.fill(0.0);
        self.batch_outputs_flat.fill(0.0);
        self.batch_filled = 0;
        self.batch_max = [0.0_f32; AED_NUM_CLASSES];
        self.last_probs = [0.0_f32; AED_NUM_CLASSES];
        self.energy_counts.fill(0);
        self.max_energy_level = 0;
        self.pcm_energy_fed = false;
        self.interval_frames = 0;
        self.interval_emitted.fill(false);
    }

    /// Feeds raw `int16` PCM samples for the current frame into the exact `libpryon.so`
    /// signed `int16` energy gate (`108` for `humanPresence`, `82` for others, `32768` disabled).
    ///
    /// If callers never invoke this method, the energy gate defaults to pass so LFBE-only
    /// callers keep working unchanged.
    pub fn push_pcm_i16_frame_energy(&mut self, pcm: &[i16]) {
        self.pcm_energy_fed = true;
        update_energy_gate(
            pcm,
            &self.classes,
            &mut self.energy_counts,
            &mut self.max_energy_level,
        );
    }

    /// Runs a single 20-bin LFBE frame directly through `aed_qmlp` (optionally applying decaying CMN).
    pub fn step_frame(
        &mut self,
        frame_20: &[f32; AED_NUM_BINS],
        apply_cmn: bool,
    ) -> Result<[f32; AED_NUM_CLASSES], RuntimeError> {
        let mut feat = *frame_20;
        if apply_cmn {
            self.cmn.apply_inplace(&mut feat);
        }
        self.session.step(&[&feat])?;
        let mut probs = [0.0_f32; AED_NUM_CLASSES];
        probs.copy_from_slice(self.session.output(0));
        self.last_probs = probs;
        Ok(probs)
    }

    /// Pushes one 20-bin LFBE frame respecting `skip_frame_count` and `batch_size`, buffering
    /// `batch_size` CMN-normalized frames and executing [`EneSession::step_batch_branch_major`]
    /// in one shot when the batch fills.
    ///
    /// Regular event decisions use the final frame posterior directly (no temporal smoothing)
    /// and track at most one emission per class per `reset_interval_frames` (`998` frames =
    /// `9980 ms` @ 10 ms).
    pub fn push_lfbe20(
        &mut self,
        frame_20: &[f32; AED_NUM_BINS],
        apply_cmn: bool,
    ) -> Result<Option<AedResult>, RuntimeError> {
        let frame_idx = self.frames_seen;
        self.frames_seen += 1;
        self.interval_frames += 1;

        // Always update CMN on incoming frames when requested so running mean stays accurate.
        let mut feat = *frame_20;
        if apply_cmn {
            self.cmn.apply_inplace(&mut feat);
        }

        let stride = self.skip_frame_count.saturating_add(1);
        if stride > 1 && (frame_idx as usize) % stride != 0 {
            return Ok(None);
        }

        let in_off = self.batch_filled * AED_NUM_BINS;
        self.batch_inputs_flat[in_off..in_off + AED_NUM_BINS].copy_from_slice(&feat);
        self.batch_filled += 1;

        if self.batch_filled < self.batch_size {
            return Ok(None);
        }

        if self.batch_size > 1 {
            self.session.step_batch_branch_major(
                &self.batch_inputs_flat,
                self.batch_size,
                &mut self.batch_outputs_flat,
            )?;
        } else {
            self.session
                .step(&[&self.batch_inputs_flat[..AED_NUM_BINS]])?;
            self.batch_outputs_flat[..AED_NUM_CLASSES].copy_from_slice(self.session.output(0));
        }

        let mut max_probs = [0.0_f32; AED_NUM_CLASSES];
        max_probs.copy_from_slice(&self.batch_outputs_flat[..AED_NUM_CLASSES]);
        for t in 1..self.batch_size {
            let row = &self.batch_outputs_flat[t * AED_NUM_CLASSES..(t + 1) * AED_NUM_CLASSES];
            for c in 0..AED_NUM_CLASSES {
                if row[c] > max_probs[c] {
                    max_probs[c] = row[c];
                }
            }
        }
        let last_off = (self.batch_size - 1) * AED_NUM_CLASSES;
        let mut probs = [0.0_f32; AED_NUM_CLASSES];
        probs.copy_from_slice(&self.batch_outputs_flat[last_off..last_off + AED_NUM_CLASSES]);
        self.last_probs = probs;
        self.batch_max = max_probs;
        self.batch_filled = 0;

        let mut detections = Vec::new();
        let mut near_misses = Vec::new();
        for (ci, cls) in self.classes.iter().enumerate() {
            if cls.index >= AED_NUM_CLASSES {
                continue;
            }
            let score = probs[cls.index];
            let energy_samples = if self.pcm_energy_fed {
                self.energy_counts[ci]
            } else {
                cls.energy_min_samples
            };
            let decision = decide_regular(cls, score, energy_samples);
            if decision.detected {
                if !self.interval_emitted[ci] {
                    self.interval_emitted[ci] = true;
                    detections.push((cls.name.clone(), decision.confidence));
                }
            } else if decision.near_miss {
                near_misses.push((cls.name.clone(), decision.confidence));
            }
        }

        let max_energy_level = self.max_energy_level;
        let interval_reset = self.interval_frames >= self.reset_interval_frames;
        if interval_reset {
            self.interval_frames %= self.reset_interval_frames;
            self.energy_counts.fill(0);
            self.max_energy_level = 0;
            self.interval_emitted.fill(false);
        }

        Ok(Some(AedResult {
            frame_index: frame_idx,
            probs,
            max_probs,
            detections,
            near_misses,
            interval_reset,
            max_energy_level,
        }))
    }
}

fn load_classes_from_metadata(meta: Option<&JsonValue>) -> Vec<AedClassInfo> {
    let mut classes = default_aed_classes();
    if let Some(arr) = meta
        .and_then(|m| m.get("aed_classes"))
        .and_then(JsonValue::as_array)
    {
        for entry in arr {
            let idx = entry.get("index").and_then(JsonValue::as_usize);
            let name = entry.get("name").and_then(JsonValue::as_str);
            let thr = entry
                .get("detectionThreshold")
                .and_then(JsonValue::as_f64)
                .map(|v| v as f32);
            let nm_thr = entry
                .get("nearMissThreshold")
                .and_then(JsonValue::as_f64)
                .map(|v| v as f32);
            let energy_thr = entry
                .get("energyThreshold")
                .and_then(JsonValue::as_f64)
                .map(|v| v as f32);
            let energy_min = entry
                .get("energyMinNumSamples")
                .and_then(JsonValue::as_usize)
                .map(|v| v as u32);
            let scale = entry
                .get("confidenceScoreScaleFactor")
                .and_then(JsonValue::as_f64)
                .map(|v| v as f32);
            if let (Some(i), Some(n)) = (idx, name) {
                if let Some(slot) = classes.iter_mut().find(|c| c.index == i) {
                    slot.name = n.to_string();
                    if let Some(t) = thr {
                        slot.threshold = t;
                    }
                    if let Some(nm) = nm_thr {
                        slot.near_miss_threshold = nm;
                    }
                    if let Some(et) = energy_thr {
                        slot.energy_threshold = et;
                    }
                    if let Some(em) = energy_min {
                        slot.energy_min_samples = em;
                    }
                    if let Some(sf) = scale {
                        slot.scale_factor = sf;
                    }
                }
            }
        }
    }
    classes
}

#[cfg(test)]
mod tests {
    use super::*;
    use ene_format::{
        align_up, pack_i8_nr4_k16, ActKind, DType, EneBuilder, IoEntry, OpCode, OpDesc,
        StateSlotDesc, StateSlotKind, TensorDesc, EPILOGUE_DNNRT_QMAT, EPILOGUE_GATE_GIFO,
        NO_INIT_BLOB, NO_OFFSET, NO_STATE, TENSOR_FLAG_INPUT, TENSOR_FLAG_OUTPUT,
        TENSOR_FLAG_SCRATCH,
    };
    use ene_kernels::ScalarRefBackend;

    fn append_dnnrt_lstm_weights(
        b: &mut EneBuilder,
        w: &[i8],
        rows: usize,
        cols: usize,
        bias: Option<&[f32]>,
    ) -> (u64, u64) {
        let n_pad = align_up(rows, 4);
        let packed = pack_i8_nr4_k16(w, rows, cols);
        let w_off = b.weight_blob.len() as u64;
        for v in packed {
            b.weight_blob.push(v as u8);
        }
        let m_off = b.weight_blob.len() as u64;
        let k_pad = align_up(cols, 16);
        let _ = k_pad;
        for r in 0..n_pad {
            let v = if r < rows { 0.01_f32 } else { 0.0 };
            b.weight_blob.extend_from_slice(&v.to_le_bytes());
        }
        for r in 0..n_pad {
            let v = if r < rows { 0.0_f32 } else { 0.0 };
            b.weight_blob.extend_from_slice(&v.to_le_bytes());
        }
        for r in 0..n_pad {
            let v = if r < rows { 0.005_f32 } else { 0.0 };
            b.weight_blob.extend_from_slice(&v.to_le_bytes());
        }
        for r in 0..n_pad {
            let sum: i32 = if r < rows {
                w[r * cols..(r + 1) * cols].iter().map(|&x| x as i32).sum()
            } else {
                0
            };
            b.weight_blob.extend_from_slice(&sum.to_le_bytes());
        }
        for r in 0..n_pad {
            let bv = match bias {
                Some(bs) if r < rows => bs[r],
                _ => 0.0_f32,
            };
            b.weight_blob.extend_from_slice(&bv.to_le_bytes());
        }
        (w_off, m_off)
    }

    fn build_synthetic_aed_branch_major_ene() -> Vec<u8> {
        let mut b = EneBuilder::new();
        b.max_batch_m = 6;
        b.peak_arena_bytes = 2048;
        b.state_bank_bytes = 2048;

        // Tensors:
        // 0: input [1, 20] @ 512 (80 B)
        // 1: gates_scratch [1, 64] @ 0 (256 B)
        // 2: h0 [1, 16] @ 640 (64 B)
        // 3: aff_cat [1, 2] @ 704 (8 B)
        // 4: h_b0 [1, 16] @ 512 (64 B)
        // 5: h_b1 [1, 16] @ 512 (64 B)
        // 6: sel_out [1, 12] @ 0 (48 B)
        // 7: output [1, 12] @ 64 (48 B)
        let defs = [
            (512, 80, [1, 20, 0, 0], TENSOR_FLAG_INPUT, 0),
            (0, 256, [1, 64, 0, 0], TENSOR_FLAG_SCRATCH, 1),
            (640, 64, [1, 16, 0, 0], 0, 2),
            (704, 8, [1, 2, 0, 0], 0, 3),
            (512, 64, [1, 16, 0, 0], 0, 4),
            (512, 64, [1, 16, 0, 0], 0, 5),
            (0, 48, [1, 12, 0, 0], 0, 6),
            (64, 48, [1, 12, 0, 0], TENSOR_FLAG_OUTPUT, 7),
        ];
        for (off, len, dims, flags, id) in defs {
            b.tensors.push(TensorDesc {
                arena_offset: off,
                byte_len: len,
                dims,
                dtype: DType::F32 as u8,
                flags,
                reserved: 0,
                id,
                name_hash: id + 1,
                reserved2: 0,
            });
        }
        b.io_table.extend_from_slice(
            &IoEntry {
                tensor_id: 0,
                direction: 0,
                rank: 3,
                reserved: 0,
                dims: [1, 1, 20, 0],
            }
            .to_le_bytes(),
        );
        b.io_table.extend_from_slice(
            &IoEntry {
                tensor_id: 7,
                direction: 1,
                rank: 3,
                reserved: 0,
                dims: [1, 1, 12, 0],
            }
            .to_le_bytes(),
        );

        for idx in 0..6u32 {
            let pair = if idx % 2 == 0 { idx + 1 } else { idx - 1 };
            b.state_slots.push(StateSlotDesc {
                bank_offset: idx * 64,
                byte_len: 64,
                init_blob_offset: NO_INIT_BLOB,
                rows: 1,
                cols: 16,
                dtype: DType::F32 as u8,
                kind: if idx % 2 == 0 {
                    StateSlotKind::LstmH as u8
                } else {
                    StateSlotKind::LstmC as u8
                },
                reserved: 0,
                pair_id: pair,
                name_hash: idx + 10,
                reserved2: 0,
            });
        }

        let make_w = |rows: usize, cols: usize, seed: i32| -> Vec<i8> {
            (0..rows * cols)
                .map(|i| (((i as i32 * 13 + seed * 7) % 41) - 20) as i8)
                .collect()
        };

        // Stem Hlstm0: k=20, h=16, n=64
        let wx0 = make_w(64, 20, 1);
        let wr0 = make_w(64, 16, 2);
        let b0: Vec<f32> = (0..64).map(|i| (i as f32 - 32.0) * 0.01).collect();
        let (wx0_w, wx0_m) = append_dnnrt_lstm_weights(&mut b, &wx0, 64, 20, Some(&b0));
        let (wr0_w, wr0_m) = append_dnnrt_lstm_weights(&mut b, &wr0, 64, 16, None);
        let aux0 = b.aux_f32_blob.len() as u64;
        b.aux_f32_blob.extend_from_slice(&wr0_w.to_le_bytes());
        b.aux_f32_blob.extend_from_slice(&wr0_m.to_le_bytes());
        b.ops.push(OpDesc {
            opcode: OpCode::LstmStepFused as u8,
            epilogue_flags: EPILOGUE_GATE_GIFO | EPILOGUE_DNNRT_QMAT,
            quant_dtype: DType::I8 as u8,
            src0: 0,
            dst: 2,
            state_slot: 0,
            m: 1,
            k: 20,
            n: 64,
            weight_off: wx0_w,
            meta_off: wx0_m,
            aux_off: aux0,
            param0: 16,
            param1: 1,
            ..OpDesc::default()
        });

        // 2 independent branches: (Hlstm_i -> Affine_i)
        for br in 0..2usize {
            let wx = make_w(64, 16, (br * 5 + 3) as i32);
            let wr = make_w(64, 16, (br * 5 + 4) as i32);
            let bias: Vec<f32> = (0..64).map(|i| (i as f32 - 20.0) * 0.015).collect();
            let (wx_w, wx_m) = append_dnnrt_lstm_weights(&mut b, &wx, 64, 16, Some(&bias));
            let (wr_w, wr_m) = append_dnnrt_lstm_weights(&mut b, &wr, 64, 16, None);
            let aux = b.aux_f32_blob.len() as u64;
            b.aux_f32_blob.extend_from_slice(&wr_w.to_le_bytes());
            b.aux_f32_blob.extend_from_slice(&wr_m.to_le_bytes());
            b.ops.push(OpDesc {
                opcode: OpCode::LstmStepFused as u8,
                epilogue_flags: EPILOGUE_GATE_GIFO | EPILOGUE_DNNRT_QMAT,
                quant_dtype: DType::I8 as u8,
                src0: 2,
                dst: (4 + br) as u16,
                state_slot: (2 + 2 * br) as u16,
                m: 1,
                k: 16,
                n: 64,
                weight_off: wx_w,
                meta_off: wx_m,
                aux_off: aux,
                param0: 16,
                param1: 1,
                ..OpDesc::default()
            });

            let aff_off = b.aux_f32_blob.len() as u64;
            for j in 0..16 {
                let wv = ((j as f32 + br as f32) * 0.1).sin();
                b.aux_f32_blob.extend_from_slice(&wv.to_le_bytes());
            }
            let bv = if br == 0 { 0.25_f32 } else { -0.35_f32 };
            b.aux_f32_blob.extend_from_slice(&bv.to_le_bytes());
            b.ops.push(OpDesc {
                opcode: OpCode::AffineF32 as u8,
                quant_dtype: DType::F32 as u8,
                src0: (4 + br) as u16,
                dst: 3,
                state_slot: NO_STATE,
                m: 1,
                k: 16,
                n: 1,
                aux_off: aff_off,
                param0: br as u32,
                ..OpDesc::default()
            });
        }

        // SelectorAlias [2] -> [12]
        let sel_off = b.aux_f32_blob.len() as u64;
        for c in 0..12u32 {
            b.aux_f32_blob.extend_from_slice(&(c % 2).to_le_bytes());
        }
        b.ops.push(OpDesc {
            opcode: OpCode::SelectorAlias as u8,
            quant_dtype: DType::F32 as u8,
            src0: 3,
            dst: 6,
            state_slot: NO_STATE,
            m: 1,
            k: 2,
            n: 12,
            aux_off: sel_off,
            ..OpDesc::default()
        });

        // Sigmoid [12] -> [12]
        b.ops.push(OpDesc {
            opcode: OpCode::ElementwiseAct as u8,
            quant_dtype: DType::F32 as u8,
            src0: 6,
            dst: 7,
            state_slot: NO_STATE,
            m: 1,
            k: 12,
            n: 12,
            param0: ActKind::Sigmoid as u32,
            aux_off: NO_OFFSET,
            ..OpDesc::default()
        });

        b.build().expect("build synthetic AED ENE1")
    }

    #[test]
    fn energy_gate_matches_libpryon_int16_wrapping_and_thresholds() {
        let mut classes = default_aed_classes();
        // Disable class 11 (runningWater) as in AED v2 (32768.0).
        classes[11].energy_threshold = AED_ENERGY_THRESHOLD_DISABLED;
        let mut counts = vec![0u32; classes.len()];
        let mut max_amp = 0i16;

        // -32768 wraps to -32768 via wrapping_abs(), so it must NOT trigger any threshold!
        update_energy_gate(&[-32768, 81, -81], &classes, &mut counts, &mut max_amp);
        assert_eq!(counts[0], 0); // humanPresence (108)
        assert_eq!(counts[1], 0); // smokeAlarm (82)
        assert_eq!(max_amp, 81);

        // -82 hits abs 82 -> triggers class 1..10, NOT humanPresence (108), NOT disabled (32768).
        update_energy_gate(&[-82, 107], &classes, &mut counts, &mut max_amp);
        assert_eq!(counts[0], 0);
        assert_eq!(counts[1], 2);
        assert_eq!(counts[11], 0);
        assert_eq!(max_amp, 107);

        // -108 hits abs 108 -> triggers humanPresence too.
        update_energy_gate(&[-108, 32767], &classes, &mut counts, &mut max_amp);
        assert_eq!(counts[0], 2);
        assert_eq!(counts[1], 4);
        assert_eq!(counts[11], 0);
        assert_eq!(max_amp, 32767);
    }

    #[test]
    fn regular_decision_and_998_frame_reset_single_emission() {
        let classes = default_aed_classes();
        let hp = &classes[0]; // det=0.79, nm=0.60, energy=108
        assert_eq!(
            decide_regular(hp, 0.59, 10),
            AedRegularDecision {
                detected: false,
                near_miss: false,
                confidence: 0.59,
            }
        );
        // Score >= det_thr but energy == 0 -> near_miss = true, detected = false!
        assert_eq!(
            decide_regular(hp, 0.90, 0),
            AedRegularDecision {
                detected: false,
                near_miss: true,
                confidence: 0.90,
            }
        );
        assert_eq!(
            decide_regular(hp, 0.70, 5),
            AedRegularDecision {
                detected: false,
                near_miss: true,
                confidence: 0.70,
            }
        );
        assert_eq!(
            decide_regular(hp, 0.79, 1),
            AedRegularDecision {
                detected: true,
                near_miss: false,
                confidence: 0.79,
            }
        );

        let ene = build_synthetic_aed_branch_major_ene();
        let mut pipe = AedPipeline::new(ene, ScalarRefBackend, 1).expect("pipe");
        // Lower class 0 threshold so synthetic output always crosses it; verify single emission
        // per 998-frame reset interval and energy gate behavior.
        pipe.classes[0].threshold = 0.0;
        pipe.classes[0].near_miss_threshold = 0.0;
        let frame = [0.5_f32; AED_NUM_BINS];

        // Silent PCM -> energy gate blocks detection across entire interval.
        pipe.push_pcm_i16_frame_energy(&[0i16; 160]);
        let r0 = pipe.push_lfbe20(&frame, false).unwrap().unwrap();
        assert!(r0.detections.is_empty());
        assert!(r0.near_misses.iter().any(|(n, _)| n == "humanPresence"));

        // Feed loud sample -> detects exactly once on frame 1, then suppressed until frame 998 reset.
        let mut detect_frames = Vec::new();
        for f in 1..1005 {
            pipe.push_pcm_i16_frame_energy(&[500i16; 1]);
            let r = pipe.push_lfbe20(&frame, false).unwrap().unwrap();
            if r.detections.iter().any(|(n, _)| n == "humanPresence") {
                detect_frames.push(f);
            }
        }
        assert_eq!(detect_frames, vec![1, 998]);
    }

    #[test]
    fn causal_median_filter5_matches_batch_and_libpryon_edge_cases() {
        let seq = [0.1_f32, 0.9, 0.2, 0.8, 0.3, 0.95, 0.96, 0.05, 0.02, 0.99];
        let batch = causal_moving_median(&seq, 5);
        let mut stream = CausalMedianFilter5::new();
        for (i, &x) in seq.iter().enumerate() {
            let y = stream.push(x);
            assert_eq!(y.to_bits(), batch[i].to_bits(), "mismatch at {i}");
        }
        // Check exact startup windows:
        // win=1: [0.1] -> 0.1
        // win=2: [0.1, 0.9] -> 0.5
        // win=3: [0.1, 0.2, 0.9] -> 0.2
        // win=4: [0.1, 0.2, 0.8, 0.9] -> 0.5
        // win=5: [0.1, 0.2, 0.3, 0.8, 0.9] -> 0.3
        assert!((batch[0] - 0.1).abs() <= 1e-6);
        assert!((batch[1] - 0.5).abs() <= 1e-6);
        assert!((batch[2] - 0.2).abs() <= 1e-6);
        assert!((batch[3] - 0.5).abs() <= 1e-6);
        assert!((batch[4] - 0.3).abs() <= 1e-6);
        // k <= 1 returns copy unchanged.
        assert_eq!(causal_moving_median(&seq, 1), seq);
    }

    #[test]
    fn repeat_pattern_detector_handclap_and_knock_4_state_machine() {
        // Handclap: accept=(2,2), nm=(1,2), cooldown=5, timeout=75, det=0.915, nm=0.80.
        let mut clap = AedRepeatPatternDetector::handclap();
        let mut emitted = Vec::new();
        fn feed(
            det: &mut AedRepeatPatternDetector,
            emitted: &mut Vec<(i64, AedRepeatEmission)>,
            start: i64,
            end: i64,
            score: f32,
            energy_ok: bool,
        ) {
            for f in start..=end {
                if let Some(ev) = det.step_smoothed(f, score, energy_ok) {
                    emitted.push((f, ev));
                }
            }
        }
        // Two valid claps separated by cooldown=6 frames (end=11, next=17).
        feed(&mut clap, &mut emitted, 0, 9, 0.0, true);
        feed(&mut clap, &mut emitted, 10, 11, 0.95, true);
        feed(&mut clap, &mut emitted, 12, 16, 0.0, true); // frame 12 finalizes clap 1 (end_frame=11)
        feed(&mut clap, &mut emitted, 17, 18, 0.93, true); // 17 - 11 = 6 >= cooldown(5)
        feed(&mut clap, &mut emitted, 19, 95, 0.0, true); // frame 19 finalizes clap 2 (end_frame=18); timeout at 18+75=93
        assert_eq!(emitted.len(), 1);
        assert_eq!(emitted[0].0, 93);
        assert!(emitted[0].1.detected && !emitted[0].1.near_miss);
        assert!((emitted[0].1.score - 0.93).abs() <= 1e-6);

        // Single near-miss pulse (nm_thr <= 0.85 < det_thr) -> state 3, nm_count=1 -> near miss.
        clap.reset();
        emitted.clear();
        feed(&mut clap, &mut emitted, 0, 1, 0.85, true);
        feed(&mut clap, &mut emitted, 2, 80, 0.0, true);
        assert_eq!(emitted.len(), 1);
        assert!(!emitted[0].1.detected && emitted[0].1.near_miss);
        assert!((emitted[0].1.score - 0.85).abs() <= 1e-6);

        // Single accept-level pulse (0.95) -> accept_count=1 (< min 2), nm_count=0 -> no emit (exact docs/05 §1.5).
        clap.reset();
        emitted.clear();
        feed(&mut clap, &mut emitted, 0, 1, 0.95, true);
        feed(&mut clap, &mut emitted, 2, 80, 0.0, true);
        assert!(emitted.is_empty());

        // Two claps with energy_ok=false -> suppressed.
        clap.reset();
        emitted.clear();
        feed(&mut clap, &mut emitted, 0, 1, 0.95, false);
        feed(&mut clap, &mut emitted, 2, 7, 0.0, false);
        feed(&mut clap, &mut emitted, 8, 9, 0.95, false);
        feed(&mut clap, &mut emitted, 10, 90, 0.0, false);
        assert!(emitted.is_empty());

        // Three claps -> outside handclap (2,2), rejected; accepted by knock (2,5)!
        clap.reset();
        emitted.clear();
        for k in 0..3 {
            let base = k * 10;
            feed(&mut clap, &mut emitted, base, base + 1, 0.96, true);
            feed(&mut clap, &mut emitted, base + 2, base + 9, 0.0, true);
        }
        feed(&mut clap, &mut emitted, 30, 110, 0.0, true);
        assert!(emitted.is_empty(), "3 claps must not emit handclap");

        let mut knock = AedRepeatPatternDetector::knock();
        let mut knock_emitted = Vec::new();
        for f in 0..110i64 {
            let in_pulse = (f % 10) <= 1 && f < 30;
            let s = if in_pulse { 0.97 } else { 0.0 };
            if let Some(ev) = knock.step_smoothed(f, s, true) {
                knock_emitted.push((f, ev));
            }
        }
        assert_eq!(knock_emitted.len(), 1);
        assert!(knock_emitted[0].1.detected);

        // Cooldown gate: second pulse within < 5 frames of end_frame=1 must be ignored.
        clap.reset();
        emitted.clear();
        feed(&mut clap, &mut emitted, 0, 1, 0.95, true);
        feed(&mut clap, &mut emitted, 2, 4, 0.0, true); // finalized at 2 with end_frame=1
        feed(&mut clap, &mut emitted, 5, 5, 0.95, true); // 5 - 1 = 4 < 5 -> ignored!
        feed(&mut clap, &mut emitted, 6, 80, 0.0, true);
        assert!(emitted.is_empty(), "cooled-out second pulse must leave accept_count=1");
    }

    #[test]
    fn aed_pipeline_branch_major_matches_sequential_bit_exact() {
        let ene = build_synthetic_aed_branch_major_ene();
        let mut sess_seq = EneSession::from_bytes(&ene, ScalarRefBackend).unwrap();
        let mut sess_bm = EneSession::from_bytes(&ene, ScalarRefBackend).unwrap();
        assert!(sess_bm.is_branch_major());

        let batch_t = 12usize; // exercises 2 full B=6 branch-major chunks
        let inputs: Vec<f32> = (0..batch_t * AED_NUM_BINS)
            .map(|i| ((i as f32) * 0.17).sin() * 2.5)
            .collect();
        let mut out_seq = vec![0.0_f32; batch_t * AED_NUM_CLASSES];
        let mut out_bm = vec![0.0_f32; batch_t * AED_NUM_CLASSES];

        for t in 0..batch_t {
            sess_seq
                .step(&[&inputs[t * AED_NUM_BINS..(t + 1) * AED_NUM_BINS]])
                .unwrap();
            out_seq[t * AED_NUM_CLASSES..(t + 1) * AED_NUM_CLASSES]
                .copy_from_slice(sess_seq.output(0));
        }
        sess_bm
            .step_batch_branch_major(&inputs, batch_t, &mut out_bm)
            .unwrap();

        for i in 0..out_seq.len() {
            assert_eq!(
                out_bm[i].to_bits(),
                out_seq[i].to_bits(),
                "bit mismatch at elem {i}: bm={} seq={}",
                out_bm[i],
                out_seq[i]
            );
        }

        // Also verify AedPipeline(batch_size=6) matches AedPipeline(batch_size=1) bit-exact.
        let mut p1 = AedPipeline::from_bytes(&ene, ScalarRefBackend, 1).unwrap();
        let mut p6 = AedPipeline::from_bytes(&ene, ScalarRefBackend, 6).unwrap();
        assert!(p6.is_branch_major());
        for t in 0..6 {
            let mut f = [0.0_f32; AED_NUM_BINS];
            f.copy_from_slice(&inputs[t * AED_NUM_BINS..(t + 1) * AED_NUM_BINS]);
            let r1 = p1.push_lfbe20(&f, true).unwrap().unwrap();
            let r6 = p6.push_lfbe20(&f, true).unwrap();
            if t < 5 {
                assert!(r6.is_none());
            } else {
                let r6 = r6.unwrap();
                for c in 0..AED_NUM_CLASSES {
                    assert_eq!(r6.probs[c].to_bits(), r1.probs[c].to_bits());
                }
            }
        }
    }

    #[test]
    fn branch_major_detection_rejects_overlap_uncovered_and_huge_batch() {
        let build_variant = |max_batch_m: u16, overlap_state: bool, aff1_col: u32, sel_idx_1: u32| -> Vec<u8> {
            let mut b = EneBuilder::new();
            b.max_batch_m = max_batch_m;
            b.peak_arena_bytes = 2048;
            b.state_bank_bytes = 2048;
            let defs = [
                (512, 80, [1, 20, 0, 0], TENSOR_FLAG_INPUT, 0),
                (0, 256, [1, 64, 0, 0], TENSOR_FLAG_SCRATCH, 1),
                (640, 64, [1, 16, 0, 0], 0, 2),
                (704, 12, [1, 3, 0, 0], 0, 3), // 3-col cat buffer
                (512, 64, [1, 16, 0, 0], 0, 4),
                (512, 64, [1, 16, 0, 0], 0, 5),
                (0, 48, [1, 12, 0, 0], 0, 6),
                (64, 48, [1, 12, 0, 0], TENSOR_FLAG_OUTPUT, 7),
            ];
            for (off, len, dims, flags, id) in defs {
                b.tensors.push(TensorDesc {
                    arena_offset: off,
                    byte_len: len,
                    dims,
                    dtype: DType::F32 as u8,
                    flags,
                    reserved: 0,
                    id,
                    name_hash: id + 1,
                    reserved2: 0,
                });
            }
            b.io_table.extend_from_slice(&IoEntry { tensor_id: 0, direction: 0, rank: 3, reserved: 0, dims: [1, 1, 20, 0] }.to_le_bytes());
            b.io_table.extend_from_slice(&IoEntry { tensor_id: 7, direction: 1, rank: 3, reserved: 0, dims: [1, 1, 12, 0] }.to_le_bytes());
            for idx in 0..6u32 {
                let pair = if idx % 2 == 0 { idx + 1 } else { idx - 1 };
                let bank_offset = if overlap_state && idx == 4 { 2 * 64 } else { idx * 64 };
                b.state_slots.push(StateSlotDesc {
                    bank_offset,
                    byte_len: 64,
                    init_blob_offset: NO_INIT_BLOB,
                    rows: 1,
                    cols: 16,
                    dtype: DType::F32 as u8,
                    kind: if idx % 2 == 0 { StateSlotKind::LstmH as u8 } else { StateSlotKind::LstmC as u8 },
                    reserved: 0,
                    pair_id: pair,
                    name_hash: idx + 10,
                    reserved2: 0,
                });
            }
            let w0 = vec![1i8; 64 * 20];
            let wr = vec![1i8; 64 * 16];
            let (wx0_w, wx0_m) = append_dnnrt_lstm_weights(&mut b, &w0, 64, 20, None);
            let (wr0_w, wr0_m) = append_dnnrt_lstm_weights(&mut b, &wr, 64, 16, None);
            let aux0 = b.aux_f32_blob.len() as u64;
            b.aux_f32_blob.extend_from_slice(&wr0_w.to_le_bytes());
            b.aux_f32_blob.extend_from_slice(&wr0_m.to_le_bytes());
            b.ops.push(OpDesc {
                opcode: OpCode::LstmStepFused as u8,
                epilogue_flags: EPILOGUE_GATE_GIFO | EPILOGUE_DNNRT_QMAT,
                quant_dtype: DType::I8 as u8,
                src0: 0, dst: 2, state_slot: 0, m: 1, k: 20, n: 64,
                weight_off: wx0_w, meta_off: wx0_m, aux_off: aux0, param0: 16, param1: 1,
                ..OpDesc::default()
            });
            for br in 0..2usize {
                let (wx_w, wx_m) = append_dnnrt_lstm_weights(&mut b, &wr, 64, 16, None);
                let (wr_w, wr_m) = append_dnnrt_lstm_weights(&mut b, &wr, 64, 16, None);
                let aux = b.aux_f32_blob.len() as u64;
                b.aux_f32_blob.extend_from_slice(&wr_w.to_le_bytes());
                b.aux_f32_blob.extend_from_slice(&wr_m.to_le_bytes());
                b.ops.push(OpDesc {
                    opcode: OpCode::LstmStepFused as u8,
                    epilogue_flags: EPILOGUE_GATE_GIFO | EPILOGUE_DNNRT_QMAT,
                    quant_dtype: DType::I8 as u8,
                    src0: 2, dst: (4 + br) as u16, state_slot: (2 + 2 * br) as u16,
                    m: 1, k: 16, n: 64, weight_off: wx_w, meta_off: wx_m, aux_off: aux, param0: 16, param1: 1,
                    ..OpDesc::default()
                });
                let aff_off = b.aux_f32_blob.len() as u64;
                b.aux_f32_blob.extend_from_slice(&vec![0u8; 17 * 4]);
                b.ops.push(OpDesc {
                    opcode: OpCode::AffineF32 as u8,
                    quant_dtype: DType::F32 as u8,
                    src0: (4 + br) as u16, dst: 3, state_slot: NO_STATE,
                    m: 1, k: 16, n: 1, aux_off: aff_off, param0: if br == 0 { 0 } else { aff1_col },
                    ..OpDesc::default()
                });
            }
            let sel_off = b.aux_f32_blob.len() as u64;
            for c in 0..12u32 {
                b.aux_f32_blob.extend_from_slice(&(if c % 2 == 0 { 0 } else { sel_idx_1 }).to_le_bytes());
            }
            b.ops.push(OpDesc {
                opcode: OpCode::SelectorAlias as u8,
                quant_dtype: DType::F32 as u8,
                src0: 3, dst: 6, state_slot: NO_STATE, m: 1, k: 3, n: 12, aux_off: sel_off,
                ..OpDesc::default()
            });
            b.ops.push(OpDesc {
                opcode: OpCode::ElementwiseAct as u8,
                quant_dtype: DType::F32 as u8,
                src0: 6, dst: 7, state_slot: NO_STATE, m: 1, k: 12, n: 12,
                param0: ActKind::Sigmoid as u32, aux_off: NO_OFFSET,
                ..OpDesc::default()
            });
            b.build().expect("build variant")
        };

        assert!(EneSession::new(build_variant(6, false, 1, 1), ScalarRefBackend).unwrap().is_branch_major());
        assert!(!EneSession::new(build_variant(65, false, 1, 1), ScalarRefBackend).unwrap().is_branch_major());
        assert!(!EneSession::new(build_variant(6, true, 1, 1), ScalarRefBackend).unwrap().is_branch_major());
        assert!(!EneSession::new(build_variant(6, false, 0, 0), ScalarRefBackend).unwrap().is_branch_major());
        assert!(!EneSession::new(build_variant(6, false, 1, 2), ScalarRefBackend).unwrap().is_branch_major());
    }
}
