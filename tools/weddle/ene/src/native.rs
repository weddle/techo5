//! Linked only by the owner daemon. No add-on sockets, workers or packet queue.
use super::{
    features::{Frontend, HOP, WINDOW},
    load, Decoder,
};
use std::{ffi::CStr, os::raw::c_char, path::Path, ptr};

const SAMPLES: usize = 320;

pub struct Native {
    decoder: Box<dyn Decoder>,
    frontend: Frontend,
    pcm: [i16; WINDOW],
    used: usize,
    samples: u64,
}

// The caller owns one handle per backend and serializes access with the engine lock.
#[no_mangle]
unsafe extern "C" fn ene_open(directory: *const c_char, crown: bool) -> *mut Native {
    let Ok(path) = CStr::from_ptr(directory).to_str() else {
        return ptr::null_mut();
    };
    let Ok(decoder) = load(crown, Path::new(path)) else {
        return ptr::null_mut();
    };
    Box::into_raw(Box::new(Native {
        decoder,
        frontend: Frontend::default(),
        pcm: [0; WINDOW],
        used: 0,
        samples: 0,
    }))
}

#[no_mangle]
unsafe extern "C" fn ene_close(handle: *mut Native) {
    drop(Box::from_raw(handle));
}

// Consume one 20 ms mono block, borrowing Go memory only during this call.
// -1: no new score, -2: discard the backend. A valid score is in [0,1].
#[no_mangle]
unsafe extern "C" fn ene_feed(handle: *mut Native, data: *const i16, lag: *mut i32) -> f32 {
    let s = &mut *handle;
    let mut input = std::slice::from_raw_parts(data, SAMPLES);
    s.samples += SAMPLES as u64;
    let mut score = -1.;
    *lag = -1;
    while !input.is_empty() {
        let n = input.len().min(WINDOW - s.used);
        s.pcm[s.used..s.used + n].copy_from_slice(&input[..n]);
        input = &input[n..];
        s.used += n;
        if s.used == WINDOW {
            let features = s.frontend.extract(&s.pcm);
            s.pcm.copy_within(HOP.., 0);
            s.used -= HOP;
            match s.decoder.step(&features) {
                Ok(None) => continue,
                Ok(Some(p)) if (0.0..=1.0).contains(&p.score) => {
                    score = p.score;
                    if let Some((start, end)) = p.alignment {
                        let horizon = s.samples - input.len() as u64;
                        if start < end && end <= horizon && horizon - start <= 32000 {
                            *lag = (s.samples - end) as i32;
                        }
                    }
                }
                _ => return -2.,
            }
        }
    }
    score
}
