#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
src=$(git rev-parse --show-toplevel)
candidate=${1:-ea2a109adb8877a416ea8e3b68b6bd236d8b049e}
base=3c4377489e31469c2d259f0f5487108f5bd864a3
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
test "$(git -C "$src/lib/WDL" rev-parse HEAD)" = "$(git -C "$src" rev-parse "$base:lib/WDL")"
git -C "$src" show "$base:src/audio.cpp" > "$out/base.cpp"
git -C "$src" show "$base:src/wdl_resample.cpp" > "$out/wdl_resample.cpp"
if [[ "$candidate" == --worktree ]]; then
    cp "$src/src/audio.cpp" "$out/h1.cpp"
else
    git -C "$src" show "$candidate:src/audio.cpp" > "$out/h1.cpp"
fi
flags=(-I"$src/src" -I"$src/lib/WDL/WDL" -DWDL_RESAMPLE_TYPE=float -O2 -std=c++20)
g++ "${flags[@]}" -c "$out/wdl_resample.cpp" -o "$out/wdl.o"
for version in base h1; do
    sed -n '/^#define INPUT_CHANNELS/,/^static OpusEncoder/{ /^static OpusEncoder/!p; }' "$out/$version.cpp" > "$out/audio.inc"
    g++ "${flags[@]}" -I"$out" bench.cpp "$out/wdl.o" -o "$out/$version"
done
python3 measure.py "$out"
