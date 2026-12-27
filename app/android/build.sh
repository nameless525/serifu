#!/bin/sh
# Builds "Serifu for Android.apk" with the Android SDK's own tools, no Gradle:
#
#	app/android/build.sh <ffmpeg folder> <go.mod> <tools folder> <out folder> <version>
#
# The tools folder has ani-cli and licences.txt. Needs the SDK (ANDROID_HOME) with build tools, a platform and
# the NDK, and Java 17 or later (JAVA_HOME).
#
# SIGNING is the folder with key.p12 and password.txt. Android only updates an app with one that has the same
# key, so it has to be kept, and kept secret. THROWAWAY=1 makes one for this build alone: enough to see that it
# builds, but nobody should be given that file.
#
# TRY=1 builds one for tests: it can be debugged, takes the made-up source of packaging/test, and
# "adb shell am start -n app.serifu/.MainActivity --es demo 1" starts the demo.
set -eu

[ $# = 5 ] || { sed -n '2,14s/^# \{0,1\}//p' "$0"; exit 2; }
here=$(cd "$(dirname "$0")" && pwd)
top=$(cd "$here/../.." && pwd)
full() { (cd "$(dirname "$1")" && printf '%s/%s\n' "$(pwd)" "$(basename "$1")"); }
mkdir -p "$4"
ffmpeg=$(full "$1") mod=$(full "$2") tools=$(full "$3") out=$(full "$4") version=$5
oldest=26 newest=36

latest() { ls -d "$1"/*/ 2>/dev/null | sort -V | tail -1 | sed 's:/$::'; }
sdk=${ANDROID_HOME:-}
for d in "$HOME/Library/Android/sdk" "$HOME/Android/Sdk"; do [ -n "$sdk" ] || [ ! -d "$d" ] || sdk=$d; done
[ -d "$sdk" ] || { echo "The Android SDK is missing. Set ANDROID_HOME." >&2; exit 1; }
bt=$(latest "$sdk/build-tools")
ndk=${ANDROID_NDK_HOME:-$(latest "$sdk/ndk")}
jar=$sdk/platforms/android-$newest/android.jar
[ -x "$bt/aapt2" ] && [ -d "$ndk" ] && [ -f "$jar" ] || { echo "The SDK needs build tools, the NDK and platforms;android-$newest." >&2; exit 1; }
if [ -z "${JAVA_HOME:-}" ]; then
	for d in /opt/homebrew/opt/openjdk@17 /opt/homebrew/opt/openjdk /usr/local/opt/openjdk; do
		[ ! -x "$d/bin/javac" ] || { JAVA_HOME=$d; break; }
	done
fi
[ -z "${JAVA_HOME:-}" ] || { export JAVA_HOME; PATH=$JAVA_HOME/bin:$PATH; }

work=$out/work
rm -rf "$work"
mkdir -p "$work/classes" "$work/gen" "$work/apk/lib/arm64-v8a" "$work/apk/assets"

echo "core"
clang=$(ls "$ndk"/toolchains/llvm/prebuilt/*/bin/aarch64-linux-android$oldest-clang)
(cd "$top" && GOOS=android GOARCH=arm64 CGO_ENABLED=1 CC=$clang \
	CGO_CFLAGS="-O2 -I$ffmpeg/include" \
	CGO_LDFLAGS="-L$ffmpeg/lib -Wl,--gc-sections -Wl,-z,max-page-size=16384" \
	go build -modfile="$mod" -tags "inside${TRY:+ rig}" -trimpath -ldflags="-s -w" -buildmode=c-shared -o "$work/libserifu.so" ./cmd/serifu-phone)
cp "$work/libserifu.so" "$work/apk/lib/arm64-v8a/"
cp "$tools/ani-cli" "$tools/licences.txt" "$work/apk/assets/"

echo "app"
code=$(echo "$version" | awk -F. '{ print $1 * 10000 + $2 * 100 + $3 }')
"$bt/aapt2" compile --dir "$here/res" -o "$work/res.zip"
"$bt/aapt2" link -o "$work/app.apk" -I "$jar" --manifest "$here/AndroidManifest.xml" --java "$work/gen" \
	--min-sdk-version $oldest --target-sdk-version $newest --version-code "$code" --version-name "$version" \
	${TRY:+--debug-mode} "$work/res.zip"
javac -Xlint:cast,fallthrough,finally,overrides,rawtypes,static,try,unchecked -Werror --release 17 -cp "$jar" -d "$work/classes" \
	$(find "$here/java" "$work/gen" -name '*.java')
find "$work/classes" -name '*.class' > "$work/classes.txt"
"$bt/d8" --release --min-api $oldest --lib "$jar" --output "$work/apk" "@$work/classes.txt"

# The same file every time from the same source, so the times are fixed.
find "$work/apk" -exec touch -t 202001010000 {} +
(cd "$work/apk" && find . -type f | sed 's:^\./::' | LC_ALL=C sort | TZ=UTC zip -q -9 -X "$work/app.apk" -@)
"$bt/zipalign" -f -P 16 4 "$work/app.apk" "$work/aligned.apk"

if [ -z "${SIGNING:-}" ]; then
	if [ -z "${THROWAWAY:-}${TRY:-}" ]; then
		echo "There is no key to sign with. Make one, once and for all time:" >&2
		echo "	app/android/key.sh \"\$HOME/Library/Application Support/serifu-signing\"" >&2
		echo "or, only to see that it builds, say THROWAWAY=1." >&2
		exit 1
	fi
	SIGNING=$out/throwaway
	[ -f "$SIGNING/key.p12" ] || "$here/key.sh" "$SIGNING"
	echo "Signed with a throwaway key: don't give this file to anyone." >&2
fi
apk="$out/Serifu for Android.apk"
"$bt/apksigner" sign --ks "$SIGNING/key.p12" --ks-type PKCS12 --ks-key-alias serifu --ks-pass "file:$SIGNING/password.txt" \
	--v1-signing-enabled false --v2-signing-enabled true --v3-signing-enabled true --out "$apk" "$work/aligned.apk"
rm -f "$apk.idsig"
"$bt/apksigner" verify --min-sdk-version $oldest "$apk"
echo "Built $apk, version $version."
