#!/bin/sh
# Builds the small ffmpeg that goes into every package. See README.md next to this.
#   build.sh <windows-amd64|linux-amd64|darwin-arm64|darwin-amd64|darwin-universal> <out-dir>
# Or the same as libraries, for the phone apps, which have to have it inside:
#   build.sh <ios-arm64|ios-simulator-arm64|android-arm64|android-arm|darwin-arm64-lib> <out-dir>
# FFMPEG_TARBALL may name a copy of the source that is already here. It is checked all the same.
set -eu

version=9.1
sum=1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433
source=https://ffmpeg.org/releases/ffmpeg-$version.tar.xz

die() { echo "build.sh: $*" >&2; exit 1; }
[ $# = 2 ] || die "usage: build.sh <windows-amd64|linux-amd64|darwin-arm64|darwin-amd64|darwin-universal|ios-arm64|ios-simulator-arm64|android-arm64|android-arm|darwin-arm64-lib> <out-dir>"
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

# setup <target> <options of its own...> makes $work/<target>, configured. It is the only place that says what is in it.
setup() {
	mkdir "$work/$1"
	cd "$work/$1"
	shift
	# Only copying, so there is nothing for assembly to do. The one decoder of sound is there because AAC in a
	# transport stream only says its rate and channels to a decoder.
	"$work/ffmpeg-$version/configure" "$@" \
		--disable-everything --disable-autodetect --disable-network --disable-doc --disable-debug \
		--disable-ffplay --disable-ffprobe --disable-avdevice --disable-swscale --disable-swresample --disable-asm --enable-small \
		--enable-protocol=file,pipe \
		--enable-demuxer=mpegts,mov,concat,aac,ac3,eac3,mp3,webvtt,srt,ass \
		--enable-muxer=mp4,webvtt,srt,ass,null \
		--enable-decoder=aac,movtext,webvtt,ass,ssa,srt,subrip,text \
		--enable-encoder=movtext,webvtt,ass,ssa,srt,subrip,text \
		--enable-parser=h264,hevc,av1,vp9,aac,aac_latm,ac3,mpegaudio,opus,flac \
		--enable-bsf=aac_adtstoasc,extract_extradata,h264_mp4toannexb,hevc_mp4toannexb,vp9_superframe \
		>configure.log || { tail -n 40 configure.log ffbuild/config.log >&2; die "configure failed"; }
	grep -q '^License: LGPL version 2.1 or later' configure.log || die "the licence is not the LGPL"
}

compile() { make -j"$jobs" >make.log 2>&1 || { tail -n 60 make.log >&2; die "make failed"; }; }

# build <target> <file>
build() {
	file=$2
	case $1 in
	darwin-*)
		arch=${1#darwin-}
		[ "$arch" = arm64 ] || arch=x86_64
		strip="strip -x"
		setup "$1" --enable-cross-compile --target-os=darwin --arch=$arch --cc="clang -arch $arch" \
			--extra-cflags=-mmacosx-version-min=14.0 --extra-ldflags="-mmacosx-version-min=14.0 -Wl,-dead_strip"
		;;
	windows-amd64)
		strip="x86_64-w64-mingw32-strip"
		setup "$1" --enable-cross-compile --target-os=mingw32 --arch=x86_64 --cross-prefix=x86_64-w64-mingw32- \
			--disable-pthreads --enable-w32threads --extra-cflags="-ffunction-sections -fdata-sections" --extra-ldflags="-static -Wl,--gc-sections"
		;;
	linux-amd64)
		strip="strip"
		setup "$1" --arch=x86_64 --extra-cflags="-ffunction-sections -fdata-sections" --extra-ldflags="-static -Wl,--gc-sections"
		;;
	*) die "no such target: $1" ;;
	esac
	compile
	[ -f ffmpeg.exe ] && made=ffmpeg.exe || made=ffmpeg
	$strip "$made"
	mv "$made" "$file"
}

# library <target> puts lib and include into $out. Whoever links them leaves out what isn't called: every
# function has a section of its own, and none is offered to other programs.
library() {
	apart="-ffunction-sections -fdata-sections -fvisibility=hidden"
	case $1 in
	ios-arm64) apple "$1" iphoneos arm64-apple-ios17.0 ;;
	ios-simulator-arm64) apple "$1" iphonesimulator arm64-apple-ios17.0-simulator ;;
	darwin-arm64-lib) apple "$1" macosx arm64-apple-macos14.0 ;;
	android-arm64) android "$1" aarch64 armv8-a aarch64-linux-android26 ;;
	android-arm) android "$1" arm armv7-a armv7a-linux-androideabi26 ;;
	esac
	# Nothing asks for the command line above, and it names folders of this computer.
	sed 's/^#define FFMPEG_CONFIGURATION .*/#define FFMPEG_CONFIGURATION ""/' config.h >config.new
	mv config.new config.h
	compile
	rm -rf "$out/lib" "$out/include"
	make install-libs install-headers DESTDIR="$out" >>make.log 2>&1 || { tail -n 60 make.log >&2; die "make install failed"; }
	rm -rf "$out/lib/pkgconfig"
}

# apple <target> <sdk> <triple>
apple() {
	sdk=$(xcrun --sdk "$2" --show-sdk-path)
	setup "$1" --prefix=/ --disable-programs --disable-avfilter --enable-pic --enable-cross-compile --target-os=darwin --arch=arm64 \
		--cc="$(xcrun --sdk "$2" --find clang) -target $3" --sysroot="$sdk" --extra-cflags="$apart"
}

# android <target> <arch> <cpu> <triple>
android() {
	ndk=${ANDROID_NDK:-$HOME/Library/Android/sdk/ndk/29.0.14206865}
	for bin in "$ndk"/toolchains/llvm/prebuilt/*/bin; do :; done
	[ -x "$bin/$4-clang" ] || die "there is no Android NDK in $ndk. ANDROID_NDK can say where one is"
	setup "$1" --prefix=/ --disable-programs --disable-avfilter --enable-pic --enable-cross-compile --target-os=android --arch="$2" --cpu="$3" \
		--cc="$bin/$4-clang" --ar="$bin/llvm-ar" --nm="$bin/llvm-nm" --ranlib="$bin/llvm-ranlib" --strip="$bin/llvm-strip" --extra-cflags="$apart"
}

case $target in
darwin-universal)
	build darwin-arm64 "$work/arm64"
	build darwin-amd64 "$work/amd64"
	lipo -create "$work/arm64" "$work/amd64" -output "$out/ffmpeg"
	codesign --force --sign - "$out/ffmpeg" # joining them breaks the one the linker made
	;;
windows-amd64) build $target "$out/ffmpeg.exe" ;;
ios-* | android-* | darwin-arm64-lib)
	library "$target"
	ls -l "$out"/lib/*.a
	exit
	;;
*) build "$target" "$out/ffmpeg" ;;
esac
ls -l "$out"/ffmpeg*
