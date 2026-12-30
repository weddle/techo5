# Linked voice processing

For **Biscuit (Echo Dot 2)**, **Crown (Echo Show 8, first generation)** and **Checkers (Echo Show 5, first generation)**. Checkers targets 6.18 with two microphones, two software references and an optional Odyssey Computer backend.
These scripts change a disposable copy of `echod`, not the upstream build.
Use a separate source copy and output directory per board. Apply any platform
changes (such as the Dot hotspot) before preparation.

```sh
# Run from this directory with absolute paths. Use crown for the Show.
board=biscuit
./prepare.sh "$board" /tmp/source/echod
./build.sh "$board" /tmp/source/echod /tmp/output
file /tmp/output/echod
```

The build needs Git, Go matching `echod/go.mod`, Zig, and Rust with the
`armv7-unknown-linux-musleabihf` target. Both components are pinned in
[components.lock](../components.lock) and linked into one native archive.
The result should be a static 32-bit ARM ELF. `WEDDLE_REVISION` and
`WEDDLE_VERSION` set the reported revision and version; the default version
is upstream's development version. **Do not accept stock OTA updates on this
build**: a stock image can replace the custom daemon and platform changes.

## Selection and checks

* Before launch, put the exact board name (`biscuit`, `crown` or `checkers`, **no newline**)
  in both `board` and `strict` under `/run/techo5/voice/`. These markers are
  volatile. For DSP alone, `TECHO5_EXCLUSIVE_ASP` and
  `TECHO5_EXCLUSIVE_ASP_STRICT` can supply the same values instead.
* **External** selects the linked processor, not an `external-asp` process.
  Biscuit follows the saved processor selection; select External explicitly.
  Both Shows start in External when armed for strict mode, without rewriting
  settings. Selecting Built-in later leaves strict processing.
* Check the startup message `Biscuit DSP linked in-process` or `Crown DSP
  linked in-process` and advancing sample counts with `strict-exclusive` in
  `/run/techo5/voice/health`. While waiting for valid audio, `strict-silence`
  means no stock or raw fallback. Validate mute and recovery, speech during
  playback, and wake recognition on the intended hardware. A native crash or
  stall can affect the daemon itself; there is no helper-process timeout.

## Optional Computer wake word

Supply your own compatible ENE plans as regular files in
`/data/techo5-linux/odyssey/` before selecting the word. No plans are built
or downloaded here. A missing or invalid plan fails the native word load.

* **Biscuit and Checkers 6.18:** `odyssey_encoder.ene` and `odyssey_msww.ene`
  with the COMPUTER spotter. Choose **Computer (Odyssey)** (`ene_computer`)
  alone for native-only detection. The provisional Checkers threshold is
  0.60; Biscuit keeps 0.06. The stock Computer entry remains separate.
* **Crown:** `crown_computer.ene` (US Computer, class 1). In addition to the
  two marker files, put `crown` without a newline in `native` in the same
  volatile directory before launch. Choose the image's original **Computer**
  (`computer`); uploads and replacements do not opt in. Look for engine
  `crown_computer`. Remove `native` and restart to restore stock detection.

Check for `wake word ready` with the expected ID. The native scores use fixed
thresholds rather than the stock sensitivity slider.
