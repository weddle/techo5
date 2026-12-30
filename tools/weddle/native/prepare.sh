#!/bin/sh
# Work only in a disposable copy of the echod module, not the normal build.
set -eu
usage() {
    echo "usage: $0 biscuit|crown|checkers /absolute/scratch/echod" >&2
    exit 2
}
[ "$#" = 2 ] || usage
case $1 in biscuit|crown|checkers) board=$1 ;; *) usage ;; esac
case $2 in /*) src=$2 ;; *) usage ;; esac
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
cd "$src"
[ -f go.mod ] && [ -f internal/hardware/mic/mic.go ] && [ ! -e .weddle-native ] || {
    echo "expected a fresh echod module: $src" >&2
    exit 1
}
# Checkers has a different wake model format. Keep upstream detection intact.
export GIT_CEILING_DIRECTORIES=$(cd .. && pwd -P)
if [ "$board" = checkers ]; then
    git apply --exclude='internal/feature/detect/*' "$here/linked.patch"
else
    git apply "$here/linked.patch" "$here/$board.patch"
    cp "$here/ene.go.in" internal/feature/detect/ene.go
fi
for unit in linked_dsp exclusive; do
    cp "$here/$unit.go.in" "internal/hardware/mic/$unit.go"
done
if [ "$board" = crown ]; then
    cp "$here/crown.go.in" internal/lib/wake/crown.go
fi
printf '%s\n' "$board" > .weddle-native
