#!/bin/sh
# Link the prepared daemon with one native archive for both pinned components.
set -eu
usage() {
    echo "usage: $0 biscuit|crown|checkers /absolute/scratch/echod /absolute/output" >&2
    exit 2
}
[ "$#" = 3 ] || usage
board=$1
shift
case $board in
    biscuit) tags=dot,netgo,osusergo ;;
    crown|checkers) tags=netgo,osusergo ;;
    *) usage ;;
esac
for path do
    case $path in /*) ;; *) usage ;; esac
done
src=$1 out=$2
if [ ! -f "$src/.weddle-native" ] || [ "$(cat "$src/.weddle-native")" != "$board" ]; then
    echo "run prepare.sh $board on a fresh copy of echod first" >&2
    exit 1
fi
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
mkdir -p "$out"
target=armv7-unknown-linux-musleabihf
export CARGO_TARGET_DIR="$out/cargo"
cd "$here/.."
unwind=$(rustc --print target-libdir --target "$target")/self-contained/libunwind.a
[ -f "$unwind" ] || { echo "missing Rust target library: $unwind" >&2; exit 1; }
manifest=Cargo.toml
lib=techo5_voice_native
profile="../profiles/$board.h"
if [ "$board" = checkers ]; then
    manifest=dsp/Cargo.toml
    lib=echo_dsp
    profile=checkers.h
fi
RUSTC_WRAPPER="$here/remap-rustc.sh" \
    CARGO_ENCODED_RUSTFLAGS="-Ctarget-cpu=cortex-a15$(printf '\037')-Ctarget-feature=+crt-static" \
    cargo build --manifest-path "$manifest" --locked --lib --release --target "$target"

mic=$src/internal/hardware/mic
cd dsp/asp
cp dsp.h "$mic/"
# The C processing loop calls the Rust beam kernels and echo filter in the
# static library. Only the two board-specific C objects go in the Go package.
export CC='zig cc -target arm-linux-musleabihf -mcpu=cortex_a15'
for unit in dsp profile; do
    $CC -std=c11 -O3 -ffp-contract=off -DOWNER_BEAM -I"$here" "-DBOARD_PROFILE=\"$profile\"" \
        -Decho_init=owner_echo_init -Dcancel_echo=owner_cancel_echo \
        -c "$unit.c" -o "$mic/${unit}_linux_arm.syso"
done

cd "$src"
export GOWORK=off GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=1
export CGO_LDFLAGS="\"-L$CARGO_TARGET_DIR/$target/release\" -l$lib \"$unwind\" -lm"
layout=github.com/HuskerMinion/techo5/echod/internal/layout
flags="-s -w -buildid= -linkmode=external -extldflags=-static"
flags="$flags -X $layout.GitCommit=${WEDDLE_REVISION:-c25c30fe+$board-native}"
if [ -n "${WEDDLE_VERSION:-}" ]; then
    flags="$flags -X $layout.Version=$WEDDLE_VERSION"
fi
go build -mod=readonly -trimpath -buildvcs=false -tags="$tags" -ldflags="$flags" -o "$out/echod" ./cmd/echod
