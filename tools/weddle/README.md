# Native audio — experimental fork builds

The `weddle` branch carries the Crown 6.18 fixes together. Ordinary upstream daemon builds do not link the optional audio processor. The separate native target links the C array controller, Rust fractional-delay beamforming and two-reference echo canceller, and Rust ENE Computer backend into a single ARMv7 daemon. No daemon download, private checkout, device access or `.ene` file is required to build. No boot image, model, private calibration, or signing key is supplied here.

From the repository root, using Go 1.27, Zig 0.15.2, Rust 1.100 with `rustup target add armv7-unknown-linux-musleabihf`, Python 3, a host C compiler, Git and `sha256sum`:

```sh
cargo fetch --locked --manifest-path tools/weddle/Cargo.toml
(cd echod && go mod download)
sh tools/weddle/check-audio.sh
sh tools/weddle/build.sh crown /tmp/crown-audio
sh tools/weddle/build.sh checkers /tmp/checkers-audio
sh tools/weddle/build.sh biscuit /tmp/dot-audio
```

Use new output directories. Each contains `echod` and its checksum. For Dot 2 hotspot support and the matching kernel, build instead from [techo5-dot's weddle branch](https://github.com/weddle/techo5-dot/tree/weddle/tools/weddle). The Dot integration pins this fork by commit. No change to the default release workflow or installer is required.

Checkers (Echo Show 5 first generation) builds the two-mic DSP with TECHO5's software playback references and optional [Computer (Odyssey)](native/README.md#optional-computer-wake-word). This uses the Dot 2 plan format, not the Show 5's original Kaldi network. No plans ship here. [Live microphone tests](../../docs/native-audio-performance.md#show-5-listening-for-computer) covered one unit on Linux 6.18.56, not a full Home Assistant conversation.

For a Show build with the upstream [kernel recipe](../linux/mt8163/kernel/) and its matching modules, supply the normal [rootfs prerequisites](../../docs/building.md), then choose the matching pair:

```sh
WEDDLE_NATIVE=1 MODULES_TGZ=/path/to/rootfs-modules-crown.tar.gz KERNEL_IMAGE=/path/to/boot-crown.img \
    bash tools/linux/crown618/build-rootfs.sh /tmp/crown-rootfs.tar.gz
WEDDLE_NATIVE=1 MODULES_TGZ=/path/to/rootfs-modules-checkers.tar.gz KERNEL_IMAGE=/path/to/boot-checkers.img \
    bash tools/linux/checkers618/build-rootfs.sh /tmp/checkers-rootfs.tar.gz
```

This is a **local source build**, not an attested release. It does not accept `PREBUILT_DAEMON`, change upstream signature checks, or install anything. Do not mix a personal deployment with upstream automatic updates. Keep verified off-device recovery material. A successful build does not qualify a boot or physical camera privacy behavior. These scripts do not change your device settings or provision models.

## Credits and provenance

* **Platform:** [HuskerMinion and the TECHO5 contributors](https://github.com/HuskerMinion/techo5/tree/c25c30fe3b9a34d2e8ec4139e65a5ddca111212d) maintain the daemon, [External ASP contract](../../docs/external-asp.md), boot stack and [MT8163 kernel port and its provenance](../linux/mt8163/kernel/README.md). The daemon descends from [Yuri Gelfand's EchoLocal](https://github.com/ygelfand/echolocal). See [NOTICE](../../NOTICE) for the retained terms. This fork's camera change builds on TECHO5 patches 0052 and 0057 against [Linux 6.18.56](https://git.kernel.org/pub/scm/linux/kernel/git/stable/linux.git/tag/?h=v6.18.56). The patch is GPL-2.0-only, not MIT. Binary kernel distribution requires corresponding source.
* **Array and platform references:** [TECHO5 Dot microphone measurements](https://github.com/HuskerMinion/techo5-dot/blob/e842bda8a340029c4b7929188261961d0bfbe79f/docs/microphones.md) and TECHO5's beam coordinate frame inform the Biscuit profile. [LibreEcho](https://github.com/aslater3/LibreEcho/releases/tag/radar-puffin-v0.14.7), [LibreEcho-UI](https://github.com/aslater3/LibreEcho-UI) and [LibreEcho-Platform](https://github.com/aslater3/LibreEcho-Platform) by aslater3 and contributors provided independent Dot comparison points. The [Dot port](https://github.com/weddle/techo5-dot/tree/weddle/tools/biscuit618) also adapts their Linux work. That is separate from the Crown kernel and the audio algorithms here.
* **Clean-room work:** Echo Refurb Research examined the behavior of Echo firmware, including capture channel order, playback references, mixer and echo processing, and the streaming Computer wake engines. The Dot work informed the independent C DSP and Rust inference implementation. Echo Refurb OS supplied prior on-device routing and playback experience. On Crown, separate Show 8 firmware analysis informed the model frontend and plan selection. The four-channel beamformer estimates relative delays; it does **not** claim measured microphone bearings or reuse a vendor coefficient table. The research reports and original firmware are not build inputs. The independent implementation is not a claim of equivalence to Amazon's entire audio stack.
* **Distribution boundary:** This is source, not a binary release. The native code uses the Rust [`libc` crate](https://crates.io/crates/libc/0.2.158) (MIT OR Apache-2.0) and TECHO5's Go dependencies. Keep their applicable notices, the project licenses and corresponding source obligations with any redistributed artifacts. No license to vendor model weights, runtime libraries, recordings or firmware is granted by this fork.

## Source pins and runtime

The upstream components for this fork are [echo-dsp](https://github.com/weddle/echo-dsp) (array controller, beamforming, echo cancellation and acoustic benchmarks) and [echo-neural-engine-rs](https://github.com/weddle/echo-neural-engine-rs) (ENE1 runtime, CLI and Computer inference). Make component changes there, not in the vendored directories. [components.lock](components.lock) pins public Git commits. Complete source snapshots are checked in so `git archive` builds and offline builders with warm dependency caches need no submodule or GitHub access. [Cargo.toml](Cargo.toml) links both into one static library. See [license](../../LICENSE) and [notices](../../NOTICE).

For maintainers with Python 3.11+, Git and Internet access:

```sh
# Compare both snapshots and their checksum manifest with the pinned Git objects.
python3 tools/weddle/components.py
# After editing components.lock to select reviewed commits, refresh clean trees:
python3 tools/weddle/components.py --refresh
cargo generate-lockfile --manifest-path tools/weddle/Cargo.toml --offline
sh tools/weddle/check-audio.sh
```

`--refresh` refuses edited, untracked or ignored files in either snapshot. Use external build directories. Review dependency changes and commit both locks, `audio.sha256` and the snapshots together. Rebuild both boards and advance `tools/weddle/techo5.rev` in the Dot fork to that integration commit. Do not add firmware, weights or recordings.

Biscuit expects seven microphones and two hardware references. Crown expects four microphones and two software references. Both take packed 24-bit samples at 16 kHz and produce one 320-sample mono block every 20 ms. The strict linked path requires the correct detected board and array. Use only trusted, locally supplied plans under `/data/techo5-linux/odyssey`: `odyssey_encoder.ene` and `odyssey_msww.ene` for Biscuit or `crown_computer.ene` for Crown. No alternative weights are fetched. See [native integration](native/) for activation and checks. The parity replay compares against this project's C implementation, not upstream audio quality.
