//! Owner capture path. One call per usable microphone, never per sample.
//! The C path owns the echo filter, steering policy, history and gain limiter.
const N: usize = 320;
const MAX_LAG: usize = 8;
const LATENCY: usize = MAX_LAG + 2;
const HISTORY: usize = 2 * LATENCY;

// Positive means b leads the anchor and must be delayed. Use the same
// observation interval at every lag, with both neighbors for the peak fit.
#[no_mangle]
extern "C" fn owner_arrival(a: &[f32; N], b: &[f32; N], limit: i32, confidence: &mut f32) -> f32 {
    let margin = limit as usize + 1;
    let mut scores = [0.0f32; MAX_LAG * 2 + 3];
    let mut peak = 1;
    // First differences are shared by all 7 (Dot) or 19 (Show) shifts.
    // Bound each window once, then walk contiguous pairs in sample order.
    let da: [f32; N - 1] = std::array::from_fn(|i| a[i + 1] - a[i]);
    let db: [f32; N - 1] = std::array::from_fn(|i| b[i + 1] - b[i]);
    let anchor = &da[margin..da.len() - margin];
    let aa: f32 = anchor.iter().map(|u| u * u).sum();
    for j in 0..=2 * margin {
        let start = 2 * margin - j;
        let mut ab = 0.0;
        let mut bb = 0.0;
        for (&u, &v) in anchor.iter().zip(&db[start..start + anchor.len()]) {
            ab += u * v;
            bb += v * v;
        }
        if aa > 1e-9 && bb > 1e-9 {
            scores[j] = ab / (aa * bb).sqrt();
        }
        if j > 0 && j < 2 * margin && scores[j] > scores[peak] {
            peak = j;
        }
    }
    *confidence = scores[peak];
    if scores[margin] >= *confidence - 0.0001 && scores[margin] > 0.999 {
        return 0.0;
    }
    let (l, r) = (scores[peak - 1], scores[peak + 1]);
    let lag = peak as f32 - margin as f32;
    if l > *confidence || r > *confidence {
        return lag;
    }
    let offset = 0.5 * (r - l) / (2.0 * *confidence - l - r + 1e-8);
    (lag + offset).clamp(-limit as f32, limit as f32)
}

// Precompute the four-point Lagrange coefficients once per steering change.
fn delayed(input: &[f32; HISTORY + N], lead: f32) -> impl Iterator<Item = f32> + '_ {
    let t = LATENCY as f32 + lead;
    let whole = t as usize;
    let f = t - whole as f32;
    let start = HISTORY - whole - 2;
    let a = -f * (f - 1.0) * (f - 2.0) / 6.0;
    let b = (f + 1.0) * (f - 1.0) * (f - 2.0) / 2.0;
    let c = (f + 1.0) * f * (f - 2.0) / 2.0;
    let d = (f + 1.0) * f * (f - 1.0) / 6.0;
    input[start..start + N + 3]
        .windows(4)
        .map(move |x| x[3] * a + x[2] * b - x[1] * c + x[0] * d)
}

#[no_mangle]
extern "C" fn owner_beam_add(
    frame: &mut [f32; N],
    input: &[f32; HISTORY + N],
    lead: f32,
    old: f32,
    gain: f32,
) {
    let mut samples = frame.iter_mut().zip(delayed(input, lead));
    if old != lead {
        let fade = samples.by_ref().take(32).zip(delayed(input, old));
        for (i, ((x, cur), prev)) in fade.enumerate() {
            *x += (prev + (cur - prev) * ((i + 1) as f32 / 32.0)) * gain;
        }
    }
    for (x, cur) in samples {
        *x += cur * gain;
    }
}
