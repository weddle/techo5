#!/bin/sh
# Work on a disposable module so the normal TECHO5 build stays independent.
set -eu
usage() {
    echo "usage: $0 crown|checkers|biscuit|radar NEW_OUTPUT_DIRECTORY" >&2
    exit 2
}
[ "$#" = 2 ] || usage
board=$1
case $board in
    crown|checkers) tags=netgo,osusergo ;;
    biscuit|radar) tags=dot,netgo,osusergo ;;
    *) usage ;;
esac
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
root=$(cd "$here/../.." && pwd -P)
native=$here/native
platform=$root/../echo-dsp/crates/echo-platform
sh "$here/verify-sources.sh"
mkdir -- "$2"
out=$(CDPATH= cd -- "$2" && pwd -P)
work=$(mktemp -d)
work=$(cd "$work" && pwd -P)
trap 'rm -rf "$work"' EXIT
export GOWORK=off GIT_CEILING_DIRECTORIES="$work"
cp -R "$root/echod" "$work/echod"
if [ -n "${BISCUIT_HOTSPOT:-}" ]; then
    [ "$board" = biscuit ] || { echo 'Biscuit hotspot requires biscuit' >&2; exit 2; }
    sh "$BISCUIT_HOTSPOT/apply.sh" "$work/echod"
fi
cd "$work/echod"
git apply "$native/linked.patch"
mic=internal/hardware/mic
detect=internal/feature/detect
for unit in exclusive linked_dsp linked_dsp_test show_render_test geometry_show_test; do
    cp "$native/$unit.go.in" "$mic/$unit.go"
done
for unit in ene ene_stop ene_stop_test ene_render_test ene_test; do
    cp "$native/$unit.go.in" "$detect/$unit.go"
done
cp "$native/odyssey_welcome_test.go.in" internal/feature/display/odyssey_welcome_test.go
cp "$platform/include/echo_platform.h" "$mic/"
cp "$platform/include/echo_platform.h" "$platform/include/echo_listener_v2.h" "$detect/"
row=$(awk -F '\t' -v b="$board" '$1 == b && NF == 10 { print; n++ } END { exit n != 1 }' "$native/targets.tsv")
IFS="$(printf '\t')" read -r target profile family mics ref mainline paired opt_in quiet playing <<EOF
$row
EOF
cp "$platform/profiles/$profile" "$mic/capture_profile.json"
cat > "$mic/linked_target.go" <<EOF
package mic

const (
    LinkedTarget = "$target"
    linkedTargetMics = $mics
    linkedReferenceMode = "$ref"
    linkedNeedsMainline = $mainline
    LinkedPaired = $paired
    LinkedPairedOptIn = $opt_in
    LinkedWakeQuiet = $quiet
    LinkedWakePlaying = $playing
    LinkedModelFamily = "$family"
    LinkedDefaultWord = "computer"
)
EOF
python3 "$here/update_policy.py" overlay . "$work/policy"

# One Rust runtime and one static archive for capture and listener on every board.
triple=armv7-unknown-linux-musleabihf
unwind=$(rustc --print target-libdir --target "$triple")/self-contained/libunwind.a
[ -f "$unwind" ] || { echo "missing Rust target library: $unwind" >&2; exit 1; }
sep=$(printf '\037')
archive=$work/cargo/$triple/release
RUSTC_WRAPPER="$native/remap-rustc.sh" \
    CARGO_TARGET_DIR="$work/cargo" \
    CARGO_ENCODED_RUSTFLAGS="-Ctarget-cpu=cortex-a15${sep}-Ctarget-feature=+crt-static${sep}-Clink-self-contained=no" \
    cargo build --locked --release --lib --target "$triple" \
        --manifest-path "$platform/Cargo.toml" --features ene-cabi,armv7-neon
export CC='zig cc -target arm-linux-musleabihf -mcpu=cortex_a15'
export GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=1
export CGO_LDFLAGS="\"-L$archive\" -lecho_platform \"$unwind\" -lm"
layout=github.com/HuskerMinion/techo5/echod/internal/layout
flags='-s -w -buildid= -linkmode=external -extldflags=-static'
flags="$flags -X $layout.GitCommit=${WEDDLE_REVISION:-owner-v1.0.0-dev.1+$board}"
flags="$flags -X $layout.Version=${WEDDLE_VERSION:-v1.0.0-dev.1}"
go build -overlay="$work/policy/overlay.json" -mod=readonly -trimpath -buildvcs=false \
    -tags="$tags" -ldflags="$flags" -o "$out/echod" ./cmd/echod
python3 "$here/update_policy.py" verify "$out/echod"

if [ "${WEDDLE_TEST:-0}" = 1 ]; then
    test_package() {
        go test -mod=readonly -trimpath -buildvcs=false -tags="$tags" -ldflags="$flags" \
            -exec=qemu-arm -count=1 -run "$2" "./internal/$1"
    }
    test_package hardware/mic '^Test(LinkedDSPCapturePipeline|ShowRenderIsolation)$'
    test_package feature/detect '^Test(NativeStopProductionDispatchAndRegression|NativeStopOwnershipGatingAndUnsupportedRejection|OwnSound|ListenerV2|LinkedFixturePCMToENEReplay)'
    case $board in crown|checkers) test_package feature/display '^TestOdysseyWelcome$' ;; esac
fi
cd "$out"
if command -v sha256sum >/dev/null; then sha256sum echod; else shasum -a 256 echod; fi > SHA256SUMS
