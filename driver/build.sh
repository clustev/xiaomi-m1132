#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
mkdir -p build
set -- -target mipsel-linux-musleabi -mcpu=mips32r2 -msoft-float -O2 -static -s
zig cc "$@" -o build/hp-raster driver/hp-raster.c
zig cc "$@" -o build/foo2zjs-hp driver/foo2zjs/foo2zjs.c driver/foo2zjs/jbig.c driver/foo2zjs/jbig_ar.c
