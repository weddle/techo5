#!/bin/sh
# The Rust manifests use sibling paths. Check both before invoking Cargo.
set -eu
here=$(CDPATH= cd -P "$(dirname "$0")" && pwd)
for repo in echo-dsp echo-neural-engine-rs; do
    dir=$here/../../../$repo
    want=$(awk -v repo="$repo" '$1 == repo {print $2}' "$here/audio.rev")
    if [ ! -e "$dir/.git" ] || [ "$(git -C "$dir" rev-parse HEAD)" != "$want" ]; then
        echo "Expected a sibling checkout of https://github.com/weddle/$repo at $want" >&2
        exit 1
    fi
    changes=$(git -C "$dir" status --porcelain --untracked-files=normal)
    if [ -n "$changes" ]; then
        echo "Uncommitted changes in $repo; build from a clean checkout" >&2
        exit 1
    fi
done
