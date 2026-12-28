#!/bin/sh
# Host CPU only. No device, network service, recordings or model plans.
set -eu
cd "$(dirname "$0")"
sha256sum -c audio.sha256 >/dev/null
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export CARGO_TARGET_DIR=$work/target
cargo test --locked --manifest-path ene/Cargo.toml --workspace --lib
cargo rustc --locked --manifest-path ene/Cargo.toml --lib --release --crate-type staticlib
cd dsp/asp
build() { "${CC:-cc}" -std=c11 -O3 -ffp-contract=off -I. "$@"; }
build -c echo.c -o "$work/echo.o"
build -DOWNER_BEAM -c dsp.c -o "$work/c.o"
build -DOWNER_BEAM -Ddsp_init=rust_init -Ddsp_reset=rust_reset -Ddsp_process=rust_process \
    -Decho_init=owner_echo_init -Dcancel_echo=owner_cancel_echo -c dsp.c -o "$work/rust.o"
for board in biscuit crown; do
    build "-DBOARD_PROFILE=\"../profiles/$board.h\"" profile.c ../tests/acoustic/aec_parity.c \
        "$work/echo.o" "$work/c.o" "$work/rust.o" "$work/target/release/libtecho5_wake_ene.a" \
        -lm -lpthread -ldl -o "$work/$board"
    "$work/$board"
done
