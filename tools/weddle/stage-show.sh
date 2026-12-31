#!/bin/sh
# Populate the local rootfs overlay, never the tracked source tree.
set -eu
board=$1
overlay=$2
here=$(CDPATH= cd -P "$(dirname "$0")" && pwd)
case $board in
    crown) set -- int16_streaming.onnx ;;
    checkers) set -- encoder/primed_encoder.int8-streaming.onnx \
        multi-wakeword-wakeworddecoder/odyssey_msww.streaming.fixed.int8.onnx ;;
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
[ -n "${WEDDLE_MODELS:-}" ] || exit 0
python3 - "$WEDDLE_MODELS" "$overlay/usr/share/techo5/owner-ene" pryon.manifest pryon.config "$@" <<'PY'
from pathlib import Path
import shutil
import sys

root, dest = map(Path, sys.argv[1:3])
if not root.is_absolute() or root.is_symlink() or not root.is_dir():
    sys.exit(f'Expected an absolute local model directory: {root}')
if dest.resolve().is_relative_to(root.resolve()):
    sys.exit('Keep model inputs separate from the build overlay')
for name in sys.argv[3:]:
    path = root / name
    if not path.is_file() or not path.stat().st_size:
        sys.exit(f'Missing or empty model input: {path}')


# Preserve all relative references, but never import links, special files
# or permissions from the input directory into the image.
def stage(source, target):
    target.mkdir(mode=0o700)
    for path in source.iterdir():
        out = target / path.name
        if path.is_symlink():
            sys.exit(f'Unsupported model link: {path}')
        if path.is_dir():
            stage(path, out)
        elif path.is_file():
            shutil.copyfile(path, out)
            out.chmod(0o400)
        else:
            sys.exit(f'Unsupported model entry: {path}')


dest.parent.mkdir(parents=True, exist_ok=True)
stage(root, dest)
PY
