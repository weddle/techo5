# Echo Neural Engine — Rust

Streaming inference and Computer wake-word scoring for the Echo Dot 2 (Biscuit) and first-generation Echo Show 8 (Crown). This is an independent source implementation. It does not contain model plans, weights, calibration, recordings, firmware, vendor runtimes, extraction utilities or a downloadable model catalog.

## Build and test

Use stable Rust on Linux or macOS. The library tests use synthetic inputs; no attached device or plan is needed.

```sh
cargo test --locked --workspace --lib
cargo build --locked --release --workspace
```

The workspace builds `target/release/libecho_neural_engine.a` and `target/release/ene-cli`. The CLI can inspect or benchmark a **trusted, locally supplied** ENE1 plan:

```sh
target/release/ene-cli inspect /path/to/model.ene
target/release/ene-cli bench /path/to/model.ene --warmup 10 --iters 100
```

For a static ARMv7 library on the MT8163, install the Rust `armv7-unknown-linux-musleabihf` target and use `cargo build --locked --release --lib --target armv7-unknown-linux-musleabihf`. The ARMv7 kernel requires NEON. The workspace also provides a scalar reference and AArch64 kernels. Do not equate host timings with on-device performance.

## Integration

[The C API](include/echo_ene.h) accepts 320 mono signed 16-bit samples at 16 kHz per call. `ene_open` takes a local directory and a board flag. It returns null if compatible plans are absent. Serialize calls, use one handle per stream and close it on reset or mute. The front end computes 64 log-mel energies per 10 ms hop. Scores are not assistant triggers; the caller owns the threshold, refractory period and privacy policy.

| Board flag | Local files in the directory | Scoring |
|---|---|---|
| `false` — Biscuit | `odyssey_encoder.ene`, `odyssey_msww.ene` | Eight-hop encoder, smoothed COMPUTER spotter and optional alignment |
| `true` — Crown | `crown_computer.ene` | Six-hop standalone network, class 1 of the wake output |

For Rust integrations the crates under [`crates/`](crates/) expose the ENE1 file parser, packing primitives, inference kernels, front end and session runtime. The runtime also contains experimental acoustic-event processing; the Computer API does not enable AED. Use only compatible, lawfully obtained plans. This is not a generic ONNX or TFLite loader.

## Provenance and licensing

The Rust implementations grew out of Echo Refurb Research's clean-room study of streaming behavior on Echo firmware: frontend scaling, tensor layouts, quantization, recurrent state, timing and output interpretation. Echo Refurb OS provided the early device test environment. The Dot Odyssey and Show 8 standalone Computer interfaces are different; the latter is not a renamed Dot model. Source originates from Echo Neural Engine revision `3aa696066feebedfc96dfefad4162d0fe585593a` and the [public native integration](https://github.com/weddle/techo5/tree/802d52fe3239c6c50a4813f70df2cb6a16349188/tools/weddle/ene), without the private research history. No decompiler listings or original model bytes are included.

[TECHO5](https://github.com/HuskerMinion/techo5), [EchoLocal](https://github.com/ygelfand/echolocal) and [LibreEcho](https://github.com/aslater3/LibreEcho) are platform and comparison references, not sources of neural weights. The [TECHO5 integration branch](https://github.com/weddle/techo5/tree/weddle/tools/weddle) pairs this runtime with [Echo DSP](https://github.com/weddle/echo-dsp); this component has no DSP dependency.

[MIT license](LICENSE). The native adapter depends on [`libc`](https://crates.io/crates/libc/0.2.158) (MIT OR Apache-2.0). Preserve applicable notices when redistributing builds. No license to third-party model data or firmware is implied.
