#!/bin/sh
# Builds node/web/h264.wasm: Cisco OpenH264 2.6.0's decoder (BSD-2) for browsers without WebCodecs
# VideoDecoder (Firefox for Android), used by web/h264-shim.js to show shared screens.
# Needs emsdk (em++) on PATH. No JavaScript glue: h264-shim.js stubs the few imports.
set -e
HERE=$(cd "$(dirname "$0")" && pwd)
W=$(mktemp -d)
git clone -q --depth 1 --branch v2.6.0 https://github.com/cisco/openh264.git "$W/openh264"
O="$W/openh264/codec"
SRC="$(ls $O/decoder/core/src/*.cpp) $O/decoder/plus/src/welsDecoderExt.cpp $(ls $O/common/src/*.cpp)"
em++ -O3 -fno-exceptions -fno-rtti -I$O/api/wels -I$O/api/svc -I$O/common/inc -I$O/decoder/core/inc -I$O/decoder/plus/inc -I$O/api \
  "$HERE/h264_wrap.cpp" $SRC -o "$HERE/../../node/web/h264.wasm" --no-entry \
  -sSTANDALONE_WASM -sFILESYSTEM=0 -sALLOW_MEMORY_GROWTH=1 -sINITIAL_MEMORY=16MB \
  -sEXPORTED_FUNCTIONS=_ath_create,_ath_decode,_ath_rgba,_ath_w,_ath_h,_ath_destroy,_ath_malloc,_ath_free
rm -rf "$W"
