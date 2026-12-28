#!/bin/sh
# Work only in a disposable copy of the echod module, not the normal build.
set -eu
usage() {
    echo "usage: $0 biscuit|crown /absolute/scratch/echod" >&2
    exit 2
}
[ "$#" = 2 ] || usage
case $1 in biscuit|crown) board=$1 ;; *) usage ;; esac
case $2 in /*) src=$2 ;; *) usage ;; esac
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
cd "$src"
[ -f go.mod ] && [ -f internal/hardware/mic/mic.go ] && [ ! -e .weddle-native ] || {
    echo "expected a fresh echod module: $src" >&2
    exit 1
}
# Ignore any enclosing repository. Both patches are applied as one operation.
GIT_CEILING_DIRECTORIES=$(cd .. && pwd -P) git apply "$here/linked.patch" "$here/$board.patch"
for unit in linked_dsp exclusive; do
    cp "$here/$unit.go.in" "internal/hardware/mic/$unit.go"
done
cp "$here/ene.go.in" internal/feature/detect/ene.go
if [ "$board" = crown ]; then
    cp "$here/crown.go.in" internal/lib/wake/crown.go
fi
printf '%s\n' "$board" > .weddle-native
