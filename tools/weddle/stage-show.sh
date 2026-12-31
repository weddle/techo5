#!/bin/sh
# Populate the local rootfs overlay, never the tracked source tree.
set -eu
board=$1
overlay=$2
here=$(CDPATH= cd -P "$(dirname "$0")" && pwd)
case $board in
    crown) set -- crown_computer.ene ;;
    checkers) set -- odyssey_encoder.ene odyssey_msww.ene ;;
    *) echo "Unsupported Show profile: $board" >&2; exit 2 ;;
esac
licenses=$overlay/usr/share/licenses/techo5
mkdir -p "$licenses"
for repo in echo-dsp echo-neural-engine-rs; do
    cp "$here/../../../$repo/LICENSE" "$licenses/$repo.LICENSE"
done
runner=$overlay/usr/local/sbin/techo5-run
sh "$here/native/launcher.sh" "$board" < "$runner" > "$runner.native"
cat "$runner.native" > "$runner"
rm "$runner.native"
[ -n "${WEDDLE_PLANS:-}" ] || exit 0
for plan do
    file=$WEDDLE_PLANS/$plan
    if [ ! -f "$file" ] || [ -L "$file" ] || [ "$(head -c 4 "$file")" != ENE1 ]; then
        echo "Expected a local ENE1 plan: $file" >&2
        exit 1
    fi
done
dest=$overlay/usr/share/techo5/owner-ene
mkdir -p "$dest"
chmod 700 "$dest"
for plan do
    install -m 400 "$WEDDLE_PLANS/$plan" "$dest/$plan"
done
