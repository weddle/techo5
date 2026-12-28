//! Odyssey multi-wake-word streaming pipeline and exact Pryon post-processor (`docs/01` §4).

use std::collections::VecDeque;

use ene_frontend::{
    SharedAudioFrontEnd, AED_NUM_BINS, FRAME_LEN, FRAME_SHIFT, ODYSSEY_NUM_BINS,
};
use ene_kernels::EneBackend;

use crate::meta::JsonValue;
use crate::session::{EneSession, RuntimeError};

/// Number of 10 ms LFBE frames accumulated per Odyssey encoder step (`80 ms`).
pub const ODYSSEY_FRAMES_PER_STEP: usize = 8;
/// Dimension of the Odyssey shared encoder embedding vector.
pub const ODYSSEY_EMB_DIM: usize = 100;
/// Dimension of `msww/posteriors` output head.
pub const ODYSSEY_MSWW_CLASSES: usize = 15;

/// `PROMPT` mode DVAD accept threshold (`ntt_prompt/dvad.cfg.json`, `docs/05` §3.4).
pub const DVAD_ACCEPT_THRESHOLD_PROMPT: f32 = 0.38;
/// `CONVERSATION` / `VISUAL_ATTENTION` `DVAD_PB` accept threshold (`docs/05` §3.4).
pub const DVAD_ACCEPT_THRESHOLD_PB: f32 = 0.67;
/// `DVAD_PB_SCD_TTS` playback accept threshold (`docs/05` §3.4).
pub const DVAD_ACCEPT_THRESHOLD_PB_SCD_TTS: f32 = 0.53;
/// `DVAD_SOS` speech threshold (`ntt_conv/dvad_sos.cfg.json`, `docs/05` §3.4).
pub const DVAD_SOS_THRESHOLD: f32 = 0.38;
/// Maximum retained DVAD span history in ms (`160` frames @ 10 ms, `docs/05` §3.3).
pub const DVAD_MAX_HISTORY_MSEC: i64 = 1600;
/// DVAD alignment window length in 10 ms frames (`ntt.cfg.json`, `docs/05` §3.1).
pub const DVAD_WINDOW_FRAMES: u32 = 100;

/// Dimension of `sid/embeddings` output vector (`r2_sid.streaming.fixed.int8.onnx`).
pub const SID_DIM: usize = 64;
/// Rescaled cosine similarity threshold for `NO_TTS` (`raw = 0.50`, `docs/05` §4.4).
pub const SID_NO_TTS_THRESHOLD: f32 = 0.75;
/// Rescaled cosine similarity threshold for `SCD` (`raw = 0.268`, `docs/05` §4.4).
pub const SID_SCD_THRESHOLD: f32 = 0.634;
/// Frame embedding history ring buffer capacity (`scd_processor.cfg.json`, `docs/05` §4.1).
pub const SID_RING_CAPACITY: usize = 100;
/// Maximum live WW profiles in `ScdProcessor` (`docs/05` §4.1).
pub const SID_MAX_PROFILES: usize = 3;
/// Maximum WW profile age in ms (`120 s` = `12_000` frames @ 10 ms, `docs/05` §4.1).
pub const SID_PROFILE_MAX_AGE_MSEC: i64 = 120_000;
/// Single-frame WW extraction offset from `ww_start_frame` in ms (`70` frames @ 10 ms).
pub const SID_SOS_OFFSET_MSEC: i64 = 700;

/// Decoded keyword or start-of-speech alignment on the 10 ms upsampled frame grid (`docs/05` §2.2).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct KeywordAlignment {
    pub start_frame: i64,
    pub end_frame: i64,
    pub start_sample: u64,
    pub end_sample: u64,
    /// `0` = valid, `1` = out-of-range/clamped, `2` = capped by 500 ms client preroll.
    pub status: u32,
}

/// Exact `libpryon.so` `PredictedIndexCalculator` (`0x00c8bc60..0x00c8c0ac`, `docs/05` §2.2).
#[derive(Clone, Copy, Debug)]
pub struct PredictedIndexCalculator {
    pub window_frames: u32,
    pub frame_shift_msec: u32,
    pub sample_rate: u32,
    pub client_preroll_enabled: bool,
}

impl Default for PredictedIndexCalculator {
    fn default() -> Self {
        Self::odyssey_default()
    }
}

impl PredictedIndexCalculator {
    /// Stock Odyssey alignment calculator (`W = 100`, `10 ms` shift, `16 kHz`, preroll cap enabled).
    pub const fn odyssey_default() -> Self {
        Self {
            window_frames: 100,
            frame_shift_msec: 10,
            sample_rate: 16_000,
            client_preroll_enabled: true,
        }
    }

    /// Maximum keyword length in frames (`ceilf(2.0 * W * 0.25) + W = 150` for `W = 100`).
    #[inline]
    pub fn max_keyword_length_frames(&self) -> u32 {
        (2.0_f32 * self.window_frames as f32 * 0.25_f32).ceil() as u32 + self.window_frames
    }

    /// Upper start bound (`min(1.0, 500.0 / (W * frame_shift_msec))` when preroll is enabled).
    #[inline]
    pub fn max_start(&self) -> f32 {
        if self.client_preroll_enabled {
            let denom = (self.window_frames as f32) * (self.frame_shift_msec as f32);
            if denom > 0.0 {
                (500.0_f32 / denom).min(1.0_f32)
            } else {
                1.0_f32
            }
        } else {
            1.0_f32
        }
    }

    #[inline]
    pub fn samples_per_frame(&self) -> u64 {
        ((self.sample_rate / 1000) as u64).saturating_mul(self.frame_shift_msec as u64)
    }

    /// Decodes raw linear `mww/start_end` (`[start, end]`) or `dvad/sos` (`[sos, 1.0]`) logits
    /// on the `10 ms` upsampled grid (`current_frame`).
    pub fn calculate(
        &self,
        current_frame: i64,
        raw_start: f32,
        raw_end: f32,
    ) -> KeywordAlignment {
        let mut status = 0_u32;
        let w_f32 = self.window_frames as f32;
        let max_start = self.max_start();

        let start_norm = if (-0.25_f32..=max_start).contains(&raw_start) {
            raw_start
        } else {
            status = if raw_start > max_start && raw_start <= 1.0_f32 {
                2
            } else {
                1
            };
            if raw_start.is_nan() {
                -0.25_f32
            } else {
                raw_start.clamp(-0.25_f32, max_start)
            }
        };

        let end_norm = if raw_end >= 0.0_f32 && raw_end > start_norm && raw_end <= 1.25_f32 {
            raw_end
        } else {
            status = 1;
            let clamped = if raw_end.is_nan() {
                0.0_f32
            } else {
                raw_end.clamp(0.0_f32, 1.25_f32)
            };
            clamped.max(start_norm)
        };

        // Matches ARM vnmls.f32 (W * norm - W) + trunc-toward-zero to i64 (`0x00b73148`).
        let start_off = (w_f32 * start_norm - w_f32) as i64;
        let start_frame = current_frame
            .checked_add(start_off)
            .and_then(|v| v.checked_add(1))
            .filter(|&v| v > 0)
            .unwrap_or_else(|| {
                status = 1;
                1
            });

        let end_off = (w_f32 * end_norm - w_f32) as i64;
        let mut end_frame = current_frame.saturating_add(end_off);
        if end_frame < 0 || end_frame <= start_frame {
            status = 1;
            end_frame = start_frame.saturating_add(1);
        }

        let spf = self.samples_per_frame();
        let start_sample = (start_frame.max(0) as u64).saturating_mul(spf);
        let end_sample = (end_frame.max(0) as u64).saturating_mul(spf);
        KeywordAlignment {
            start_frame,
            end_frame,
            start_sample,
            end_sample,
            status,
        }
    }
}

/// Configuration for [`DvadTracker`] (`AcceptSpanTracker` + `dvad/sos`, `docs/05` §3.3).
#[derive(Clone, Copy, Debug)]
pub struct DvadConfig {
    pub accept_threshold: f32,
    pub unaccept_threshold: f32,
    pub sos_threshold: f32,
    pub unaccept_timeout_msec: i64,
    pub max_history_msec: i64,
    pub window_frames: u32,
    pub frame_shift_msec: u32,
    pub sample_rate: u32,
    pub client_preroll_enabled: bool,
}

impl Default for DvadConfig {
    fn default() -> Self {
        Self {
            accept_threshold: DVAD_ACCEPT_THRESHOLD_PB,
            unaccept_threshold: DVAD_ACCEPT_THRESHOLD_PB,
            sos_threshold: DVAD_SOS_THRESHOLD,
            unaccept_timeout_msec: 0,
            max_history_msec: DVAD_MAX_HISTORY_MSEC,
            window_frames: DVAD_WINDOW_FRAMES,
            frame_shift_msec: 10,
            sample_rate: 16_000,
            client_preroll_enabled: true,
        }
    }
}

/// Completed speech span stored in [`DvadTracker`]'s history deque.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct DvadSpan {
    pub start_frame: i64,
    pub end_frame: i64,
    pub peak_score: f32,
}

/// Snapshot of DVAD state produced on one step (`docs/05` §3).
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct DvadState {
    pub frame_idx: i64,
    pub speech_prob: f32,
    pub sos_raw: f32,
    pub sos_frame: i64,
    pub sos_offset_frames: i64,
    pub sos_active: bool,
    pub in_span: bool,
    pub in_grace: bool,
    pub span_start: i64,
    pub span_end: i64,
    pub peak_score: f32,
    pub span_closed: bool,
}

/// Exact `libpryon.so` `AcceptSpanTracker` + `dvad/sos` decoder (`0x00b76b1c..0x00b79e3a`).
#[derive(Clone, Debug)]
pub struct DvadTracker {
    config: DvadConfig,
    sos_calc: PredictedIndexCalculator,
    in_span: bool,
    in_grace: bool,
    span_start: i64,
    span_end: i64,
    unaccept_start: i64,
    peak_score: f32,
    history: VecDeque<DvadSpan>,
}

impl Default for DvadTracker {
    fn default() -> Self {
        Self::new(DvadConfig::default())
    }
}

impl DvadTracker {
    /// Creates a new `DvadTracker`. Asserts `unaccept_threshold <= accept_threshold` matching
    /// `libpryon.so` (`0x00b7a2ca`).
    pub fn new(config: DvadConfig) -> Self {
        assert!(
            config.unaccept_threshold <= config.accept_threshold,
            "dvad unaccept_threshold must be <= accept_threshold"
        );
        let sos_calc = PredictedIndexCalculator {
            window_frames: config.window_frames,
            frame_shift_msec: config.frame_shift_msec,
            sample_rate: config.sample_rate,
            client_preroll_enabled: config.client_preroll_enabled,
        };
        Self {
            config,
            sos_calc,
            in_span: false,
            in_grace: false,
            span_start: 0,
            span_end: 0,
            unaccept_start: 0,
            peak_score: 0.0,
            history: VecDeque::new(),
        }
    }

    #[inline]
    pub fn config(&self) -> DvadConfig {
        self.config
    }

    #[inline]
    pub fn history(&self) -> &VecDeque<DvadSpan> {
        &self.history
    }

    pub fn reset(&mut self) {
        self.in_span = false;
        self.in_grace = false;
        self.span_start = 0;
        self.span_end = 0;
        self.unaccept_start = 0;
        self.peak_score = 0.0;
        self.history.clear();
    }

    /// Advances DVAD span tracking and `dvad/sos` decoding on the `10 ms` upsampled grid.
    pub fn step(&mut self, frame_idx: i64, speech_prob: f32, raw_sos: f32) -> DvadState {
        let shift = (self.config.frame_shift_msec as i64).max(1);
        let unaccept_timeout_frames = self.config.unaccept_timeout_msec.max(0) / shift;
        let max_history_frames = self.config.max_history_msec.max(0) / shift;
        let prob = if speech_prob.is_finite() {
            speech_prob
        } else {
            f32::NEG_INFINITY
        };
        let mut span_closed = false;

        if !self.in_span {
            if prob >= self.config.accept_threshold {
                self.in_span = true;
                self.in_grace = false;
                self.span_start = frame_idx;
                self.span_end = frame_idx;
                self.peak_score = prob;
            }
        } else if unaccept_timeout_frames == 0 {
            if prob >= self.config.unaccept_threshold {
                if frame_idx >= self.span_end {
                    self.span_end = frame_idx;
                    if prob > self.peak_score {
                        self.peak_score = prob;
                    }
                }
            } else {
                self.history.push_back(DvadSpan {
                    start_frame: self.span_start,
                    end_frame: self.span_end,
                    peak_score: self.peak_score,
                });
                self.in_span = false;
                self.in_grace = false;
                span_closed = true;
            }
        } else if self.in_grace {
            if frame_idx.saturating_sub(self.unaccept_start) >= unaccept_timeout_frames {
                self.history.push_back(DvadSpan {
                    start_frame: self.span_start,
                    end_frame: self.span_end,
                    peak_score: self.peak_score,
                });
                self.in_span = false;
                self.in_grace = false;
                span_closed = true;
            } else if prob >= self.config.unaccept_threshold {
                self.in_grace = false;
                if frame_idx >= self.span_end {
                    self.span_end = frame_idx;
                    if prob > self.peak_score {
                        self.peak_score = prob;
                    }
                }
            }
        } else {
            if prob < self.config.unaccept_threshold {
                self.in_grace = true;
                self.unaccept_start = frame_idx;
            }
            if frame_idx >= self.span_end {
                self.span_end = frame_idx;
                if prob > self.peak_score {
                    self.peak_score = prob;
                }
            }
        }

        while let Some(front) = self.history.front() {
            if front.end_frame.saturating_add(max_history_frames) < frame_idx {
                self.history.pop_front();
            } else {
                break;
            }
        }

        let pred = self.sos_calc.calculate(frame_idx, raw_sos, 1.0_f32);
        let sos_offset_frames = if pred.start_frame < frame_idx {
            frame_idx.saturating_sub(pred.start_frame)
        } else {
            0
        };

        DvadState {
            frame_idx,
            speech_prob,
            sos_raw: raw_sos,
            sos_frame: pred.start_frame,
            sos_offset_frames,
            sos_active: prob >= self.config.sos_threshold,
            in_span: self.in_span,
            in_grace: self.in_grace,
            span_start: self.span_start,
            span_end: self.span_end,
            peak_score: self.peak_score,
            span_closed,
        }
    }
}

/// Exact `libpryon.so` `l2_normalize` (`0x01861d68..0x01861db2`): accumulates sum-of-squares and
/// divides in `f64`, leaving zero/non-finite/empty vectors unchanged.
pub fn l2_normalize_f64(v: &mut [f32]) {
    if v.is_empty() {
        return;
    }
    let mut sum_sq = 0.0_f64;
    for &x in v.iter() {
        let xd = x as f64;
        sum_sq += xd * xd;
    }
    if !sum_sq.is_finite() || sum_sq <= 0.0 {
        return;
    }
    let norm = sum_sq.sqrt();
    for x in v.iter_mut() {
        *x = ((*x as f64) / norm) as f32;
    }
}

/// Exact `libpryon.so` rescaled cosine similarity (`0x01861db4..0x01861e1c`): expects unit-length
/// inputs, computes `f32` dot product, and maps `[-1, 1]` -> `[0, 1]` via `(1.0 + dot) * 0.5`.
#[inline]
pub fn cosine_similarity_rescaled(query_unit: &[f32], profile_unit: &[f32]) -> f32 {
    assert_eq!(query_unit.len(), profile_unit.len());
    let mut dot = 0.0_f32;
    for (&a, &b) in query_unit.iter().zip(profile_unit.iter()) {
        dot += a * b;
    }
    1.0_f32 + (-0.5_f32) * (1.0_f32 - dot)
}

/// Applies `sid_scaling_factor` after [`cosine_similarity_rescaled`] (`0x00b8ed36`).
#[inline]
pub fn cosine_similarity_rescaled_scaled(
    query_unit: &[f32],
    profile_unit: &[f32],
    scaling_factor: f32,
) -> f32 {
    cosine_similarity_rescaled(query_unit, profile_unit) * scaling_factor
}

/// Stored unit-normalized 64-d speaker profile in [`SidMatcher`].
#[derive(Clone, Copy, Debug)]
pub struct SidProfile {
    pub id: u64,
    pub enrolled_frame: i64,
    pub embedding: [f32; SID_DIM],
}

/// Match score against one live profile in [`SidMatcher`].
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct SidMatch {
    pub profile_id: u64,
    pub enrolled_frame: i64,
    pub score: f32,
    pub is_match: bool,
}

/// Exact `libpryon.so` `ScdProcessor` (`0x00b8c9d0..0x00b8d5f6`, `docs/05` §4.3):
/// 100-frame embedding ring buffer, single-frame extraction at `ww_start_frame + 70` (700 ms),
/// up to 3 live profiles with `120 s` expiry, `f64` L2 norm, and rescaled cosine scoring.
#[derive(Clone, Debug)]
pub struct SidMatcher {
    ring_capacity: usize,
    max_profiles: usize,
    max_age_frames: i64,
    sos_offset_frames: i64,
    scaling_factor: f32,
    ring: VecDeque<(i64, [f32; SID_DIM])>,
    profiles: VecDeque<SidProfile>,
    next_profile_id: u64,
}

impl Default for SidMatcher {
    fn default() -> Self {
        Self::new()
    }
}

impl SidMatcher {
    /// Stock `ScdProcessor` WW profile settings (`ring=100`, `max_profiles=3`, `120 s` age, `700 ms` offset).
    pub fn new() -> Self {
        Self::with_config(
            SID_RING_CAPACITY,
            SID_MAX_PROFILES,
            SID_PROFILE_MAX_AGE_MSEC,
            SID_SOS_OFFSET_MSEC,
            10,
            1.0,
        )
    }

    pub fn with_config(
        ring_capacity: usize,
        max_profiles: usize,
        max_age_msec: i64,
        sos_offset_msec: i64,
        frame_shift_msec: i64,
        scaling_factor: f32,
    ) -> Self {
        let shift = frame_shift_msec.max(1);
        Self {
            ring_capacity: ring_capacity.max(1),
            max_profiles,
            max_age_frames: max_age_msec.max(0) / shift,
            sos_offset_frames: sos_offset_msec / shift,
            scaling_factor,
            ring: VecDeque::with_capacity(ring_capacity.max(1)),
            profiles: VecDeque::with_capacity(max_profiles),
            next_profile_id: 1,
        }
    }

    pub fn reset(&mut self) {
        self.ring.clear();
        self.profiles.clear();
        self.next_profile_id = 1;
    }

    #[inline]
    pub fn ring_len(&self) -> usize {
        self.ring.len()
    }

    #[inline]
    pub fn profiles(&self) -> &VecDeque<SidProfile> {
        &self.profiles
    }

    /// Pushes one raw unnormalized 64-d embedding at `frame_idx` (10 ms grid) into the 100-frame ring.
    pub fn push_embedding(&mut self, frame_idx: i64, emb: &[f32]) {
        if emb.len() != SID_DIM {
            return;
        }
        let mut arr = [0.0_f32; SID_DIM];
        arr.copy_from_slice(emb);
        if self.ring.len() == self.ring_capacity {
            self.ring.pop_front();
        }
        self.ring.push_back((frame_idx, arr));
    }

    /// Extracts and `f64`-L2-normalizes the single frame embedding at `ww_start_frame + 70` (700 ms).
    /// Does NOT mean-pool across the wake-word window (`docs/05` §4.3).
    pub fn extract_ww_profile(&self, ww_start_frame: i64) -> Option<(i64, [f32; SID_DIM])> {
        let target = ww_start_frame.saturating_add(self.sos_offset_frames);
        let idx = self.ring.partition_point(|&(f, _)| f < target);
        self.ring.get(idx).map(|&(f, mut emb)| {
            l2_normalize_f64(&mut emb);
            (f, emb)
        })
    }

    /// Enrolls a WW profile from the ring buffer at `ww_start_frame + 700 ms` (single frame).
    pub fn enroll_profile(&mut self, ww_start_frame: i64) -> Option<u64> {
        let (frame_idx, emb) = self.extract_ww_profile(ww_start_frame)?;
        self.insert_normalized_profile(frame_idx, emb)
    }

    /// Directly normalizes (`f64`) and enrolls a 64-d raw embedding at `frame_idx`.
    pub fn enroll_embedding(&mut self, frame_idx: i64, raw_emb: &[f32]) -> Option<u64> {
        if raw_emb.len() != SID_DIM {
            return None;
        }
        let mut emb = [0.0_f32; SID_DIM];
        emb.copy_from_slice(raw_emb);
        l2_normalize_f64(&mut emb);
        self.insert_normalized_profile(frame_idx, emb)
    }

    fn insert_normalized_profile(
        &mut self,
        frame_idx: i64,
        embedding: [f32; SID_DIM],
    ) -> Option<u64> {
        if self.max_profiles == 0 {
            return None;
        }
        self.prune_expired(frame_idx);
        let id = self.next_profile_id;
        self.next_profile_id = self.next_profile_id.saturating_add(1);
        if self.profiles.len() == self.max_profiles {
            self.profiles.pop_front();
        }
        self.profiles.push_back(SidProfile {
            id,
            enrolled_frame: frame_idx,
            embedding,
        });
        Some(id)
    }

    /// Drops profiles older than `max_age_msec` (`120 s` = `12_000` frames @ 10 ms).
    pub fn prune_expired(&mut self, current_frame: i64) {
        self.profiles
            .retain(|p| current_frame.saturating_sub(p.enrolled_frame) <= self.max_age_frames);
    }

    /// Scores `query_emb` (normalized in `f64`) against every live profile using rescaled
    /// cosine similarity (`(1.0 + dot) * 0.5 * scaling_factor`) and compares against `threshold`.
    pub fn match_profiles(
        &mut self,
        current_frame: i64,
        query_emb: &[f32],
        threshold: f32,
    ) -> Vec<SidMatch> {
        self.prune_expired(current_frame);
        if query_emb.len() != SID_DIM || self.profiles.is_empty() {
            return Vec::new();
        }
        let mut q_unit = [0.0_f32; SID_DIM];
        q_unit.copy_from_slice(query_emb);
        l2_normalize_f64(&mut q_unit);
        self.profiles
            .iter()
            .map(|p| {
                let score =
                    cosine_similarity_rescaled_scaled(&q_unit, &p.embedding, self.scaling_factor);
                SidMatch {
                    profile_id: p.id,
                    enrolled_frame: p.enrolled_frame,
                    score,
                    is_match: score >= threshold,
                }
            })
            .collect()
    }
}

/// `pryon::ExponentialDecaySmoother` (`libpryon.so 0x00c4df40`).
#[derive(Clone, Debug)]
pub struct ExponentialDecaySmoother {
    decay: f32,
    state: f32,
    initialized: bool,
}

impl ExponentialDecaySmoother {
    pub const fn new(decay: f32) -> Self {
        Self {
            decay,
            state: 0.0,
            initialized: false,
        }
    }

    #[inline]
    pub fn decay(&self) -> f32 {
        self.decay
    }

    #[inline]
    pub fn reset(&mut self) {
        self.state = 0.0;
        self.initialized = false;
    }

    #[inline]
    pub fn update(&mut self, p: f32) -> f32 {
        if self.decay == 0.0 {
            self.state = p;
            self.initialized = true;
            return p;
        }
        let prev = if self.initialized { self.state } else { 0.0 };
        let s = self.decay * prev + (1.0_f32 - self.decay) * p;
        self.state = s;
        self.initialized = true;
        s
    }

    #[inline]
    pub fn value(&self) -> f32 {
        self.state
    }
}

/// Sliding max-history buffer matching `word-score-history-size` in Pryon spotter configs.
#[derive(Clone, Debug)]
struct ScoreHistory {
    buf: Vec<f32>,
    head: usize,
    filled: usize,
}

impl ScoreHistory {
    fn new(size: usize) -> Self {
        Self {
            buf: vec![0.0_f32; size.max(1)],
            head: 0,
            filled: 0,
        }
    }

    fn reset(&mut self) {
        self.buf.fill(0.0);
        self.head = 0;
        self.filled = 0;
    }

    fn push_and_max(&mut self, val: f32) -> f32 {
        if self.buf.len() == 1 {
            self.buf[0] = val;
            self.filled = 1;
            return val;
        }
        self.buf[self.head] = val;
        self.head = (self.head + 1) % self.buf.len();
        if self.filled < self.buf.len() {
            self.filled += 1;
        }
        let mut m = f32::NEG_INFINITY;
        for &v in &self.buf[..self.filled] {
            if v > m {
                m = v;
            }
        }
        m
    }
}

/// `pryon::WeightedGeometricAverageAggregator` (`libpryon.so 0x00c4654c`).
#[derive(Clone, Debug)]
pub struct WeightedGeometricAverageAggregator {
    weights: Vec<f32>,
    inv_weight_sum: f32,
}

impl WeightedGeometricAverageAggregator {
    pub fn new(weights: Vec<f32>) -> Self {
        let sum: f32 = weights.iter().copied().sum();
        let inv_weight_sum = if sum > 0.0 { 1.0_f32 / sum } else { 0.0 };
        Self {
            weights,
            inv_weight_sum,
        }
    }

    #[inline]
    pub fn score(&self, probs: &[f32]) -> f32 {
        if probs.is_empty() || self.inv_weight_sum == 0.0 {
            return 0.0;
        }
        let mut prod = 1.0_f32;
        for (&p, &w) in probs.iter().zip(self.weights.iter()) {
            prod *= p.max(0.0).powf(w);
        }
        prod.powf(self.inv_weight_sum)
    }
}

/// Runtime client-state flags affecting spotter accept thresholds (`*_spotter.cfg.json`).
#[derive(Clone, Copy, Debug, Default)]
pub struct SpotterClientState {
    pub alarm_active: bool,
    pub audio_player_active: bool,
    pub audio_playback: bool,
}

/// Wake-word state machine state matching `BDPGeneratedFiles/op.cfg.json`.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum WakeMachineState {
    Sleep,
    Awake,
}

/// Word component configuration inside a spotter.
#[derive(Clone, Debug)]
pub struct SpotterComponentConfig {
    pub scorer_index: usize,
    pub decay: f32,
    pub history_size: usize,
    pub weight: f32,
}

/// Configuration for one Odyssey wake-word / command spotter (`docs/01` §4.1).
#[derive(Clone, Debug)]
pub struct SpotterConfig {
    pub name: String,
    pub components: Vec<SpotterComponentConfig>,
    pub accept_threshold: f32,
    pub notify_threshold: f32,
    pub alarm_accept_threshold: Option<f32>,
    pub media_accept_threshold: Option<f32>,
    pub lockout_frames: usize,
    pub is_stop_command: bool,
}

impl SpotterConfig {
    /// Returns the 5 stock Odyssey spotter configs matching `*_spotter.cfg.json`.
    pub fn default_odyssey_five() -> Vec<Self> {
        vec![
            Self {
                name: "AMAZON".to_string(),
                components: vec![SpotterComponentConfig {
                    scorer_index: 5,
                    decay: 0.6,
                    history_size: 1,
                    weight: 1.0,
                }],
                accept_threshold: 0.576,
                notify_threshold: 0.203,
                alarm_accept_threshold: Some(0.375),
                media_accept_threshold: Some(0.576),
                lockout_frames: 100,
                is_stop_command: false,
            },
            Self {
                name: "COMPUTER".to_string(),
                components: vec![SpotterComponentConfig {
                    scorer_index: 7,
                    decay: 0.6,
                    history_size: 1,
                    weight: 1.0,
                }],
                accept_threshold: 0.523,
                notify_threshold: 0.120,
                alarm_accept_threshold: Some(0.321),
                media_accept_threshold: Some(0.470),
                lockout_frames: 100,
                is_stop_command: false,
            },
            Self {
                name: "ZIGGY".to_string(),
                components: vec![SpotterComponentConfig {
                    scorer_index: 14,
                    decay: 0.0,
                    history_size: 1,
                    weight: 1.0,
                }],
                accept_threshold: 0.845,
                notify_threshold: 0.100,
                alarm_accept_threshold: Some(0.845),
                media_accept_threshold: Some(0.845),
                lockout_frames: 100,
                is_stop_command: false,
            },
            Self {
                name: "HEY_DISNEY".to_string(),
                components: vec![
                    SpotterComponentConfig {
                        scorer_index: 3,
                        decay: 0.6,
                        history_size: 100,
                        weight: 1.0,
                    },
                    SpotterComponentConfig {
                        scorer_index: 11,
                        decay: 0.6,
                        history_size: 1,
                        weight: 1.0,
                    },
                ],
                accept_threshold: 0.350,
                notify_threshold: 0.100,
                alarm_accept_threshold: Some(0.350),
                media_accept_threshold: Some(0.350),
                lockout_frames: 100,
                is_stop_command: false,
            },
            Self {
                name: "STOP".to_string(),
                components: vec![SpotterComponentConfig {
                    scorer_index: 2,
                    decay: 0.3,
                    history_size: 1,
                    weight: 1.0,
                }],
                accept_threshold: 0.573,
                notify_threshold: 0.573,
                alarm_accept_threshold: None,
                media_accept_threshold: None,
                lockout_frames: 100,
                is_stop_command: true,
            },
        ]
    }

    /// Loads spotter configs from an `odyssey_msww.ene` `MetadataJson` `spotter_bundle`,
    /// falling back to [`Self::default_odyssey_five`] if absent.
    pub fn from_msww_metadata(meta: Option<&JsonValue>) -> Vec<Self> {
        let Some(spotters_obj) = meta
            .and_then(|m| m.get("spotter_bundle"))
            .and_then(|sb| sb.get("spotters"))
            .and_then(JsonValue::as_object)
        else {
            return Self::default_odyssey_five();
        };

        let defaults = Self::default_odyssey_five();
        let mut out = Vec::new();
        for def in &defaults {
            let Some(cfg) = spotters_obj.get(&def.name) else {
                out.push(def.clone());
                continue;
            };
            let spotter = cfg.get("spotter");
            let thresh = spotter.and_then(|s| s.get("classification-thresholds"));
            let accept_threshold = thresh
                .and_then(|t| t.get("accept-threshold"))
                .and_then(JsonValue::as_f64)
                .map_or(def.accept_threshold, |v| v as f32);
            let notify_threshold = thresh
                .and_then(|t| t.get("notify-threshold"))
                .and_then(JsonValue::as_f64)
                .map_or(accept_threshold, |v| v as f32);
            let lockout_frames = spotter
                .and_then(|s| s.get("lock-period"))
                .and_then(JsonValue::as_usize)
                .unwrap_or(def.lockout_frames);

            let mut alarm_accept = def.alarm_accept_threshold;
            let mut media_accept = def.media_accept_threshold;
            if let Some(overrides) = thresh
                .and_then(|t| t.get("overrides"))
                .and_then(JsonValue::as_array)
            {
                for ov in overrides {
                    let ov_accept = ov
                        .get("accept-threshold")
                        .and_then(JsonValue::as_f64)
                        .map(|v| v as f32);
                    if let (Some(val), Some(props)) =
                        (ov_accept, ov.get("clientProperties").and_then(JsonValue::as_array))
                    {
                        for prop in props {
                            match prop.get("name").and_then(JsonValue::as_str) {
                                Some("AlarmState") => alarm_accept = Some(val),
                                Some("AudioPlayerState" | "audio_playback") => {
                                    media_accept = Some(val)
                                }
                                _ => {}
                            }
                        }
                    }
                }
            }

            let mut components = def.components.clone();
            if let Some(wc_arr) = spotter
                .and_then(|s| s.get("word-component-array"))
                .and_then(JsonValue::as_array)
            {
                let smoothers = spotter
                    .and_then(|s| s.get("posterior-smoothers"))
                    .and_then(JsonValue::as_array);
                let top_decay = cfg
                    .get("classifier")
                    .and_then(|c| c.get("decay-rate"))
                    .and_then(JsonValue::as_f64)
                    .map(|v| v as f32);
                let top_weights = cfg
                    .get("classifier")
                    .and_then(|c| c.get("weights"))
                    .and_then(JsonValue::as_array);

                let mut parsed = Vec::with_capacity(wc_arr.len());
                for (i, wc) in wc_arr.iter().enumerate() {
                    let idx = wc
                        .get("scorer-index")
                        .and_then(JsonValue::as_usize)
                        .unwrap_or(0);
                    let hist = wc
                        .get("word-score-history-size")
                        .and_then(JsonValue::as_usize)
                        .unwrap_or(1);
                    let decay = smoothers
                        .and_then(|s| s.get(i))
                        .and_then(|s| s.get("decay-rate"))
                        .and_then(JsonValue::as_f64)
                        .map(|v| v as f32)
                        .or(top_decay)
                        .unwrap_or(0.0);
                    let weight = top_weights
                        .and_then(|w| w.get(i))
                        .and_then(JsonValue::as_f64)
                        .map_or(1.0_f32, |v| v as f32);
                    parsed.push(SpotterComponentConfig {
                        scorer_index: idx,
                        decay,
                        history_size: hist,
                        weight,
                    });
                }
                if !parsed.is_empty() {
                    components = parsed;
                }
            }

            out.push(SpotterConfig {
                name: def.name.clone(),
                components,
                accept_threshold,
                notify_threshold,
                alarm_accept_threshold: alarm_accept,
                media_accept_threshold: media_accept,
                lockout_frames,
                is_stop_command: def.is_stop_command,
            });
        }
        out
    }

    pub fn effective_accept_threshold(&self, client: SpotterClientState) -> f32 {
        let media_active = client.audio_player_active || client.audio_playback;
        match (
            client.alarm_active.then_some(self.alarm_accept_threshold).flatten(),
            media_active.then_some(self.media_accept_threshold).flatten(),
        ) {
            (Some(a), Some(m)) => a.min(m),
            (Some(a), None) => a,
            (None, Some(m)) => m,
            (None, None) => self.accept_threshold,
        }
    }
}

/// Detection emitted by a single spotter on one 80 ms Odyssey step.
#[derive(Clone, Debug)]
pub struct SpotterScore {
    pub name: String,
    pub raw_score: f32,
    pub smoothed_score: f32,
    pub threshold: f32,
    pub notified: bool,
    pub accepted: bool,
    pub locked_out: bool,
    pub alignment: Option<KeywordAlignment>,
}

/// Output of one 80 ms Odyssey pipeline step.
#[derive(Clone, Debug)]
pub struct OdysseyStepOutput {
    pub step_index: u64,
    pub embedding: [f32; ODYSSEY_EMB_DIM],
    pub posteriors: [f32; ODYSSEY_MSWW_CLASSES],
    pub start_end: [f32; 2],
    pub dvad_scores: Option<Vec<f32>>,
    pub dvad_state: Option<DvadState>,
    pub sid_embedding: Option<Vec<f32>>,
    pub spotter_scores: Vec<SpotterScore>,
    pub detections: Vec<String>,
    pub machine_state: WakeMachineState,
}

#[derive(Clone, Debug)]
struct SpotterState {
    config: SpotterConfig,
    smoothers: Vec<ExponentialDecaySmoother>,
    histories: Vec<ScoreHistory>,
    aggregator: WeightedGeometricAverageAggregator,
    lockout_remaining: usize,
    cooldown_remaining: usize,
}

impl SpotterState {
    fn new(config: SpotterConfig) -> Self {
        let smoothers = config
            .components
            .iter()
            .map(|c| ExponentialDecaySmoother::new(c.decay))
            .collect();
        let histories = config
            .components
            .iter()
            .map(|c| {
                // `word-score-history-size` in `*_spotter.cfg.json` is in 10 ms audio frames
                // (e.g. 100 frames = 1.00 s -> 13 Odyssey steps of 80 ms = 1.04 s).
                let steps = c.history_size.max(1).div_ceil(ODYSSEY_FRAMES_PER_STEP);
                ScoreHistory::new(steps)
            })
            .collect();
        let weights = config.components.iter().map(|c| c.weight).collect();
        Self {
            config,
            smoothers,
            histories,
            aggregator: WeightedGeometricAverageAggregator::new(weights),
            lockout_remaining: 0,
            cooldown_remaining: 0,
        }
    }

    fn reset(&mut self) {
        for s in &mut self.smoothers {
            s.reset();
        }
        for h in &mut self.histories {
            h.reset();
        }
        self.lockout_remaining = 0;
        self.cooldown_remaining = 0;
    }

    fn step(
        &mut self,
        posteriors: &[f32],
        client: SpotterClientState,
        machine_state: WakeMachineState,
        cooldown_frames: usize,
    ) -> SpotterScore {
        let mut comp_scores = [0.0_f32; 4];
        let mut raw_score = 0.0_f32;
        let n_comp = self.config.components.len().min(comp_scores.len());
        for i in 0..n_comp {
            let idx = self.config.components[i].scorer_index;
            let p = posteriors.get(idx).copied().unwrap_or(0.0);
            if i == 0 {
                raw_score = p;
            }
            let sm = self.smoothers[i].update(p);
            comp_scores[i] = self.histories[i].push_and_max(sm);
        }
        let smoothed_score = if n_comp == 1 {
            comp_scores[0]
        } else {
            self.aggregator.score(&comp_scores[..n_comp])
        };

        // Both `lockout_frames` (`lock-period`) and `cooldown_frames` are in 10 ms input
        // audio frames; each Odyssey step advances by `ODYSSEY_FRAMES_PER_STEP` (8 frames = 80 ms).
        let locked_out = self.lockout_remaining > 0 || self.cooldown_remaining > 0;
        self.lockout_remaining = self.lockout_remaining.saturating_sub(ODYSSEY_FRAMES_PER_STEP);
        self.cooldown_remaining = self.cooldown_remaining.saturating_sub(ODYSSEY_FRAMES_PER_STEP);

        let threshold = self.config.effective_accept_threshold(client);
        let active = !self.config.is_stop_command || machine_state == WakeMachineState::Awake;
        let notified = active && smoothed_score >= self.config.notify_threshold;
        let accepted = active && !locked_out && smoothed_score >= threshold;
        if accepted {
            self.lockout_remaining = self.config.lockout_frames;
            self.cooldown_remaining = cooldown_frames;
        }

        SpotterScore {
            name: self.config.name.clone(),
            raw_score,
            smoothed_score,
            threshold,
            notified,
            accepted,
            locked_out,
            alignment: None,
        }
    }
}

/// Complete Odyssey multi-wake-word streaming pipeline with shared dual-filterbank front-end.
pub struct OdysseyPipeline<B: EneBackend> {
    frontend: SharedAudioFrontEnd,
    encoder: EneSession<B>,
    msww: EneSession<B>,
    dvad: Option<EneSession<B>>,
    sid: Option<EneSession<B>>,
    msww_post_idx: usize,
    msww_se_idx: Option<usize>,
    dvad_post_idx: usize,
    dvad_sos_idx: Option<usize>,
    align_calc: PredictedIndexCalculator,
    dvad_tracker: Option<DvadTracker>,
    sid_matcher: Option<SidMatcher>,
    spotters: Vec<SpotterState>,
    client_state: SpotterClientState,
    machine_state: WakeMachineState,
    awake_timeout_frames: usize,
    awake_remaining: usize,
    cooldown_frames: usize,
    step_index: u64,
    // 10 ms PCM ring accumulator for hop-160 / window-400 framing.
    pcm_buf: Vec<i16>,
    // 8 x 64 LFBE accumulator for 80 ms encoder steps.
    lfbe_batch: [f32; ODYSSEY_FRAMES_PER_STEP * ODYSSEY_NUM_BINS],
    lfbe_frames_filled: usize,
    // Scratch output for the latest 20-bin AED LFBE vector from the shared FFT.
    last_lfbe20: [f32; AED_NUM_BINS],
    has_lfbe20: bool,
}

impl<B: EneBackend + Clone> OdysseyPipeline<B> {
    /// Creates an Odyssey pipeline from `.ene` buffers for `encoder`, `msww`, and optional `dvad`/`sid`.
    pub fn new(
        encoder_ene: Vec<u8>,
        msww_ene: Vec<u8>,
        dvad_ene: Option<Vec<u8>>,
        sid_ene: Option<Vec<u8>>,
        backend: B,
    ) -> Result<Self, RuntimeError> {
        Self::from_bytes(
            &encoder_ene,
            &msww_ene,
            dvad_ene.as_deref(),
            sid_ene.as_deref(),
            backend,
        )
    }

    /// Creates an Odyssey pipeline from borrowed `.ene` byte slices (e.g. `mmap` or sequential reads).
    pub fn from_bytes(
        encoder_ene: &[u8],
        msww_ene: &[u8],
        dvad_ene: Option<&[u8]>,
        sid_ene: Option<&[u8]>,
        backend: B,
    ) -> Result<Self, RuntimeError> {
        let encoder = EneSession::from_bytes(encoder_ene, backend.clone())?;
        let msww = EneSession::from_bytes(msww_ene, backend.clone())?;
        let dvad = match dvad_ene {
            Some(b) => Some(EneSession::from_bytes(b, backend.clone())?),
            None => None,
        };
        let sid = match sid_ene {
            Some(b) => Some(EneSession::from_bytes(b, backend)?),
            None => None,
        };
        Self::from_sessions(encoder, msww, dvad, sid)
    }

    /// Creates an Odyssey pipeline from pre-loaded [`EneSession`] instances so each raw `.ene`
    /// file buffer can be dropped before loading the next model (halving peak load `VmHWM`).
    pub fn from_sessions(
        encoder: EneSession<B>,
        msww: EneSession<B>,
        dvad: Option<EneSession<B>>,
        sid: Option<EneSession<B>>,
    ) -> Result<Self, RuntimeError> {
        if encoder.input_count() < 1 || encoder.output_count() < 1 {
            return Err(RuntimeError::Pipeline(
                "odyssey_encoder must have >= 1 input and >= 1 output".to_string(),
            ));
        }
        if msww.input_count() < 1 || msww.output_count() < 1 {
            return Err(RuntimeError::Pipeline(
                "odyssey_msww must have >= 1 input and >= 1 output".to_string(),
            ));
        }
        if let Some(ref s) = dvad {
            if s.input_count() < 1 || s.output_count() < 1 {
                return Err(RuntimeError::Pipeline(
                    "odyssey_dvad must have >= 1 input and >= 1 output".to_string(),
                ));
            }
        }
        if let Some(ref s) = sid {
            if s.input_count() < 1 || s.output_count() < 1 {
                return Err(RuntimeError::Pipeline(
                    "odyssey_sid must have >= 1 input and >= 1 output".to_string(),
                ));
            }
        }

        let mut msww_post_idx = None;
        let mut msww_se_idx = None;
        for i in 0..msww.output_count() {
            match msww.output_len(i) {
                ODYSSEY_MSWW_CLASSES => msww_post_idx = Some(i),
                2 => msww_se_idx = Some(i),
                _ => {}
            }
        }
        let msww_post_idx = msww_post_idx.ok_or_else(|| {
            RuntimeError::Pipeline("odyssey_msww missing 15-class posteriors output".to_string())
        })?;

        let mut dvad_post_idx = 0usize;
        let mut dvad_sos_idx = None;
        if let Some(ref d) = dvad {
            for i in 0..d.output_count() {
                match d.output_len(i) {
                    2 => dvad_post_idx = i,
                    1 => dvad_sos_idx = Some(i),
                    _ => {}
                }
            }
        }

        let awake_timeout_frames = msww
            .metadata()
            .and_then(|m| m.get("spotter_bundle"))
            .and_then(|sb| sb.get("state_machine"))
            .and_then(|sm| sm.get("awake"))
            .and_then(|a| a.get("timeout"))
            .and_then(|t| t.get("duration"))
            .and_then(JsonValue::as_usize)
            .unwrap_or(175);

        let spotter_cfgs = SpotterConfig::from_msww_metadata(msww.metadata());
        let spotters = spotter_cfgs.into_iter().map(SpotterState::new).collect();
        let dvad_tracker = dvad.as_ref().map(|_| DvadTracker::default());
        let sid_matcher = sid.as_ref().map(|_| SidMatcher::new());

        Ok(Self {
            frontend: SharedAudioFrontEnd::new(),
            encoder,
            msww,
            dvad,
            sid,
            msww_post_idx,
            msww_se_idx,
            dvad_post_idx,
            dvad_sos_idx,
            align_calc: PredictedIndexCalculator::odyssey_default(),
            dvad_tracker,
            sid_matcher,
            spotters,
            client_state: SpotterClientState::default(),
            machine_state: WakeMachineState::Sleep,
            awake_timeout_frames,
            awake_remaining: 0,
            cooldown_frames: 0,
            step_index: 0,
            pcm_buf: Vec::with_capacity(FRAME_LEN * 2),
            lfbe_batch: [0.0_f32; ODYSSEY_FRAMES_PER_STEP * ODYSSEY_NUM_BINS],
            lfbe_frames_filled: 0,
            last_lfbe20: [0.0_f32; AED_NUM_BINS],
            has_lfbe20: false,
        })
    }

    pub fn set_client_state(&mut self, state: SpotterClientState) {
        self.client_state = state;
    }

    pub fn set_cooldown_frames(&mut self, frames: usize) {
        self.cooldown_frames = frames;
    }

    pub fn align_calculator(&self) -> PredictedIndexCalculator {
        self.align_calc
    }

    pub fn set_align_calculator(&mut self, calc: PredictedIndexCalculator) {
        self.align_calc = calc;
    }

    pub fn dvad_tracker(&self) -> Option<&DvadTracker> {
        self.dvad_tracker.as_ref()
    }

    pub fn dvad_tracker_mut(&mut self) -> Option<&mut DvadTracker> {
        self.dvad_tracker.as_mut()
    }

    pub fn set_dvad_config(&mut self, config: DvadConfig) {
        if self.dvad.is_some() {
            self.dvad_tracker = Some(DvadTracker::new(config));
        }
    }

    pub fn sid_matcher(&self) -> Option<&SidMatcher> {
        self.sid_matcher.as_ref()
    }

    pub fn sid_matcher_mut(&mut self) -> Option<&mut SidMatcher> {
        self.sid_matcher.as_mut()
    }

    pub fn machine_state(&self) -> WakeMachineState {
        self.machine_state
    }

    pub fn frontend_mut(&mut self) -> &mut SharedAudioFrontEnd {
        &mut self.frontend
    }

    pub fn last_lfbe20(&self) -> Option<&[f32; AED_NUM_BINS]> {
        self.has_lfbe20.then_some(&self.last_lfbe20)
    }

    pub fn reset(&mut self) {
        self.frontend.reset_cmn();
        self.encoder.reset_state();
        self.msww.reset_state();
        if let Some(ref mut d) = self.dvad {
            d.reset_state();
        }
        if let Some(ref mut s) = self.sid {
            s.reset_state();
        }
        if let Some(ref mut tr) = self.dvad_tracker {
            tr.reset();
        }
        if let Some(ref mut m) = self.sid_matcher {
            m.reset();
        }
        for sp in &mut self.spotters {
            sp.reset();
        }
        self.machine_state = WakeMachineState::Sleep;
        self.awake_remaining = 0;
        self.step_index = 0;
        self.pcm_buf.clear();
        self.lfbe_frames_filled = 0;
        self.has_lfbe20 = false;
    }

    /// Feeds one 64-bin LFBE frame (10 ms). Executes an Odyssey step every 8 frames (80 ms).
    pub fn push_lfbe64(
        &mut self,
        frame_64: &[f32; ODYSSEY_NUM_BINS],
    ) -> Result<Option<OdysseyStepOutput>, RuntimeError> {
        let base = self.lfbe_frames_filled * ODYSSEY_NUM_BINS;
        self.lfbe_batch[base..base + ODYSSEY_NUM_BINS].copy_from_slice(frame_64);
        self.lfbe_frames_filled += 1;
        if self.lfbe_frames_filled < ODYSSEY_FRAMES_PER_STEP {
            return Ok(None);
        }
        self.lfbe_frames_filled = 0;
        let out = self.run_odyssey_step()?;
        Ok(Some(out))
    }

    /// Feeds raw 16 kHz mono `i16` PCM samples (int16 scale), invoking the shared `512`-pt FFT
    /// for each 400-sample frame (hop 160) and calling `on_frame` with the non-overlapping 10 ms
    /// `i16` PCM hop slice (`FRAME_SHIFT = 160` samples) and companion 20-bin AED LFBE vector.
    pub fn push_pcm_i16_with_aed_pcm<F>(
        &mut self,
        samples: &[i16],
        mut on_frame: F,
    ) -> Result<Vec<OdysseyStepOutput>, RuntimeError>
    where
        F: FnMut(&[i16], &[f32; AED_NUM_BINS]) -> Result<(), RuntimeError>,
    {
        self.pcm_buf.extend_from_slice(samples);
        let mut results = Vec::new();
        let mut out_64 = [0.0_f32; ODYSSEY_NUM_BINS];
        let mut out_20 = [0.0_f32; AED_NUM_BINS];

        let mut consumed = 0usize;
        while consumed + FRAME_LEN <= self.pcm_buf.len() {
            let frame = &self.pcm_buf[consumed..consumed + FRAME_LEN];
            self.frontend
                .process_frame_i16(frame, &mut out_64, &mut out_20);
            self.last_lfbe20 = out_20;
            self.has_lfbe20 = true;
            on_frame(&frame[..FRAME_SHIFT], &out_20)?;
            if let Some(step_out) = self.push_lfbe64(&out_64)? {
                results.push(step_out);
            }
            consumed += FRAME_SHIFT;
        }
        if consumed > 0 {
            self.pcm_buf.drain(0..consumed);
        }
        Ok(results)
    }

    /// Feeds raw 16 kHz mono `i16` PCM samples (int16 scale), invoking the shared `512`-pt FFT
    /// for each 400-sample frame (hop 160) and calling `on_lfbe20` with the companion 20-bin
    /// AED LFBE vector for every frame without recomputing the FFT.
    pub fn push_pcm_i16_with_aed<F>(
        &mut self,
        samples: &[i16],
        mut on_lfbe20: F,
    ) -> Result<Vec<OdysseyStepOutput>, RuntimeError>
    where
        F: FnMut(&[f32; AED_NUM_BINS]) -> Result<(), RuntimeError>,
    {
        self.push_pcm_i16_with_aed_pcm(samples, |_, lfbe20| on_lfbe20(lfbe20))
    }

    /// Convenience wrapper over [`Self::push_pcm_i16_with_aed`] when AED is not attached.
    pub fn push_pcm_i16(&mut self, samples: &[i16]) -> Result<Vec<OdysseyStepOutput>, RuntimeError> {
        self.push_pcm_i16_with_aed(samples, |_| Ok(()))
    }

    fn run_odyssey_step(&mut self) -> Result<OdysseyStepOutput, RuntimeError> {
        let step_index = self.step_index;
        let current_frame =
            ((step_index + 1) * ODYSSEY_FRAMES_PER_STEP as u64 - 1) as i64;

        self.encoder.step(&[&self.lfbe_batch])?;
        let emb_slice = self.encoder.output(0);
        if emb_slice.len() != ODYSSEY_EMB_DIM {
            return Err(RuntimeError::ShapeMismatch {
                context: "odyssey_encoder embedding dim",
                expected: ODYSSEY_EMB_DIM,
                actual: emb_slice.len(),
            });
        }
        let mut embedding = [0.0_f32; ODYSSEY_EMB_DIM];
        embedding.copy_from_slice(emb_slice);

        self.msww.step(&[&embedding])?;
        let post_slice = self.msww.output(self.msww_post_idx);
        let mut posteriors = [0.0_f32; ODYSSEY_MSWW_CLASSES];
        posteriors.copy_from_slice(post_slice);

        let mut start_end = [0.0_f32; 2];
        if let Some(se_idx) = self.msww_se_idx {
            let se = self.msww.output(se_idx);
            if se.len() == 2 {
                start_end[0] = se[0];
                start_end[1] = se[1];
            }
        }

        let (dvad_scores, dvad_state) = if let Some(ref mut d) = self.dvad {
            d.step(&[&embedding])?;
            let mut v = Vec::new();
            for i in 0..d.output_count() {
                v.extend_from_slice(d.output(i));
            }
            let post = d.output(self.dvad_post_idx);
            let speech_prob = post
                .get(1)
                .copied()
                .or_else(|| post.first().copied())
                .unwrap_or(0.0);
            let raw_sos = self
                .dvad_sos_idx
                .and_then(|idx| d.output(idx).first().copied())
                .unwrap_or(0.0);
            let st = self
                .dvad_tracker
                .as_mut()
                .map(|tr| tr.step(current_frame, speech_prob, raw_sos));
            (Some(v), st)
        } else {
            (None, None)
        };

        let sid_embedding = if let Some(ref mut s) = self.sid {
            s.step(&[&embedding])?;
            let emb = s.output(0);
            if let Some(ref mut matcher) = self.sid_matcher {
                matcher.push_embedding(current_frame, emb);
                matcher.prune_expired(current_frame);
            }
            Some(emb.to_vec())
        } else {
            None
        };

        // Tick awake timeout before processing new events.
        if self.machine_state == WakeMachineState::Awake {
            if self.awake_remaining > 0 {
                self.awake_remaining -= 1;
            }
            if self.awake_remaining == 0 {
                self.machine_state = WakeMachineState::Sleep;
            }
        }

        // Snapshot machine_state before evaluating spotters so a wake word cannot enable STOP
        // on the exact same 80 ms step (BUG-3).
        let prev_state = self.machine_state;
        let mut spotter_scores = Vec::with_capacity(self.spotters.len());
        let mut detections = Vec::new();
        let mut saw_wake = false;
        let mut saw_stop = false;
        for sp in &mut self.spotters {
            let mut sc = sp.step(
                &posteriors,
                self.client_state,
                prev_state,
                self.cooldown_frames,
            );
            if sc.accepted {
                if self.msww_se_idx.is_some() {
                    sc.alignment = Some(
                        self.align_calc
                            .calculate(current_frame, start_end[0], start_end[1]),
                    );
                }
                detections.push(sc.name.clone());
                if sp.config.is_stop_command {
                    saw_stop = true;
                } else {
                    saw_wake = true;
                }
            }
            spotter_scores.push(sc);
        }
        if saw_stop {
            self.machine_state = WakeMachineState::Sleep;
            self.awake_remaining = 0;
        } else if saw_wake {
            self.machine_state = WakeMachineState::Awake;
            self.awake_remaining = self.awake_timeout_frames;
        }

        self.step_index += 1;
        Ok(OdysseyStepOutput {
            step_index,
            embedding,
            posteriors,
            start_end,
            dvad_scores,
            dvad_state,
            sid_embedding,
            spotter_scores,
            detections,
            machine_state: self.machine_state,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn bug1_lockout_and_hey_disney_history_use_10ms_frame_timebase() {
        // COMPUTER: lock-period = 100 (10 ms frames = 1.00 s -> 13 Odyssey steps of 80 ms).
        let cfgs = SpotterConfig::default_odyssey_five();
        let comp_cfg = cfgs.iter().find(|c| c.name == "COMPUTER").unwrap().clone();
        let mut sp = SpotterState::new(comp_cfg);

        let mut high = [0.0_f32; ODYSSEY_MSWW_CLASSES];
        high[7] = 0.99;
        let low = [0.0_f32; ODYSSEY_MSWW_CLASSES];
        let client = SpotterClientState::default();

        // Trigger across 2 high steps (decay = 0.6: 0.4*0.99 = 0.396 -> 0.634 >= 0.523).
        let _ = sp.step(&high, client, WakeMachineState::Sleep, 0);
        let s0 = sp.step(&high, client, WakeMachineState::Sleep, 0);
        assert!(s0.accepted, "initial trigger must accept");

        // 0.5 s later (6 steps = 480 ms): must still be locked out even on 2 high steps.
        for _ in 0..4 {
            let _ = sp.step(&low, client, WakeMachineState::Awake, 0);
        }
        let _ = sp.step(&high, client, WakeMachineState::Awake, 0);
        let s_half = sp.step(&high, client, WakeMachineState::Awake, 0);
        assert!(s_half.locked_out && !s_half.accepted, "0.5 s later must be locked out");

        // 1.5 s after trigger (step 19 = 1520 ms): lockout (100 frames = 13 steps) has expired!
        for _ in 0..11 {
            let _ = sp.step(&low, client, WakeMachineState::Awake, 0);
        }
        let _ = sp.step(&high, client, WakeMachineState::Awake, 0);
        let s_after = sp.step(&high, client, WakeMachineState::Awake, 0);
        assert!(!s_after.locked_out && s_after.accepted, "1.5 s later must accept");

        // HEY_DISNEY: component 0 history = 100 frames -> 13 steps (1.04 s), NOT 100 steps (8 s).
        let hd_cfg = cfgs.iter().find(|c| c.name == "HEY_DISNEY").unwrap().clone();
        let mut hd = SpotterState::new(hd_cfg);
        let mut hey = [0.0_f32; ODYSSEY_MSWW_CLASSES];
        hey[3] = 0.99;
        let mut disney = [0.0_f32; ODYSSEY_MSWW_CLASSES];
        disney[11] = 0.99;

        // "Hey" at steps 0-1, then 25 silent steps (2.0 s) -> "Disney" must NOT combine with stale "Hey".
        let _ = hd.step(&hey, client, WakeMachineState::Sleep, 0);
        let _ = hd.step(&hey, client, WakeMachineState::Sleep, 0);
        for _ in 0..25 {
            let _ = hd.step(&low, client, WakeMachineState::Sleep, 0);
        }
        let _ = hd.step(&disney, client, WakeMachineState::Sleep, 0);
        let stale = hd.step(&disney, client, WakeMachineState::Sleep, 0);
        assert!(!stale.accepted, "Hey and Disney 2.0 s apart must not combine");

        // "Hey" followed by "Disney" 6 steps (0.48 s) later -> MUST combine and accept.
        hd.reset();
        let _ = hd.step(&hey, client, WakeMachineState::Sleep, 0);
        let _ = hd.step(&hey, client, WakeMachineState::Sleep, 0);
        for _ in 0..5 {
            let _ = hd.step(&low, client, WakeMachineState::Sleep, 0);
        }
        let fresh = hd.step(&disney, client, WakeMachineState::Sleep, 0);
        assert!(fresh.accepted, "Hey and Disney 0.48 s apart must combine and accept");
    }

    #[test]
    fn bug3_stop_cannot_fire_on_same_step_as_wake_word() {
        let cfgs = SpotterConfig::default_odyssey_five();
        let mut spotters: Vec<SpotterState> = cfgs.into_iter().map(SpotterState::new).collect();
        let mut post = [0.0_f32; ODYSSEY_MSWW_CLASSES];
        post[7] = 0.99; // COMPUTER
        post[2] = 0.99; // STOP

        // Step 1 primes smoothers; step 2 crosses COMPUTER accept threshold while prev_state == Sleep.
        let prev_state = WakeMachineState::Sleep;
        for sp in &mut spotters {
            let _ = sp.step(&post, SpotterClientState::default(), prev_state, 0);
        }
        let mut detections = Vec::new();
        for sp in &mut spotters {
            let sc = sp.step(&post, SpotterClientState::default(), prev_state, 0);
            if sc.accepted {
                detections.push(sc.name);
            }
        }
        assert!(detections.iter().any(|d| d == "COMPUTER"));
        assert!(!detections.iter().any(|d| d == "STOP"), "STOP must not fire while prev_state is Sleep");
    }

    #[test]
    fn bug4_effective_accept_threshold_honors_higher_override() {
        let mut cfg = SpotterConfig::default_odyssey_five()
            .into_iter()
            .find(|c| c.name == "COMPUTER")
            .unwrap();
        cfg.accept_threshold = 0.50;
        cfg.media_accept_threshold = Some(0.80);
        cfg.alarm_accept_threshold = Some(0.35);

        assert_eq!(cfg.effective_accept_threshold(SpotterClientState::default()), 0.50);
        assert_eq!(
            cfg.effective_accept_threshold(SpotterClientState {
                alarm_active: false,
                audio_player_active: false,
                audio_playback: true,
            }),
            0.80
        );
        assert_eq!(
            cfg.effective_accept_threshold(SpotterClientState {
                alarm_active: true,
                audio_player_active: false,
                audio_playback: true,
            }),
            0.35
        );
    }

    #[test]
    fn predicted_index_calculator_matches_libpryon_math_and_guards() {
        let calc = PredictedIndexCalculator::odyssey_default();
        assert_eq!(calc.max_keyword_length_frames(), 150);
        assert!((calc.max_start() - 0.5).abs() <= 1e-6);
        assert_eq!(calc.samples_per_frame(), 160);

        // Valid alignment: current=200, start=-0.10, end=1.10
        // start_off = trunc(100*(-0.10) - 100) = -110 -> start_frame = 200 - 110 + 1 = 91
        // end_off   = trunc(100*(1.10) - 100)  = 10   -> end_frame   = 200 + 10 = 210
        let a = calc.calculate(200, -0.10, 1.10);
        assert_eq!(
            a,
            KeywordAlignment {
                start_frame: 91,
                end_frame: 210,
                start_sample: 91 * 160,
                end_sample: 210 * 160,
                status: 0,
            }
        );

        // Preroll cap: 0.5 < start <= 1.0 -> status = 2, clamped to 0.5
        let capped = calc.calculate(200, 0.80, 1.00);
        assert_eq!(capped.status, 2);
        assert_eq!(capped.start_frame, 151); // 200 + (-50) + 1
        assert_eq!(capped.end_frame, 200);

        // Preroll disabled -> max_start = 1.0, start=0.80 is status=0
        let no_preroll = PredictedIndexCalculator {
            client_preroll_enabled: false,
            ..calc
        };
        let ok = no_preroll.calculate(200, 0.80, 1.00);
        assert_eq!(ok.status, 0);
        assert_eq!(ok.start_frame, 181);

        // Out-of-range end <= start -> status = 1, Guard 2 sets end_frame = start_frame + 1
        let bad_end = calc.calculate(200, 0.40, 0.30);
        assert_eq!(bad_end.status, 1);
        assert_eq!(bad_end.start_frame, 141);
        assert_eq!(bad_end.end_frame, 142);

        // Guard 1: start_frame <= 0 clamps to 1
        let early = calc.calculate(50, 0.0, 1.0);
        assert_eq!(early.status, 1);
        assert_eq!(early.start_frame, 1);
        assert_eq!(early.end_frame, 50);

        // NaN inputs are safely clamped (start=-0.25 -> 76, end=0.0 -> 100) with status = 1
        let nan_res = calc.calculate(200, f32::NAN, f32::NAN);
        assert_eq!(nan_res.status, 1);
        assert_eq!(nan_res.start_frame, 76); // 200 + (-125) + 1
        assert_eq!(nan_res.end_frame, 100); // 200 + (0 - 100)
    }

    #[test]
    fn dvad_tracker_span_grace_sos_and_history_pruning() {
        // Default immediate close (timeout=0) with DVAD_PB = 0.67, sos_threshold = 0.38.
        let mut tr = DvadTracker::default();
        assert!((tr.config().accept_threshold - 0.67).abs() <= 1e-6);
        assert!((tr.config().unaccept_threshold - 0.67).abs() <= 1e-6);
        assert!((tr.config().sos_threshold - 0.38).abs() <= 1e-6);

        let s0 = tr.step(100, 0.40, 0.20);
        assert!(!s0.in_span && s0.sos_active);
        // sos_frame = 100 + trunc(100*0.20 - 100) + 1 = 21 -> offset = 79
        assert_eq!(s0.sos_frame, 21);
        assert_eq!(s0.sos_offset_frames, 79);

        let s1 = tr.step(108, 0.80, 0.20);
        assert!(s1.in_span && s1.span_start == 108 && s1.span_end == 108);
        let s2 = tr.step(116, 0.90, 0.20);
        assert!(s2.in_span && s2.span_end == 116 && (s2.peak_score - 0.90).abs() <= 1e-6);
        let s3 = tr.step(124, 0.50, 0.20);
        assert!(!s3.in_span && s3.span_closed);
        assert_eq!(tr.history().len(), 1);
        assert_eq!(tr.history()[0].start_frame, 108);
        assert_eq!(tr.history()[0].end_frame, 116);

        // History prunes spans older than max_history_msec = 1600 ms (160 frames): 116 + 160 = 276.
        let _ = tr.step(276, 0.0, 0.0);
        assert_eq!(tr.history().len(), 1);
        let _ = tr.step(277, 0.0, 0.0);
        assert!(tr.history().is_empty());

        // Hysteresis + grace timeout: accept=0.67, unaccept=0.50, timeout=100ms (10 frames).
        let mut htr = DvadTracker::new(DvadConfig {
            accept_threshold: 0.67,
            unaccept_threshold: 0.50,
            unaccept_timeout_msec: 100,
            ..DvadConfig::default()
        });
        assert!(htr.step(100, 0.70, 0.5).in_span);
        // Drop to 0.55 (>= unaccept 0.50): stays in span without entering grace.
        let st = htr.step(105, 0.55, 0.5);
        assert!(st.in_span && !st.in_grace && st.span_end == 105);
        // Drop to 0.40 (< unaccept 0.50): enters grace at frame 110.
        let st = htr.step(110, 0.40, 0.5);
        assert!(st.in_span && st.in_grace && st.span_end == 110);
        // Recover at frame 115 (< 10 frames later): clears grace.
        let st = htr.step(115, 0.52, 0.5);
        assert!(st.in_span && !st.in_grace && st.span_end == 115);
        // Drop again at frame 120, hold low until frame 130 (130 - 120 == 10) -> closes!
        assert!(htr.step(120, 0.10, 0.5).in_grace);
        assert!(htr.step(129, 0.10, 0.5).in_span);
        let closed = htr.step(130, 0.10, 0.5);
        assert!(!closed.in_span && closed.span_closed);
        assert_eq!(htr.history()[0].end_frame, 120);
    }

    #[test]
    fn sid_matcher_f64_norm_rescaled_cosine_single_frame_and_expiry() {
        // f64 L2 norm: zero vector stays zero; huge/tiny vector normalizes accurately to 1.0.
        let mut z = [0.0_f32; SID_DIM];
        l2_normalize_f64(&mut z);
        assert!(z.iter().all(|&x| x == 0.0));

        let mut big = [0.0_f32; SID_DIM];
        big[0] = 3.0e20;
        big[1] = 4.0e20;
        l2_normalize_f64(&mut big);
        assert!((big[0] - 0.6).abs() <= 1e-6);
        assert!((big[1] - 0.8).abs() <= 1e-6);

        // Rescaled cosine thresholds: dot=1 -> 1.0, dot=0.5 -> 0.75 (no_tts), dot=0.268 -> 0.634 (scd), dot=-1 -> 0.0.
        let mut a = [0.0_f32; SID_DIM];
        a[0] = 1.0;
        let mut b = [0.0_f32; SID_DIM];
        b[0] = 0.5;
        b[1] = (1.0_f32 - 0.25).sqrt();
        let mut neg = [0.0_f32; SID_DIM];
        neg[0] = -1.0;
        assert!((cosine_similarity_rescaled(&a, &a) - 1.0).abs() <= 1e-6);
        assert!((cosine_similarity_rescaled(&a, &b) - SID_NO_TTS_THRESHOLD).abs() <= 1e-6);
        assert!((cosine_similarity_rescaled(&a, &neg) - 0.0).abs() <= 1e-6);

        let mut c = [0.0_f32; SID_DIM];
        c[0] = 0.268;
        c[1] = (1.0_f32 - 0.268 * 0.268).sqrt();
        assert!((cosine_similarity_rescaled(&a, &c) - SID_SCD_THRESHOLD).abs() <= 1e-6);

        // Single-frame extraction at ww_start_frame + 70 (no mean pooling!).
        let mut matcher = SidMatcher::new();
        let mut target_emb = [0.0_f32; SID_DIM];
        target_emb[0] = 5.0; // normalizes to [1, 0, ...]
        let mut other_emb = [0.0_f32; SID_DIM];
        other_emb[1] = 5.0; // orthogonal
        for f in 0..120i64 {
            let emb = if f == 90 { &target_emb } else { &other_emb };
            matcher.push_embedding(f, emb);
        }
        assert_eq!(matcher.ring_len(), SID_RING_CAPACITY);
        let id1 = matcher.enroll_profile(20).expect("frame 20+70=90 must exist");
        assert_eq!(matcher.profiles()[0].enrolled_frame, 90);
        assert!((matcher.profiles()[0].embedding[0] - 1.0).abs() <= 1e-6);
        assert!(matcher.profiles()[0].embedding[1].abs() <= 1e-6);

        let hits = matcher.match_profiles(100, &target_emb, SID_NO_TTS_THRESHOLD);
        assert_eq!(hits.len(), 1);
        assert_eq!(hits[0].profile_id, id1);
        assert!(hits[0].is_match && (hits[0].score - 1.0).abs() <= 1e-6);

        // Max 3 profiles FIFO eviction.
        let id2 = matcher.enroll_embedding(110, &other_emb).unwrap();
        let id3 = matcher.enroll_embedding(120, &other_emb).unwrap();
        let id4 = matcher.enroll_embedding(130, &other_emb).unwrap();
        let ids: Vec<u64> = matcher.profiles().iter().map(|p| p.id).collect();
        assert_eq!(ids, vec![id2, id3, id4]);

        // 120 s expiry = 12_000 frames @ 10 ms: at frame 12_111, id2 (110) expires, id3 (120) stays.
        matcher.prune_expired(12_111);
        let ids_after: Vec<u64> = matcher.profiles().iter().map(|p| p.id).collect();
        assert_eq!(ids_after, vec![id3, id4]);
    }
}
