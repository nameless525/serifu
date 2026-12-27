#!/bin/sh
# Collects what the tests on other machines need: kit.sh <folder>. Run it after make packages.
# The builds in rig/ take orders and may talk to this computer. They never go to anyone.
set -eu
out=$1 parts=dist/parts
rm -rf "$out"
mkdir -p "$out/rig/tools" "$out/rig-linux/tools"
cp dist/packages/* $parts/webview2.exe "$out/"
cp -R web/dist "$out/page"
go run ./packaging/test/source patch $parts/ani-cli "$out/rig/tools/ani-cli"
cp "$out/rig/tools/ani-cli" "$out/rig-linux/tools/"
go run ./packaging/test/source film "$out/rig/film" ffmpeg
cp $parts/busybox.exe $parts/ffmpeg/windows-amd64/ffmpeg.exe "$out/rig/tools/"
cp $parts/ffmpeg/linux-amd64/ffmpeg "$out/rig-linux/tools/"
version=$(sed -n 's/^VERSION ?= //p' Makefile)
export CGO_ENABLED=0
go run ./packaging/winres -version "$version" -icon $parts/art/Serifu.ico -o cmd/serifu-app/rsrc_windows_amd64.syso
trap 'rm -f cmd/serifu-app/rsrc_windows_amd64.syso' EXIT
GOOS=windows GOARCH=amd64 go build -modfile="$PWD/$parts/phone/mod/go.mod" -tags rig -ldflags "-s -w -H windowsgui -X main.version=$version" -o "$out/rig/Serifu.exe" ./cmd/serifu-app
GOOS=windows GOARCH=amd64 go build -o "$out/rig/source.exe" ./packaging/test/source
GOOS=linux GOARCH=amd64 go build -tags rig -ldflags "-s -w -X main.version=$version" -o "$out/rig-linux/serifu" ./cmd/serifu-app
GOOS=linux GOARCH=amd64 go build -o "$out/rig-linux/source" ./packaging/test/source
# The setup again, drawn as on finer screens. The machines of the workflow only have a coarse one.
for dpi in 144 192; do
	makensis -V2 -DDPI=$dpi -DVERSION="$version" -DSTAGE="$PWD/$parts/windows/stage" -DART="$PWD/$parts/art" -DWEBVIEW="$PWD/$parts/webview2.exe" -DOUT="$PWD/$out/setup-$dpi.exe" packaging/windows/installer.nsi
done
ls -lR "$out" | head -60
