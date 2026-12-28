# Native audio — experimental fork builds

The `weddle` branch carries the Crown 6.18 fixes together. Ordinary upstream daemon builds do not link the optional audio processor. The separate native target links the C array controller, Rust fractional-delay beamforming and two-reference echo canceller, and Rust ENE Computer backend into a single ARMv7 daemon. No daemon download, private checkout, device access or `.ene` file is required to build. No boot image, model, private calibration, or signing key is supplied here.

From the repository root, using Go 1.27, Zig 0.15.2, Rust 1.100 with `rustup target add armv7-unknown-linux-musleabihf`, Python 3, a host C compiler, Git and `sha256sum`:

```sh
cargo fetch --locked --manifest-path tools/weddle/ene/Cargo.toml
(cd echod && go mod download)
sh tools/weddle/check-audio.sh
sh tools/weddle/build.sh crown /tmp/crown-audio
sh tools/weddle/build.sh biscuit /tmp/dot-audio
```

Use new output directories. Each contains `echod` and its checksum. For Dot 2 hotspot support and the matching kernel, build instead from [techo5-dot's weddle branch](https://github.com/weddle/techo5-dot/tree/weddle/tools/weddle). The Dot integration pins this fork by commit. No change to the default release workflow or installer is required.

For a Crown build with the upstream [kernel recipe](../linux/mt8163/kernel/) and its matching modules, supply the normal [rootfs prerequisites](../../docs/building.md), then run:

```sh
WEDDLE_NATIVE=1 MODULES_TGZ=/path/to/rootfs-modules-crown.tar.gz KERNEL_IMAGE=/path/to/boot-crown.img \
    bash tools/linux/crown618/build-rootfs.sh /tmp/crown-rootfs.tar.gz
```

This is a **local source build**, not an attested release. It does not accept `PREBUILT_DAEMON`, change upstream signature checks, or install anything. Do not mix a personal deployment with upstream automatic updates. Keep verified off-device recovery material. A successful build does not qualify a boot or physical camera privacy behavior. These scripts do not change your device settings or provision models.

## Credits and provenance

* **Platform:** [HuskerMinion and the TECHO5 contributors](https://github.com/HuskerMinion/techo5/tree/c25c30fe3b9a34d2e8ec4139e65a5ddca111212d) maintain the daemon, [External ASP contract](../../docs/external-asp.md), boot stack and [MT8163 kernel port and its provenance](../linux/mt8163/kernel/README.md). The daemon descends from [Yuri Gelfand's EchoLocal](https://github.com/ygelfand/echolocal). See [NOTICE](../../NOTICE) for the retained terms. This fork's camera change builds on TECHO5 patches 0052 and 0057 against [Linux 6.18.56](https://git.kernel.org/pub/scm/linux/kernel/git/stable/linux.git/tag/?h=v6.18.56). The patch is GPL-2.0-only, not MIT. Binary kernel distribution requires corresponding source.
* **Array and platform references:** [TECHO5 Dot microphone measurements](https://github.com/HuskerMinion/techo5-dot/blob/e842bda8a340029c4b7929188261961d0bfbe79f/docs/microphones.md) and TECHO5's beam coordinate frame inform the Biscuit profile. [LibreEcho](https://github.com/aslater3/LibreEcho/releases/tag/radar-puffin-v0.14.7), [LibreEcho-UI](https://github.com/aslater3/LibreEcho-UI) and [LibreEcho-Platform](https://github.com/aslater3/LibreEcho-Platform) by aslater3 and contributors provided independent Dot comparison points. The [Dot port](https://github.com/weddle/techo5-dot/tree/weddle/tools/biscuit618) also adapts their Linux work. That is separate from the Crown kernel and the audio algorithms here.
* **Clean-room work:** Echo Refurb Research examined the behavior of Echo firmware, including capture channel order, playback references, mixer and echo processing, and the streaming Computer wake engines. The Dot work informed the independent C DSP and Rust inference implementation. Echo Refurb OS supplied prior on-device routing and playback experience. On Crown, separate Show 8 firmware analysis informed the model frontend and plan selection. The four-channel beamformer estimates relative delays; it does **not** claim measured microphone bearings or reuse a vendor coefficient table. The research reports and original firmware are not build inputs. The independent implementation is not a claim of equivalence to Amazon's entire audio stack.
* **Distribution boundary:** This is source, not a binary release. The native code uses the Rust [`libc` crate](https://crates.io/crates/libc/0.2.158) (MIT OR Apache-2.0) and TECHO5's Go dependencies. Keep their applicable notices, the project licenses and corresponding source obligations with any redistributed artifacts. No license to vendor model weights, runtime libraries, recordings or firmware is granted by this fork.

## Source pins and runtime

`audio.sha256` pins every source input under `dsp` and `ene` used by these scripts. The `dsp` C controller, two flat-gain profiles, Rust kernels, frontend and synthetic parity case are from the EchoRefurb voice work at `a64e7a9b769613927b838aa401ee1bd5e05a7034`. `ene/crates` is a source snapshot of the four Echo Neural Engine library crates at `3aa696066feebedfc96dfefad4162d0fe585593a`. The native-only adapter retains the streaming backend, not the network add-on or model conversion tooling. These MIT sources are included in-tree; source identities are provenance, not fetch URLs. See [license](../../LICENSE) and [notices](../../NOTICE). Keep the lock and snapshots in the same commit when updating. Never add firmware, weights or recorded audio to the lock.

Biscuit expects seven microphones and two hardware references. Crown expects four microphones and two software references. Both take packed 24-bit samples at 16 kHz and produce one 320-sample mono block every 20 ms. The strict linked path requires the correct detected board and array. Use only trusted, locally supplied plans under `/data/techo5-linux/odyssey`: `odyssey_encoder.ene` and `odyssey_msww.ene` for Biscuit or `crown_computer.ene` for Crown. No alternative weights are fetched. See [native integration](native/) for activation and checks. The parity replay compares against this project's C implementation, not upstream audio quality.
