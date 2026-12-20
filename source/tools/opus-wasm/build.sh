#!/bin/sh
# Builds node/web/opus.wasm: libopus 1.5.2 for browsers without WebCodecs Opus (web/opus-shim.js).
# Needs emsdk (emcc, emcmake) on PATH. Output: no JavaScript glue, imports stubbed in opus-shim.js.
set -e
HERE=$(cd "$(dirname "$0")" && pwd)
W=$(mktemp -d)
git clone -q --depth 1 --branch v1.5.2 https://github.com/xiph/opus.git "$W/opus"
mkdir "$W/b" && cd "$W/b"
emcmake cmake "$W/opus" -DCMAKE_BUILD_TYPE=Release -DOPUS_BUILD_PROGRAMS=OFF -DOPUS_BUILD_TESTING=OFF -DOPUS_STACK_PROTECTOR=OFF -DOPUS_FORTIFY_SOURCE=OFF >/dev/null
emmake make -j4 >/dev/null
emcc -O3 "$HERE/opus_wrap.c" libopus.a -I"$W/opus/include" -o "$HERE/../../node/web/opus.wasm" --no-entry \
  -sSTANDALONE_WASM -sFILESYSTEM=0 -sALLOW_MEMORY_GROWTH=1 -sINITIAL_MEMORY=4MB \
  -sEXPORTED_FUNCTIONS=_atd_create,_atd_decode,_atd_destroy,_ate_create,_ate_encode,_ate_destroy,_at_malloc,_at_free
rm -rf "$W"
