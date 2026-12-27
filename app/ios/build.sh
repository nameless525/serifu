#!/bin/sh
# Builds the app for iPhone and iPad, with Xcode's tools but without a project:
#
#	build.sh <simulator|device> <ffmpeg folder> <go.mod> <tools folder> <out folder> <version>
#
# The tools folder has ani-cli and licences.txt. It writes <out folder>/Serifu.app, and for a device also
# "Serifu for iPhone.ipa". Nobody has signed that: whoever wants to install it does so with an Apple ID of
# their own. The page is taken as it was last built.
set -eu

[ $# = 6 ] || { sed -n '4p' "$0" >&2; exit 2; }
full() { (cd "$1" && pwd); }
kind=$1 ff=$(full "$2") mod=$(full "$(dirname "$3")")/$(basename "$3") tools=$(full "$4") version=$6
mkdir -p "$5"
out=$(full "$5")
here=$(full "$(dirname "$0")")

case $kind in
	simulator) sdk=iphonesimulator platform=iPhoneSimulator target=arm64-apple-ios17.0-simulator sign= ;;
	device) sdk=iphoneos platform=iPhoneOS target=arm64-apple-ios17.0 sign="-Xlinker -no_adhoc_codesign" ;;
	*) echo "simulator or device, not $kind" >&2; exit 2 ;;
esac
root=$(xcrun --sdk $sdk --show-sdk-path)
work=$out/work-$kind
app=$out/Serifu.app
rm -rf "$work" "$app"
mkdir -p "$work" "$app/tools"
# Dates in files would make every build another one. (The zip has them in local time.)
export ZERO_AR_DATE=1 TZ=UTC

# The core: the server, the page, the shell and ffmpeg.
flags="-target $target -isysroot $root"
(
	cd "$here/../.."
	GOOS=ios GOARCH=arm64 CGO_ENABLED=1 GOPROXY=off GOFLAGS=-mod=readonly CC=$(xcrun --find clang) \
		CGO_CFLAGS="-Os -I$ff/include $flags" CGO_LDFLAGS="-L$ff/lib $flags" \
		go build -modfile="$mod" -tags inside -trimpath -ldflags="-s -w" -buildmode=c-archive -o "$work/libserifu.a" ./cmd/serifu-phone
)

# The app around it.
xcrun --sdk $sdk swiftc -target $target -sdk "$root" -Osize -wmo -warnings-as-errors -module-name Serifu \
	-import-objc-header "$work/libserifu.h" -module-cache-path "$work/modules" \
	-L"$work" -lserifu -L"$ff/lib" -lavformat -lavcodec -lavutil -lresolv -framework CoreFoundation -framework Security \
	-Xlinker -dead_strip $sign -o "$app/Serifu" "$here"/*.swift
xcrun strip -STx "$app/Serifu"

# The icon and the colour of the first moment.
cp -R "$here/Assets.xcassets" "$work/"
xcrun --sdk macosx swiftc -module-cache-path "$work/modules-mac" -o "$work/draw" "$here/icon/draw.swift"
"$work/draw" "$work/Assets.xcassets/AppIcon.appiconset/icon.png"
# actool puts light and dark in any order. It goes again until light is first, so that the same source makes the same file.
for try in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16; do
	xcrun actool "$work/Assets.xcassets" --compile "$app" --platform $sdk --minimum-deployment-target 17.0 \
		--target-device iphone --target-device ipad --app-icon AppIcon --output-partial-info-plist "$work/icon.plist" \
		--output-format human-readable-text --errors --warnings >"$work/actool.log" || { cat "$work/actool.log" >&2; exit 1; }
	[ "$(LC_ALL=C grep -ao 'UIAppearance[AD]' "$app/Assets.car" | head -1)" != UIAppearanceA ] || break
done

# A build number may only have digits and dots.
number=$(printf %s "$version" | sed 's/[^0-9.].*//; s/\.$//')
sed -e "s/>VERSION</>$version</" -e "s/>NUMBER</>${number:-0}</" -e "s/>PLATFORM</>$platform</" -e "s/>SDK</>$sdk</" \
	"$here/Info.plist" >"$app/Info.plist"
/usr/libexec/PlistBuddy -c "Merge $work/icon.plist" "$app/Info.plist" >/dev/null
plutil -convert binary1 "$app/Info.plist"
printf 'APPL????' >"$app/PkgInfo"
install -m 755 "$tools/ani-cli" "$app/tools/"
install -m 644 "$tools/licences.txt" "$app/tools/"

if [ $kind = simulator ]; then
	codesign --force --sign - "$app" 2>/dev/null
else
	mkdir "$work/Payload"
	cp -R "$app" "$work/Payload/"
	chmod -R u=rwX,go=rX "$work/Payload"
	find "$work/Payload" -exec touch -t 202001010000 {} +
	rm -f "$out/Serifu for iPhone.ipa"
	(cd "$work" && find Payload | LC_ALL=C sort | zip -q -X -9 "$out/Serifu for iPhone.ipa" -@)
fi
rm -rf "$work"
