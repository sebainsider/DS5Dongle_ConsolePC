#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
# Use the checkout's Opus sources, compiled for the host, never the ARM archive.
if [[ -z "${OPUS_HOST_LIB:-}" ]]; then
    cmake -S lib/opus -B "$out/opus" -DCMAKE_BUILD_TYPE=Release \
        -DOPUS_BUILD_TESTING=OFF -DOPUS_BUILD_PROGRAMS=OFF >/dev/null
    cmake --build "$out/opus" --target opus --parallel 4 >/dev/null
    OPUS_HOST_LIB="$out/opus/libopus.a"
fi
sed -n '/^#define INPUT_CHANNELS/,/^\/\/ Mic path:/{ /^\/\/ Mic path:/!p; }' src/audio.cpp > "$out/audio.inc"
g++ -std=c++20 -O2 -DWDL_RESAMPLE_TYPE=float -I"$out" -Ilib/WDL/WDL -Ilib/opus/include \
    tools/haptics-bench/transitions.cpp src/wdl_resample.cpp "$OPUS_HOST_LIB" -o "$out/transitions"
"$out/transitions"
