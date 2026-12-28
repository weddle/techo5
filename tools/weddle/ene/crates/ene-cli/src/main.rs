//! Zero-dependency CLI for inspecting, running, benchmarking, and pipelining `ENE1` v1.0 models.

use std::env;
use std::fs;
use std::process::ExitCode;
use std::time::Instant;

use ene_format::{
    EneFile, OpCode, ARCH_AARCH64_SDOT, ARCH_ARMV7_NEON_A53, ARCH_GENERIC, ARCH_X86_64_AVX2,
    ARCH_X86_64_VNNI, FLAG_DNNRT_QMAT_LAYOUT, FLAG_HAS_CRC32, FLAG_HAS_PRIMED_STATE,
    FLAG_LITTLE_ENDIAN,
};
use ene_kernels::EneBackend;
use ene_runtime::{AedPipeline, EneSession, JsonValue, OdysseyPipeline, AED_NUM_CLASSES};

#[cfg(all(target_arch = "arm", target_abi = "eabihf"))]
fn make_backend() -> ene_kernels::Armv7NeonA53Backend {
    ene_kernels::Armv7NeonA53Backend::new()
}

#[cfg(target_arch = "aarch64")]
fn make_backend() -> ene_kernels::Aarch64NeonBackend {
    ene_kernels::Aarch64NeonBackend::new()
}

#[cfg(not(any(all(target_arch = "arm", target_abi = "eabihf"), target_arch = "aarch64")))]
fn make_backend() -> ene_kernels::ScalarRefBackend {
    ene_kernels::ScalarRefBackend::new()
}

fn arch_name(code: u16) -> &'static str {
    match code {
        ARCH_GENERIC => "generic",
        ARCH_ARMV7_NEON_A53 => "armv7-neon-a53",
        ARCH_AARCH64_SDOT => "aarch64-sdot",
        ARCH_X86_64_AVX2 => "x86_64-avx2",
        ARCH_X86_64_VNNI => "x86_64-vnni",
        _ => "unknown",
    }
}

fn format_flags(flags: u32) -> String {
    let mut parts = Vec::new();
    if flags & FLAG_HAS_PRIMED_STATE != 0 {
        parts.push("PRIMED_STATE");
    }
    if flags & FLAG_LITTLE_ENDIAN != 0 {
        parts.push("LE");
    }
    if flags & FLAG_HAS_CRC32 != 0 {
        parts.push("CRC32");
    }
    if flags & FLAG_DNNRT_QMAT_LAYOUT != 0 {
        parts.push("DNNRT_QMAT");
    }
    if parts.is_empty() {
        "none".to_string()
    } else {
        parts.join("|")
    }
}

fn print_usage() {
    eprintln!(
        "Usage:
  ene-cli inspect <model.ene>
  ene-cli run <model.ene> --input-bin <path> --output-bin <path> --steps <N>
  ene-cli bench <model.ene> --iters <N> [--warmup <W>] [--batch <B>] [--verify-batch]
  ene-cli pipeline --encoder <e.ene> --msww <m.ene> [--dvad <d.ene>] [--sid <s.ene>] [--aed <a.ene>] --pcm-i16 <raw.pcm>"
    );
}

fn cmd_inspect(args: &[String]) -> Result<(), String> {
    if args.len() != 1 {
        return Err("inspect requires <model.ene>".to_string());
    }
    let path = &args[0];
    let bytes = fs::read(path).map_err(|e| format!("failed to read {path}: {e}"))?;
    let ene = EneFile::parse(&bytes).map_err(|e| format!("invalid ENE1 file {path}: {e}"))?;
    let h = ene.header();

    println!("file: {path}");
    println!("magic: ENE1 v{}.{}", h.version_major, h.version_minor);
    println!("arch_target: {} ({})", arch_name(h.arch_target), h.arch_target);
    println!("flags: 0x{:08x} ({})", h.flags, format_flags(h.flags));
    println!("panel_geometry: NR={} K_STEP={}", h.panel_nr, h.panel_k_step);
    println!("total_file_bytes: {}", h.total_file_bytes);
    println!("sections: {}", h.section_count);
    println!("ops: {}", h.op_count);
    println!("tensors: {}", h.tensor_count);
    println!("state_slots: {}", h.state_slot_count);
    println!("peak_arena_bytes: {}", h.peak_arena_bytes);
    println!("state_bank_bytes: {}", h.state_bank_bytes);
    println!("max_batch_m: {}", h.max_batch_m);
    println!("step_ms: {:.1}", h.step_ms_x10 as f32 / 10.0);

    let ios = ene.io_entries().map_err(|e| format!("io_entries error: {e}"))?;
    println!("io_entries ({}):", ios.len());
    for io in &ios {
        let dir = if io.direction == 0 { "in" } else { "out" };
        let r = (io.rank as usize).min(4);
        println!(
            "  [{dir}] tensor_id={} rank={} dims={:?}",
            io.tensor_id,
            io.rank,
            &io.dims[..r]
        );
    }

    let ops = ene.ops().map_err(|e| format!("ops error: {e}"))?;
    let mut counts = std::collections::BTreeMap::<String, usize>::new();
    for op in &ops {
        let name = op
            .op_code()
            .map(|c: OpCode| format!("{c:?}"))
            .unwrap_or_else(|_| format!("Unknown({})", op.opcode));
        *counts.entry(name).or_insert(0) += 1;
    }
    println!("op_histogram: {counts:?}");

    if let Some(meta_str) = ene.metadata_json() {
        if let Ok(meta) = JsonValue::parse(meta_str) {
            if let Some(id) = meta.get("model_id").and_then(JsonValue::as_str) {
                println!("metadata.model_id: {id}");
            }
            if let Some(q) = meta.get("quant_scheme").and_then(JsonValue::as_str) {
                println!("metadata.quant_scheme: {q}");
            }
            if let Some(src) = meta.get("source_filename").and_then(JsonValue::as_str) {
                println!("metadata.source_filename: {src}");
            }
            if let Some(sb) = meta
                .get("spotter_bundle")
                .and_then(|s| s.get("spotters"))
                .and_then(JsonValue::as_object)
            {
                let names: Vec<&str> = sb.keys().map(String::as_str).collect();
                println!("metadata.spotters: {:?}", names);
            }
            if let Some(classes) = meta.get("aed_classes").and_then(JsonValue::as_array) {
                println!("metadata.aed_classes: {} classes", classes.len());
            }
        } else {
            println!("metadata_json_bytes: {}", meta_str.len());
        }
    }
    Ok(())
}

fn parse_flag_value(args: &[String], flag: &str) -> Option<String> {
    let mut i = 0;
    while i + 1 < args.len() {
        if args[i] == flag {
            return Some(args[i + 1].clone());
        }
        i += 1;
    }
    None
}

fn read_f32_le_file(path: &str) -> Result<Vec<f32>, String> {
    let raw = fs::read(path).map_err(|e| format!("failed to read {path}: {e}"))?;
    if raw.len() % 4 != 0 {
        return Err(format!("{path} size {} is not a multiple of 4 bytes", raw.len()));
    }
    Ok(raw
        .chunks_exact(4)
        .map(|c| f32::from_le_bytes([c[0], c[1], c[2], c[3]]))
        .collect())
}

fn write_f32_le_file(path: &str, data: &[f32]) -> Result<(), String> {
    let mut raw = Vec::with_capacity(data.len() * 4);
    for &v in data {
        raw.extend_from_slice(&v.to_le_bytes());
    }
    fs::write(path, raw).map_err(|e| format!("failed to write {path}: {e}"))
}

fn cmd_run(args: &[String]) -> Result<(), String> {
    if args.is_empty() {
        return Err("run requires <model.ene>".to_string());
    }
    let model_path = &args[0];
    let input_bin = parse_flag_value(&args[1..], "--input-bin")
        .ok_or_else(|| "run requires --input-bin <path>".to_string())?;
    let output_bin = parse_flag_value(&args[1..], "--output-bin")
        .ok_or_else(|| "run requires --output-bin <path>".to_string())?;
    let steps: usize = parse_flag_value(&args[1..], "--steps")
        .ok_or_else(|| "run requires --steps <N>".to_string())?
        .parse()
        .map_err(|_| "invalid --steps integer".to_string())?;

    let ene_bytes = fs::read(model_path).map_err(|e| format!("failed to read {model_path}: {e}"))?;
    let mut session = EneSession::new(ene_bytes, make_backend())
        .map_err(|e| format!("failed to create EneSession: {e}"))?;

    if session.input_count() != 1 {
        return Err(format!(
            "run expects single-input model, got {} inputs",
            session.input_count()
        ));
    }
    let in_len = session.input_len(0);
    let out_lens: Vec<usize> = (0..session.output_count())
        .map(|i| session.output_len(i))
        .collect();
    let total_out_per_step: usize = out_lens.iter().sum();

    let all_in = read_f32_le_file(&input_bin)?;
    let expected_in = steps
        .checked_mul(in_len)
        .ok_or_else(|| "input size overflow".to_string())?;
    if all_in.len() != expected_in {
        return Err(format!(
            "input length mismatch: got {} f32s, expected {steps} * {in_len} = {expected_in}",
            all_in.len()
        ));
    }

    let mut all_out = Vec::with_capacity(steps * total_out_per_step);
    let t0 = Instant::now();
    for s in 0..steps {
        let inp = &all_in[s * in_len..(s + 1) * in_len];
        session
            .step(&[inp])
            .map_err(|e| format!("step {s} failed: {e}"))?;
        for oi in 0..session.output_count() {
            all_out.extend_from_slice(session.output(oi));
        }
    }
    let elapsed_ms = t0.elapsed().as_secs_f64() * 1000.0;
    write_f32_le_file(&output_bin, &all_out)?;

    let per_step = if steps > 0 {
        elapsed_ms / steps as f64
    } else {
        0.0
    };
    println!(
        "backend={} steps={} in_elems={} out_lens={:?} total_ms={:.3} ms_per_step={:.3}",
        session.backend_name(),
        steps,
        in_len,
        out_lens,
        elapsed_ms,
        per_step
    );
    Ok(())
}

fn cmd_bench(args: &[String]) -> Result<(), String> {
    if args.is_empty() {
        return Err("bench requires <model.ene>".to_string());
    }
    let model_path = &args[0];
    let iters: usize = parse_flag_value(&args[1..], "--iters")
        .ok_or_else(|| "bench requires --iters <N>".to_string())?
        .parse()
        .map_err(|_| "invalid --iters integer".to_string())?;
    let warmup: usize = parse_flag_value(&args[1..], "--warmup")
        .map(|s| s.parse().map_err(|_| "invalid --warmup integer".to_string()))
        .transpose()?
        .unwrap_or(2);
    let batch: usize = parse_flag_value(&args[1..], "--batch")
        .map(|s| s.parse().map_err(|_| "invalid --batch integer".to_string()))
        .transpose()?
        .unwrap_or(1);
    if batch == 0 {
        return Err("--batch must be >= 1".to_string());
    }
    let verify_batch = args[1..].iter().any(|a| a == "--verify-batch");

    let ene_bytes = fs::read(model_path).map_err(|e| format!("failed to read {model_path}: {e}"))?;
    let mut session = EneSession::from_bytes(&ene_bytes, make_backend())
        .map_err(|e| format!("failed to create EneSession: {e}"))?;

    let in_len = session.input_len(0);
    let out_len = session.output_len(0);
    if batch == 1 && !verify_batch {
        let synth_in: Vec<f32> = (0..in_len)
            .map(|i| 10.0 + 2.0 * (i as f32 * 0.13).sin())
            .collect();

        for _ in 0..warmup {
            session
                .step(&[&synth_in])
                .map_err(|e| format!("warmup failed: {e}"))?;
        }
        let t0 = Instant::now();
        for _ in 0..iters {
            session
                .step(&[&synth_in])
                .map_err(|e| format!("bench step failed: {e}"))?;
        }
        let elapsed_ms = t0.elapsed().as_secs_f64() * 1000.0;
        let ms_per_step = if iters > 0 {
            elapsed_ms / iters as f64
        } else {
            0.0
        };
        println!(
            "backend={} model={} iters={} warmup={} ms_per_step={:.3} arena_bytes={} state_bytes={}",
            session.backend_name(),
            model_path,
            iters,
            warmup,
            ms_per_step,
            session.arena_bytes(),
            session.state_bank_bytes()
        );
        return Ok(());
    }

    let synth_in: Vec<f32> = (0..batch * in_len)
        .map(|i| 10.0 + 2.0 * (i as f32 * 0.13).sin())
        .collect();
    let mut out_buf = vec![0.0_f32; batch * out_len];

    if verify_batch {
        let mut seq_sess = EneSession::from_bytes(&ene_bytes, make_backend())
            .map_err(|e| format!("failed to create verify EneSession: {e}"))?;
        let mut seq_out = vec![0.0_f32; batch * out_len];
        for t in 0..batch {
            seq_sess
                .step(&[&synth_in[t * in_len..(t + 1) * in_len]])
                .map_err(|e| format!("verify seq step {t} failed: {e}"))?;
            seq_out[t * out_len..(t + 1) * out_len].copy_from_slice(seq_sess.output(0));
        }
        session.reset_state();
        session
            .step_batch_branch_major(&synth_in, batch, &mut out_buf)
            .map_err(|e| format!("verify batch failed: {e}"))?;
        let mut max_abs_diff = 0.0_f32;
        let mut bit_diffs = 0usize;
        for (a, b) in out_buf.iter().zip(seq_out.iter()) {
            let d = (a - b).abs();
            if d > max_abs_diff {
                max_abs_diff = d;
            }
            if a.to_bits() != b.to_bits() {
                bit_diffs += 1;
            }
        }
        println!(
            "verify_batch batch={} branch_major={} max_abs_diff={:.3e} bit_diffs={}",
            batch,
            session.is_branch_major(),
            max_abs_diff,
            bit_diffs
        );
        if bit_diffs != 0 {
            return Err(format!(
                "batch parity failed: max_abs_diff={max_abs_diff:.3e} bit_diffs={bit_diffs}"
            ));
        }
    }

    for _ in 0..warmup {
        session
            .step_batch_branch_major(&synth_in, batch, &mut out_buf)
            .map_err(|e| format!("batch warmup failed: {e}"))?;
    }
    let t0 = Instant::now();
    for _ in 0..iters {
        session
            .step_batch_branch_major(&synth_in, batch, &mut out_buf)
            .map_err(|e| format!("batch bench failed: {e}"))?;
    }
    let elapsed_ms = t0.elapsed().as_secs_f64() * 1000.0;
    let ms_per_batch = if iters > 0 {
        elapsed_ms / iters as f64
    } else {
        0.0
    };
    let ms_per_frame = ms_per_batch / batch as f64;
    println!(
        "backend={} model={} iters={} warmup={} batch={} branch_major={} ms_per_batch={:.3} ms_per_step={:.3} arena_bytes={} state_bytes={}",
        session.backend_name(),
        model_path,
        iters,
        warmup,
        batch,
        session.is_branch_major(),
        ms_per_batch,
        ms_per_frame,
        session.arena_bytes(),
        session.state_bank_bytes()
    );
    Ok(())
}

fn read_pcm_i16_le(path: &str) -> Result<Vec<i16>, String> {
    let raw = fs::read(path).map_err(|e| format!("failed to read {path}: {e}"))?;
    if raw.len() % 2 != 0 {
        return Err(format!("{path} size {} is not a multiple of 2 bytes", raw.len()));
    }
    Ok(raw
        .chunks_exact(2)
        .map(|c| i16::from_le_bytes([c[0], c[1]]))
        .collect())
}

fn cmd_pipeline(args: &[String]) -> Result<(), String> {
    let enc_path = parse_flag_value(args, "--encoder")
        .ok_or_else(|| "pipeline requires --encoder <e.ene>".to_string())?;
    let msww_path = parse_flag_value(args, "--msww")
        .ok_or_else(|| "pipeline requires --msww <m.ene>".to_string())?;
    let dvad_path = parse_flag_value(args, "--dvad");
    let sid_path = parse_flag_value(args, "--sid");
    let aed_path = parse_flag_value(args, "--aed");
    let pcm_path = parse_flag_value(args, "--pcm-i16")
        .ok_or_else(|| "pipeline requires --pcm-i16 <raw.pcm>".to_string())?;

    let backend = make_backend();
    let backend_name = backend.name();
    let load_session = |path: &str| -> Result<EneSession<_>, String> {
        let bytes = fs::read(path).map_err(|e| format!("read {path}: {e}"))?;
        EneSession::from_bytes(&bytes, backend.clone())
            .map_err(|e| format!("load {path}: {e}"))
    };
    let enc_sess = load_session(&enc_path)?;
    let msww_sess = load_session(&msww_path)?;
    let dvad_sess = match dvad_path {
        Some(ref p) => Some(load_session(p)?),
        None => None,
    };
    let sid_sess = match sid_path {
        Some(ref p) => Some(load_session(p)?),
        None => None,
    };

    let mut odyssey = OdysseyPipeline::from_sessions(enc_sess, msww_sess, dvad_sess, sid_sess)
        .map_err(|e| format!("OdysseyPipeline init failed: {e}"))?;

    let mut aed = match aed_path {
        Some(p) => {
            let b = fs::read(&p).map_err(|e| format!("read {p}: {e}"))?;
            Some(
                AedPipeline::from_bytes(&b, make_backend(), 6)
                    .map_err(|e| format!("AedPipeline: {e}"))?,
            )
        }
        None => None,
    };

    let pcm = read_pcm_i16_le(&pcm_path)?;
    let t0 = Instant::now();
    let mut aed_peaks = [0.0_f32; AED_NUM_CLASSES];
    let mut aed_batches = 0usize;
    let mut aed_detections = Vec::new();

    let steps = odyssey
        .push_pcm_i16_with_aed_pcm(&pcm, |pcm_hop, lfbe20| {
            if let Some(ref mut aed_pipe) = aed {
                aed_pipe.push_pcm_i16_frame_energy(pcm_hop);
                if let Some(res) = aed_pipe.push_lfbe20(lfbe20, true)? {
                    aed_batches += 1;
                    for c in 0..AED_NUM_CLASSES {
                        if res.max_probs[c] > aed_peaks[c] {
                            aed_peaks[c] = res.max_probs[c];
                        }
                    }
                    for (name, score) in res.detections {
                        aed_detections.push((res.frame_index, name, score));
                    }
                }
            }
            Ok(())
        })
        .map_err(|e| format!("pipeline failed: {e}"))?;
    let elapsed_ms = t0.elapsed().as_secs_f64() * 1000.0;

    let mut peak_spotter = std::collections::BTreeMap::<String, f32>::new();
    let mut kws_detections = Vec::new();
    let mut kws_alignments = Vec::new();
    let mut dvad_peak = 0.0_f32;
    let mut dvad_in_span_steps = 0usize;
    for st in &steps {
        if let Some(dv) = st.dvad_state {
            if dv.speech_prob > dvad_peak {
                dvad_peak = dv.speech_prob;
            }
            if dv.in_span {
                dvad_in_span_steps += 1;
            }
        }
        for sp in &st.spotter_scores {
            let entry = peak_spotter.entry(sp.name.clone()).or_insert(0.0);
            if sp.smoothed_score > *entry {
                *entry = sp.smoothed_score;
            }
            if sp.accepted {
                kws_detections.push((st.step_index, sp.name.clone(), sp.smoothed_score));
                if let Some(al) = sp.alignment {
                    kws_alignments.push((sp.name.clone(), al.start_frame, al.end_frame, al.start_sample, al.end_sample, al.status));
                }
            }
        }
    }

    println!(
        "backend={backend_name} pcm_samples={} odyssey_steps={} elapsed_ms={elapsed_ms:.3} final_state={:?}",
        pcm.len(),
        steps.len(),
        odyssey.machine_state()
    );
    println!("odyssey_peak_scores: {peak_spotter:?}");
    println!("odyssey_detections: {kws_detections:?}");
    if !kws_alignments.is_empty() {
        println!("odyssey_alignments: {kws_alignments:?}");
    }
    if odyssey.dvad_tracker().is_some() {
        let spans = odyssey.dvad_tracker().map_or(0, |t| t.history().len());
        println!("dvad_peak_prob={dvad_peak:.4} dvad_in_span_steps={dvad_in_span_steps} dvad_completed_spans={spans}");
    }
    if let Some(matcher) = odyssey.sid_matcher() {
        println!("sid_ring_len={} sid_profiles={}", matcher.ring_len(), matcher.profiles().len());
    }
    if let Some(ref aed_pipe) = aed {
        let named_peaks: Vec<(&str, f32)> = aed_pipe
            .classes()
            .iter()
            .map(|c| (c.name.as_str(), aed_peaks[c.index]))
            .collect();
        println!("aed_batches={aed_batches} aed_branch_major={} aed_peaks={named_peaks:?}", aed_pipe.is_branch_major());
        println!("aed_detections: {aed_detections:?}");
    }
    Ok(())
}

fn main() -> ExitCode {
    let args: Vec<String> = env::args().skip(1).collect();
    let Some(cmd) = args.first() else {
        print_usage();
        return ExitCode::FAILURE;
    };
    let rest = &args[1..];
    let res = match cmd.as_str() {
        "inspect" => cmd_inspect(rest),
        "run" => cmd_run(rest),
        "bench" => cmd_bench(rest),
        "pipeline" => cmd_pipeline(rest),
        "-h" | "--help" | "help" => {
            print_usage();
            Ok(())
        }
        other => Err(format!("unknown subcommand '{other}'")),
    };
    match res {
        Ok(()) => ExitCode::SUCCESS,
        Err(msg) => {
            eprintln!("error: {msg}");
            ExitCode::FAILURE
        }
    }
}
