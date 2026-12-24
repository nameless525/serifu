#!/bin/sh
# Builds the small ffmpeg that goes into every package. See README.md next to this.
#   build.sh <windows-amd64|linux-amd64|darwin-arm64|darwin-amd64|darwin-universal> <out-dir>
# FFMPEG_TARBALL may name a copy of the source that is already here. It is checked all the same.
set -eu

version=9.1
sum=1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433
source=https://ffmpeg.org/releases/ffmpeg-$version.tar.xz

die() { echo "build.sh: $*" >&2; exit 1; }
[ $# = 2 ] || die "usage: build.sh <windows-amd64|linux-amd64|darwin-arm64|darwin-amd64|darwin-universal> <out-dir>"
target=$1
mkdir -p "$2"
out=$(cd "$2" && pwd)

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
trap 'exit 1' INT TERM

tarball=${FFMPEG_TARBALL:-}
if [ -z "$tarball" ]; then
	tarball=$work/ffmpeg.tar.xz
	curl -fsSL --proto '=https' --retry 3 -o "$tarball" "$source"
fi
if command -v sha256sum >/dev/null; then got=$(sha256sum <"$tarball"); else got=$(shasum -a 256 <"$tarball"); fi
[ "${got%% *}" = "$sum" ] || die "the source is not the one this was written for: ${got%% *}"
tar -xJf "$tarball" -C "$work"

jobs=$(getconf _NPROCESSORS_ONLN 2>/dev/null || echo 4)

# build <target> <file>
build() {
	case $1 in
	darwin-*)
		arch=${1#darwin-}
		[ "$arch" = arm64 ] || arch=x86_64
		strip="strip -x"
		set -- "$1" "$2" --enable-cross-compile --target-os=darwin --arch=$arch --cc="clang -arch $arch" \
			--extra-cflags=-mmacosx-version-min=14.0 --extra-ldflags="-mmacosx-version-min=14.0 -Wl,-dead_strip"
		;;
	windows-amd64)
		strip="x86_64-w64-mingw32-strip"
		set -- "$1" "$2" --enable-cross-compile --target-os=mingw32 --arch=x86_64 --cross-prefix=x86_64-w64-mingw32- \
			--disable-pthreads --enable-w32threads --extra-cflags="-ffunction-sections -fdata-sections" --extra-ldflags="-static -Wl,--gc-sections"
		;;
	linux-amd64)
		strip="strip"
		set -- "$1" "$2" --arch=x86_64 --extra-cflags="-ffunction-sections -fdata-sections" --extra-ldflags="-static -Wl,--gc-sections"
		;;
	*) die "no such target: $1" ;;
	esac
	file=$2
	mkdir "$work/$1"
	cd "$work/$1"
	shift 2
	# Only copying, so there is nothing for assembly to do. The one decoder of sound is there because AAC in a
	# transport stream only says its rate and channels to a decoder. x86asm would need nasm, for nothing.
	"$work/ffmpeg-$version/configure" "$@" \
		--disable-everything --disable-autodetect --disable-network --disable-doc --disable-debug \
		--disable-ffplay --disable-ffprobe --disable-avdevice --disable-x86asm --enable-small \
		--enable-protocol=file,pipe \
		--enable-demuxer=mpegts,mov,concat,aac,ac3,eac3,mp3,webvtt,srt,ass \
		--enable-muxer=mp4,webvtt,srt,ass,null \
		--enable-decoder=aac,movtext,webvtt,ass,ssa,srt,subrip,text \
		--enable-encoder=movtext,webvtt,ass,ssa,srt,subrip,text \
		--enable-parser=h264,hevc,av1,vp9,aac,aac_latm,ac3,mpegaudio,opus,flac \
		--enable-bsf=aac_adtstoasc,extract_extradata,h264_mp4toannexb,hevc_mp4toannexb,vp9_superframe \
		>configure.log || { tail -n 40 configure.log ffbuild/config.log >&2; die "configure failed"; }
	grep -q '^License: LGPL version 2.1 or later' configure.log || die "the licence is not the LGPL"
	make -j"$jobs" >make.log 2>&1 || { tail -n 60 make.log >&2; die "make failed"; }
	[ -f ffmpeg.exe ] && made=ffmpeg.exe || made=ffmpeg
	$strip "$made"
	mv "$made" "$file"
}

case $target in
darwin-universal)
	build darwin-arm64 "$work/arm64"
	build darwin-amd64 "$work/amd64"
	lipo -create "$work/arm64" "$work/amd64" -output "$out/ffmpeg"
	codesign --force --sign - "$out/ffmpeg" # joining them breaks the one the linker made
	;;
windows-amd64) build $target "$out/ffmpeg.exe" ;;
*) build "$target" "$out/ffmpeg" ;;
esac
ls -l "$out"/ffmpeg*
