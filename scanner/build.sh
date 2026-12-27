#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
mkdir -p build
set -- -target mipsel-linux-musleabi -mcpu=mips32r2 -msoft-float -O2 -static -s
zig cc "$@" -o build/hp-scan scanner/scan.c
zig cc "$@" -o build/hp-broker scanner/broker.c
GOOS=linux GOARCH=mipsle GOMIPS=softfloat CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o build/airscan scanner/main.go
