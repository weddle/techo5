# Native audio developer build · v1.0.0-dev.1

This optional build links the TECHO5 daemon with the Rust capture processor and ENE listener. It produces a static ARMv7 Linux executable, not an installer or a boot image. Normal upstream `echod` builds are unchanged. The owner build disables automatic firmware updates and the stock update controls; updates are manual over SSH. Keep a recovery copy off the device.

## Build from source

Use a Linux host with Git, Python 3.9+, Go 1.27, Zig 0.15.2 (`zig` on `PATH`), Rust/Cargo 1.100 via rustup, a host C toolchain and `sha256sum` or `shasum`. Use matching toolchain versions and clean checkouts when comparing artifacts. Cargo and Go need access to their public dependencies on a cold cache. No device, model, firmware dump, recording or private source is needed.

From an empty parent directory:

```sh
tag=owner-v1.0.0-dev.1
for repo in techo5 echo-dsp echo-neural-engine-rs; do
    git clone --branch "$tag" --depth 1 "https://github.com/weddle/$repo.git" "$repo"
done
rustup target add armv7-unknown-linux-musleabihf
cd techo5
sh tools/weddle/build.sh crown ../out-crown
sh tools/weddle/build.sh checkers ../out-checkers
sh tools/weddle/build.sh biscuit ../out-biscuit
sh tools/weddle/build.sh radar ../out-radar
```

Choose the line for your board. The output directory must not exist. It will contain `echod` and `SHA256SUMS`; run `(cd ../out-crown && sha256sum -c SHA256SUMS)` for example. The script runs [verify-sources.sh](verify-sources.sh) against the two Git siblings pinned in [audio.rev](audio.rev). It patches a disposable copy of `echod` and builds `echo-platform` with `ene-cabi,armv7-neon`, so the DSP and listener share `libecho_platform.a`. `WEDDLE_VERSION` and `WEDDLE_REVISION` override the daemon's version and revision for image builders.

For hardware-independent regression tests, install `qemu-arm` (Debian: `qemu-user`) and run `WEDDLE_TEST=1 sh tools/weddle/build.sh crown ../test-crown` or substitute another board. This also runs the linked capture pipeline on synthetic audio, render isolation, Stop ownership and dispatch, and listener preferences. Show builds also exercise the spoken wake label. These checks do not measure on-device performance or wake accuracy.

To include a linked PCM replay, set `TECHO5_ENE_FIXTURE_DIR` to the absolute path of an original model directory for the target board with Computer and Stop support when running `WEDDLE_TEST=1`.

## Board selection and models

| Board | Device | Mics | Playback reference | Wake model |
| --- | --- | ---: | --- | --- |
| `crown` | Show 8, first generation | 4 | software | `int16_streaming.onnx` |
| `checkers` | Show 5, first generation, mainline | 2 | software | Odyssey pair |
| `biscuit` | Dot 2 | 7 | hardware loopback | Odyssey pair |
| `radar` | Echo 2 | 7 | software | Odyssey pair |

Supply a complete [original model directory](show-models.md) from hardware you own, only where authorized. The Odyssey pair is `encoder/primed_encoder.int8-streaming.onnx` and `multi-wakeword-wakeworddecoder/odyssey_msww.streaming.fixed.int8.onnx`. Both model families need the matching `pryon.manifest`, configuration and sidecars. No weights are included or downloaded.

`TECHO5_ENE_DIR` points to that directory at launch; the Show owner launcher uses `/usr/share/techo5/owner-ene`. Without a launcher override the daemon looks in `/data/techo5-linux/odyssey`. Restart after changing models. Supported words appear in the wake picker, e.g. **Computer (Native)** (`ene_computer`), separate from stock words. Native Stop requires a Stop-capable model and `TECHO5_ENE_STOP_MODE=native`; the daemon alone defaults to `shadow`, which takes no action.

For a custom launcher set `TECHO5_EXCLUSIVE_ASP` and `TECHO5_EXCLUSIVE_ASP_STRICT` to the exact board name. Select **External** on Biscuit; it follows the saved processor setting. The other boards start in External when strict mode is armed. External then runs in-process. Create `/run/techo5/voice` before startup or set `TECHO5_VOICE_HEALTH` to a writable file. Look for an advancing sample count and `strict-exclusive` in `/run/techo5/voice/health` or the selected file. `strict-silence` means the processor is unavailable and raw audio is not substituted.

## Local images

For Show 6.18, follow the [rootfs prerequisites](../../docs/building.md) and use the matching [kernel and modules](../linux/mt8163/kernel/). For example:

```sh
WEDDLE_NATIVE=1 MODULES_TGZ=/path/to/rootfs-modules-crown.tar.gz KERNEL_IMAGE=/path/to/boot-crown.img \
    bash tools/linux/crown618/build-rootfs.sh /tmp/crown-rootfs.tar.gz
WEDDLE_NATIVE=1 MODULES_TGZ=/path/to/rootfs-modules-checkers.tar.gz KERNEL_IMAGE=/path/to/boot-checkers.img \
    bash tools/linux/checkers618/build-rootfs.sh /tmp/checkers-rootfs.tar.gz
```

Optionally set `WEDDLE_MODELS=/absolute/dir` for a local Show image. The entire directory is copied into the slot. Do not redistribute an image containing your models. Do not set `PREBUILT_DAEMON` with `WEDDLE_NATIVE=1`. For Dot packaging, use [techo5-dot](https://github.com/weddle/techo5-dot/tree/owner-v1.0.0-dev.1); its Biscuit build supplies the hotspot integration via `BISCUIT_HOTSPOT` before the native patch is applied.

## Credits and provenance

* [HuskerMinion and the TECHO5 contributors](https://github.com/HuskerMinion/techo5) maintain the daemon, [External ASP contract](../../docs/external-asp.md), boot stack and [MT8163 kernel port](../linux/mt8163/kernel/README.md). The daemon descends from [Yuri Gelfand's EchoLocal](https://github.com/ygelfand/echolocal). The Crown camera change builds on TECHO5 patches 0052 and 0057 against Linux 6.18.56; it is GPL-2.0-only, not MIT. Binary kernel distribution requires corresponding source.
* [TECHO5 Dot microphone measurements](https://github.com/HuskerMinion/techo5-dot/blob/e842bda8a340029c4b7929188261961d0bfbe79f/docs/microphones.md) and TECHO5's beam coordinate frame informed Biscuit. [LibreEcho](https://github.com/aslater3/LibreEcho), [LibreEcho-UI](https://github.com/aslater3/LibreEcho-UI) and [LibreEcho-Platform](https://github.com/aslater3/LibreEcho-Platform) by aslater3 and contributors provided independent Dot comparison points and Linux work used by the Dot port.
* Echo Refurb Research studied device behavior, including channel order, playback references, mixer and echo processing, and streaming wake engines. Echo Refurb OS supplied prior on-device routing and playback experience. Separate Show 8 research informed the Crown frontend and model selection. The clean-room [DSP](https://github.com/weddle/echo-dsp) and [ENE](https://github.com/weddle/echo-neural-engine-rs) implementations do not require research reports or vendor runtime code and do not claim equivalence to Amazon's audio stack.
* Retain the [license](../../LICENSE), [notices](../../NOTICE) and applicable dependency licenses with redistributed artifacts. This source grants no license to vendor weights, runtime libraries, recordings or firmware.
