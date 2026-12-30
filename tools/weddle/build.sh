#!/bin/sh
# Build a native ARMv7 daemon without changing the upstream Go checkout.
set -eu
case ${1-} in biscuit|crown|checkers) board=$1 ;; *) echo 'usage: build.sh biscuit|crown|checkers NEW_OUTPUT_DIRECTORY' >&2; exit 2 ;; esac
[ $# = 2 ] || exit 2
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
checksum() {
    if command -v sha256sum >/dev/null; then sha256sum "$@"; else shasum -a 256 "$@"; fi
}
(cd "$here" && checksum -c audio.sha256 >/dev/null)
mkdir "$2"
out=$(cd "$2" && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cp -R "$root/echod" "$work/echod"
# Dot's portal is maintained alongside its kernel and hostapd packaging.
if [ -n "${BISCUIT_HOTSPOT:-}" ]; then
    [ "$board" = biscuit ] || { echo 'Dot hotspot requested on a Show' >&2; exit 2; }
    sh "$BISCUIT_HOTSPOT/apply.sh" "$work/echod"
fi
if [ -z "${WEDDLE_REVISION:-}" ]; then
    WEDDLE_REVISION=$(git -C "$root" rev-parse --short=12 HEAD)
fi
export WEDDLE_REVISION GOWORK=off
sh "$here/native/prepare.sh" "$board" "$work/echod"
sh "$here/native/build.sh" "$board" "$work/echod" "$out"
(cd "$out" && checksum echod > SHA256SUMS)
