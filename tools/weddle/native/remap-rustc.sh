#!/bin/sh
# Prevent panic locations in local dependencies from exposing build paths.
set -eu
if [ -n "${CARGO_MANIFEST_DIR:-}" ]; then
    set -- "$@" "--remap-path-prefix=$CARGO_MANIFEST_DIR=/src/$CARGO_PKG_NAME"
fi
exec "$@"
