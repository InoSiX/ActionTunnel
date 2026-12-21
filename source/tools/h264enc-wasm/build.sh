#!/bin/sh
# Builds node/web/h264enc.wasm: Cisco OpenH264 2.6.0's encoder (BSD-2) for browsers without WebCodecs
# VideoEncoder (Firefox for Android), used by web/h264enc-shim.js to send a camera from a phone.
# Needs emsdk (em++) on PATH. No JavaScript glue: h264enc-shim.js stubs the few imports.
set -e
HERE=$(cd "$(dirname "$0")" && pwd)
W=$(mktemp -d)
git clone -q --depth 1 --branch v2.6.0 https://github.com/cisco/openh264.git "$W/openh264"
O="$W/openh264/codec"
SRC="$(ls $O/encoder/core/src/*.cpp) $O/encoder/plus/src/welsEncoderExt.cpp $(ls $O/common/src/*.cpp) $(ls $O/processing/src/*/*.cpp)"
em++ -O3 -fno-exceptions -fno-rtti -I$O/api/wels -I$O/api/svc -I$O/common/inc -I$O/encoder/core/inc -I$O/encoder/plus/inc -I$O/api \
  -I$O/processing/interface -I$O/processing/src/common $(for d in $O/processing/src/*/; do printf -- "-I%s " "$d"; done) \
  "$HERE/h264enc_wrap.cpp" $SRC -o "$HERE/../../node/web/h264enc.wasm" --no-entry \
  -sSTANDALONE_WASM -sFILESYSTEM=0 -sALLOW_MEMORY_GROWTH=1 -sINITIAL_MEMORY=32MB \
  -sEXPORTED_FUNCTIONS=_athe_create,_athe_encode,_athe_out,_athe_key,_athe_destroy,_athe_malloc,_athe_free
rm -rf "$W"
