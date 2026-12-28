# Echo DSP

In-process speech capture for the second-generation Echo Dot (Biscuit) and first-generation Echo Show 8 (Crown). The C controller handles framing, steering policy, gain and history. Rust performs fractional-delay beamforming and two-reference partitioned NLMS acoustic echo cancellation. No model, vendor library, recording, device or network service is required.

## Build and measure

Use stable Rust, a C11 compiler, `ar` and GNU Make on Linux or macOS. From this directory:

```sh
make BOARD=biscuit
make BOARD=crown
make check
```

Link `build/<board>/libecho_controller.a` before `build/cargo/release/libecho_dsp.a`, followed by `-lm -lpthread -ldl`. See [the C API](asp/dsp.h) and [a complete caller](tests/acoustic/check.c). Choose exactly one profile per executable. Keep one `Dsp` instance per stream, call `dsp_init(&state, &selected)` once, then `dsp_process(&state, input, flags, output)` once per 20 ms. Check the boolean result before using output; call `dsp_reset` on a stream discontinuity. Never run two calls on one state concurrently.

Input is 320 interleaved frames of little-endian signed 24-bit PCM at 16 kHz: microphones first, then two aligned render references. Output is 320 mono signed 16-bit samples (640 bytes). The API takes no lengths: the caller must provide complete buffers. Set `PLAYING` for render activity and `LISTENING` during speech interaction. Hardware privacy control belongs to the caller.

| Profile | Microphones | Reference | Input bytes | Steering |
|---|---:|---|---:|---|
| Biscuit | 7 | Hardware loopback | 8640 | Six on a 36 mm ring, center anchor |
| Crown | 4 | Software playback | 5760 | Relative delays from microphone 0, not surveyed bearings |

`make check` runs the deterministic acoustic benchmark on both arrays, including source direction, playback rejection, double talk, clipping, reference loss and path changes. It then replays 708 frames per board through Rust and the [C reference](asp/echo.c), comparing output bytes and adaptive state after each operation. Those checks measure synthetic conditions and implementation parity, not real-room wake accuracy or superiority over another product. Do not enable fast-math or floating-point contraction for the parity build.

## Origins

[Published integration](https://github.com/weddle/techo5/tree/802d52fe3239c6c50a4813f70df2cb6a16349188/tools/weddle/dsp) → standalone component. Echo Refurb Research studied Echo firmware behavior, mixer routing and the capture/reference relationship. Echo Refurb OS provided on-device experience. This is an independent implementation, not a distribution of firmware code, decompiler output, factory calibration or vendor coefficients.

The Biscuit coordinate convention follows [TECHO5 Dot microphone measurements](https://github.com/HuskerMinion/techo5-dot/blob/e842bda8a340029c4b7929188261961d0bfbe79f/docs/microphones.md). Thanks to [HuskerMinion and TECHO5 contributors](https://github.com/HuskerMinion/techo5), [EchoLocal](https://github.com/ygelfand/echolocal) and [LibreEcho](https://github.com/aslater3/LibreEcho) for the platform, prior work and comparison points. This library does not include their kernels. The [TECHO5 fork](https://github.com/weddle/techo5/tree/weddle/tools/weddle) owns device integration; [Echo Neural Engine](https://github.com/weddle/echo-neural-engine-rs) handles wake inference separately.

[MIT license](LICENSE). No rights to third-party firmware or model data are granted.
