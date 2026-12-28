#!/bin/sh
# Host CPU only. No device, network service, recordings or model plans.
set -eu
cd "$(dirname "$0")"
sha256sum -c audio.sha256 >/dev/null
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export CARGO_TARGET_DIR=$work/target
cargo test --locked --manifest-path ene/Cargo.toml --workspace --lib
make -C dsp OUT="$work/dsp" check
cargo build --locked --release --lib
