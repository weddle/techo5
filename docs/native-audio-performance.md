# Listening for “Computer” on the Echo Dot 2, Show 8 and Show 5

**With beamforming on, the audio processor used 35.0% less CPU time on the Dot 2 and 33.3% less on the first-generation Show 8** when I replaced my C echo canceller with the Rust implementation. Both versions ran the same Rust beamformer. That’s a saving during playback, not a comparison against stock TECHO5 or against turning beamforming off.

## Show 5: listening for Computer

I installed a [linked build](../tools/weddle/native/README.md) on a first-generation Echo Show 5 (Checkers) using TECHO5 v1.6.91 and the unchanged 6.18.56 kernel. The [two-mic profile](../tools/weddle/native/checkers.h) uses software playback references and estimates the relative delay between the microphones. It doesn't assume the Dot's circular layout. The **Computer (Odyssey)** entry uses the Dot 2 encoder and spotter, not the Show 5's original Fire OS model.

| Configuration | Quiet daemon CPU (% of one core) | Computer detections | Other phrases triggering a wake |
|---|---:|---:|---:|
| Upstream Computer, openWakeWord at 0.85 | 86.67% | 3/3 | 1/2 |
| Linked DSP with beamforming, Odyssey at 0.60 | 24.49% | 3/3 | 0/2 |

That's **71.7% less daemon CPU with beamforming on**. Both the detector and audio processing changed. This isn't a Rust-versus-C test or a comparison against upstream Alexa. I measured user and system CPU ticks for the daemon alone over one quiet 20-second window per build after the prompts, excluding the GPU helper. The linked build ran first. Home Assistant wasn't connected.

I played the same five synthesized prompts through an external speaker into the actual microphones. Both builds heard “Computer” twice and “Computer, what time is it?” once. Only upstream woke on “Commuter”; neither woke on “Compute the answer”. The trial cutoff was chosen using synthetic replay. Five prompts don't establish a recognition advantage, false wakes per hour or performance over the Show's own music.

## Why cancel echo before combining microphones?

Each microphone hears the speaker through a slightly different path. If I combine the microphones first, changing the beam also changes the echo the canceller has to learn. Instead, [Echo DSP](https://github.com/weddle/echo-dsp) keeps a separate echo estimate for each microphone. It subtracts the predicted playback, aligns the remaining signals by fractions of a sample and combines them into one channel. The beamformer keeps using its last delays while the canceller learns the path. It only updates them when there’s enough evidence of a nearby source, so it’s less likely to follow the speaker itself.

- **Dot 2 (Biscuit):** six microphones around a center microphone, with two hardware playback references. Steering uses the [Dot’s measured ring geometry](https://github.com/HuskerMinion/techo5-dot/blob/e842bda8a340029c4b7929188261961d0bfbe79f/docs/microphones.md).
- **Show 8 (Crown):** four microphones and two software playback references. It estimates delays relative to the first microphone without assuming a Dot-shaped array or claiming to know the Show’s exact microphone positions.

[Upstream TECHO5](https://github.com/HuskerMinion/techo5/blob/v1.6.90/docs/setup.md#L1763-L1781) already offers beamforming. The Dot 2 and Show 8 default to averaging. In the [built-in cancellation path](https://github.com/HuskerMinion/techo5/blob/v1.6.90/echod/internal/hardware/mic/mixer.go#L78-L93), a moving beam on the Dot gives way to a fixed average; the Show 8 uses one microphone for cancellation. This fork keeps the array in use during playback.

The [linked build](../tools/weddle/native/README.md) passes the mono signal directly to the daemon. For “Computer”, [Echo Neural Engine](https://github.com/weddle/echo-neural-engine-rs) runs Odyssey on the Dot 2 and Show 5, or the standalone Show 8 model on Crown. Model plans are supplied locally. Acoustic event detection is off.

## Playback CPU with beamforming enabled

Mean **thread CPU time in microseconds per 20 ms frame**, measured on one physical unit of each model on 28 December 2026. Both columns include conversion, per-microphone cancellation, steering, beamforming and limiting. Lower is better.

| Device | Playback | C canceller | Rust canceller |
|---|---|---:|---:|
| Dot 2 | Mono | 2,595 | 1,737 |
| Dot 2 | Stereo | 4,686 | 3,021 |
| Dot 2 | Correlated stereo | 4,683 | 3,024 |
| Show 8 | Mono | 1,678 | 1,144 |
| Show 8 | Stereo | 3,051 | 2,021 |
| Show 8 | Correlated stereo | 3,051 | 2,022 |

The headline compares the mean of the three scenes per board before rounding to whole microseconds. At 50 frames per second that frees about **7.0 percentage points of one core on the Dot and 4.3 on the Show** during this workload. Both versions skip cancellation when the playback references are silent. Capture, wake inference, display and Home Assistant processing were outside the timer.

Each synthetic scene used two seconds of playback alone, then two with a simulated talker. Both implementations ran in one process on the same core, alternating order each frame and reversing it each pass. We discarded two warm-ups and timed four passes. Both devices used ARMv7 hard-float binaries on Cortex-A53 processors, on Linux 6.18.68 (Dot) and 6.18.56 (Show). Neither implementation exceeded 20 ms in the timed passes.

Across the cancellation replays, including repeat passes and two compiler targets, all 6,912,000 output sample comparisons matched. The production-target speech runs also matched at every detector step. The public [DSP checks](https://github.com/weddle/echo-dsp#build-and-measure) exercise synthetic signals and C/Rust parity, not the device timings above.

## What changed at the daemon and wake detector

These are separate experiments. **Don’t add the percentages.**

- **Dot, helper versus linked DSP:** Moving processing into `echod` removed a round trip to another process every 20 ms. In three 10-second quiet listening windows per build with Home Assistant connected, mean voice CPU went from 19.25% to 18.25% of one core, including the helper where used. That’s 5.2% less, measured before the final Rust optimizations. A native crash can now take down the daemon too.
- **Show, detector only:** On the 6.18.56 build based on TECHO5 v1.6.90, the same six-second synthetic “Computer” clip took 3.629 CPU seconds with TECHO5’s openWakeWord/TFLite detector and 1.195 with Crown ENE, **67.1% less**. Both crossed threshold. The models and scoring rates differ; this compares complete detectors, not Rust against TFLite as languages or runtimes.

## What sounds better?

In a separate moving-source test with independent noise at 10 dB SNR, the processed signal had 8.59 dB less mean squared error on the Dot and 10.84 dB less on the Show than a plain microphone average, relative to the known clean waveform. That measures alignment, gain and noise together. It was not a test of the stock daemon.

The faster implementation didn’t change the audio on these inputs. It also didn’t fix false matches: “Commuter” crossed the raw wake threshold in five of five synthetic voices on the Dot and four of five on the Show. A score crossing isn’t a completed wake. A fair listening comparison still needs real speakers, music, matched false-wake rates and successful commands while playback continues.
