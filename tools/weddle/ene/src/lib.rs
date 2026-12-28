//! On-device Computer inference. No models or device calibration in the build.
#[path = "../../dsp/src/beam.rs"]
mod beam;
#[path = "../../dsp/src/echo.rs"]
mod echo;
mod features;
#[cfg(feature = "native")]
mod native;
#[cfg(target_arch = "arm")]
use ene_kernels::Armv7NeonA53Backend as Backend;
#[cfg(not(any(target_arch = "arm", target_arch = "x86_64")))]
use ene_kernels::ScalarRefBackend as Backend;
#[cfg(target_arch = "x86_64")]
mod host;
use ene_kernels::EneBackend;
use ene_runtime::{EneSession, JsonValue, OdysseyPipeline, SpotterConfig, ODYSSEY_FRAMES_PER_STEP};
use features::BINS;
#[cfg(target_arch = "x86_64")]
use host::Host as Backend;
use std::{
    fs::File,
    io::{self, Read, Result},
    os::unix::fs::OpenOptionsExt,
    path::Path,
};

struct Prediction {
    score: f32,
    alignment: Option<(u64, u64)>,
}

trait Decoder: Send {
    fn step(&mut self, features: &[f32; BINS]) -> Result<Option<Prediction>>;
}

fn invalid() -> io::Error {
    io::Error::from(io::ErrorKind::InvalidData)
}

fn local(path: &Path, limit: u64) -> Result<Vec<u8>> {
    let file = File::options()
        .read(true)
        .custom_flags(libc::O_NOFOLLOW | libc::O_NONBLOCK)
        .open(path)?;
    let metadata = file.metadata()?;
    if !metadata.is_file() || metadata.len() > limit {
        return Err(invalid());
    }
    let mut bytes = Vec::with_capacity(metadata.len() as usize);
    file.take(limit + 1).read_to_end(&mut bytes)?;
    if bytes.len() as u64 != metadata.len() {
        return Err(invalid());
    }
    Ok(bytes)
}

fn session<B: EneBackend>(
    backend: B,
    state: &Path,
    name: &str,
    input: usize,
    outputs: Vec<usize>,
) -> Result<EneSession<B>> {
    session_checked(backend, state, name, input, outputs, None, None)
}

fn session_checked<B: EneBackend>(
    backend: B,
    state: &Path,
    name: &str,
    input: usize,
    mut outputs: Vec<usize>,
    expected_states: Option<u32>,
    expected_batch_m: Option<u16>,
) -> Result<EneSession<B>> {
    let bytes = local(&state.join(format!("{name}.ene")), 8 << 20)?;
    let plan = ene_format::EneFile::parse(&bytes).map_err(|_| invalid())?;
    let header = plan.header();
    if header.peak_arena_bytes > 512 << 10
        || header.state_bank_bytes > 512 << 10
        || header.op_count == 0
        || header.op_count > 1024
        || header.tensor_count > 4096
        || expected_states.is_some_and(|s| header.state_slot_count != s)
        || expected_batch_m.is_some_and(|m| header.max_batch_m != m)
    {
        return Err(invalid());
    }
    let session = EneSession::new(bytes, backend).map_err(|_| invalid())?;
    let id = session
        .metadata()
        .and_then(|m| m.get("model_id"))
        .and_then(JsonValue::as_str);
    let mut actual: Vec<_> = (0..session.output_count())
        .map(|i| session.output_len(i))
        .collect();
    actual.sort_unstable();
    outputs.sort_unstable();
    if id != Some(name)
        || session.input_count() != 1
        || session.input_len(0) != input
        || actual != outputs
    {
        return Err(invalid());
    }
    Ok(session)
}

fn load(crown: bool, state: &Path) -> Result<Box<dyn Decoder>> {
    let backend = Backend;
    match crown {
        false => {
            let encoder = session(
                backend.clone(),
                state,
                "odyssey_encoder",
                8 * BINS,
                vec![100],
            )?;
            let head = session(backend, state, "odyssey_msww", 100, vec![15, 2])?;
            let name = String::from("COMPUTER");
            if !SpotterConfig::from_msww_metadata(head.metadata())
                .iter()
                .any(|s| !s.is_stop_command && s.name == name)
            {
                return Err(invalid());
            }
            let pipeline =
                OdysseyPipeline::from_sessions(encoder, head, None, None).map_err(|_| invalid())?;
            Ok(Box::new(Odyssey { pipeline, name }))
        }
        true => {
            let net = session_checked(
                backend,
                state,
                "crown_computer",
                6 * BINS,
                vec![3, 2],
                Some(7),
                Some(6),
            )?;
            let head = (0..net.output_count())
                .find(|&i| net.output_len(i) == 3)
                .ok_or_else(invalid)?;
            let ww_ok = net
                .metadata()
                .and_then(|m| m.get("outputs"))
                .and_then(JsonValue::as_array)
                .and_then(|outs| outs.get(head))
                .and_then(|o| o.get("name"))
                .and_then(JsonValue::as_str)
                == Some("output_ww_score");
            if !ww_ok {
                return Err(invalid());
            }
            Ok(Box::new(Standalone {
                net,
                head,
                class: 1,
                batch: [0.; 6 * BINS],
                used: 0,
            }))
        }
    }
}

struct Odyssey<B: EneBackend> {
    pipeline: OdysseyPipeline<B>,
    name: String,
}

impl<B: EneBackend + Clone> Decoder for Odyssey<B> {
    fn step(&mut self, x: &[f32; BINS]) -> Result<Option<Prediction>> {
        let Some(result) = self.pipeline.push_lfbe64(x).map_err(|_| invalid())? else {
            return Ok(None);
        };
        // Consume the smoothed score, not the built-in acceptance/STOP decision.
        // Owner thresholds and the mic1 report budget apply outside the engine.
        let score = result
            .spotter_scores
            .iter()
            .find(|s| s.name == self.name)
            .ok_or_else(invalid)?;
        if !result
            .posteriors
            .iter()
            .chain(&result.start_end)
            .all(|v| v.is_finite())
        {
            return Err(invalid());
        }
        let hop = ((result.step_index + 1) * ODYSSEY_FRAMES_PER_STEP as u64 - 1) as i64;
        let bounds = self.pipeline.align_calculator().calculate(
            hop,
            result.start_end[0],
            result.start_end[1],
        );
        let alignment = (bounds.status != 1).then_some((bounds.start_sample, bounds.end_sample));
        Ok(Some(Prediction {
            score: score.smoothed_score,
            alignment,
        }))
    }
}

struct Standalone<B: EneBackend> {
    net: EneSession<B>,
    head: usize,
    class: usize,
    batch: [f32; 6 * BINS],
    used: usize,
}

impl<B: EneBackend> Decoder for Standalone<B> {
    fn step(&mut self, x: &[f32; BINS]) -> Result<Option<Prediction>> {
        self.batch[self.used..self.used + BINS].copy_from_slice(x);
        self.used += BINS;
        if self.used < self.batch.len() {
            return Ok(None);
        }
        self.used = 0;
        self.net.step(&[&self.batch]).map_err(|_| invalid())?;
        let output = self.net.output(self.head);
        if !output.iter().all(|s| (0.0..=1.0).contains(s)) {
            return Err(invalid());
        }
        Ok(Some(Prediction {
            score: output[self.class],
            alignment: None,
        }))
    }
}
