#!/bin/sh
# Host-only verification. No model files or ARM toolchain required.
set -eu
cd "$(dirname "$0")"
sh ./verify-sources.sh
cd ../../..
cargo test --locked --manifest-path echo-neural-engine-rs/Cargo.toml --workspace
cargo test --locked --manifest-path echo-dsp/crates/echo-dsp/Cargo.toml
cargo test --locked --manifest-path echo-dsp/crates/echo-platform/Cargo.toml
cargo build --locked --release --lib --manifest-path echo-dsp/crates/echo-platform/Cargo.toml --features ene-cabi
