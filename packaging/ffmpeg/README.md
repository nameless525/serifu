# The ffmpeg inside Serifu's packages

ffmpeg 9.1, built from the official source with only what Serifu and ani-cli use. It copies video and sound into an mp4 and turns subtitles from one kind into another. It has no encoder for video or sound, no network and no assembly, and it links to nothing but the system. About 2 MB for each kind of Mac, and about 3 MB for Windows and Linux.

    build.sh <windows-amd64|linux-amd64|darwin-arm64|darwin-amd64|darwin-universal> <out-dir>

writes `<out-dir>/ffmpeg`, or `ffmpeg.exe` for Windows. It fetches the source, checks its SHA-256 and stops when that is another one. `FFMPEG_TARBALL=/path/to/ffmpeg-9.1.tar.xz` uses a copy that is already here.

| for | on | needs |
|---|---|---|
| `darwin-*` | a Mac | Xcode's command line tools. Runs on macOS 14 and later |
| `linux-amd64` | Ubuntu, x86_64 | `apt install build-essential curl xz-utils`. Static, so it runs on any distribution |
| `windows-amd64` | Ubuntu | `apt install build-essential gcc-mingw-w64-x86-64 curl xz-utils`. Static, one file |

nasm is not needed.

## For the phone apps

An iPhone doesn't let an app start other programs, so in the phone apps ffmpeg is a part of Serifu itself: `internal/ffmpeg` does what the command lines below ask for, with ffmpeg's own libraries.

    build.sh <ios-arm64|ios-simulator-arm64|android-arm64|android-arm|darwin-arm64-lib> <out-dir>

writes `<out-dir>/lib` with `libavformat.a`, `libavcodec.a` and `libavutil.a`, and `<out-dir>/include`. What is in them is the same list as above. They are 3 to 5 MB, of which 1 to 2 MB end up in an app.

| for | on | needs |
|---|---|---|
| `ios-*` | a Mac | Xcode. Runs on iOS 17 and later |
| `android-*` | a Mac or Linux | the Android NDK, r29, in `~/Library/Android/sdk/ndk/29.0.14206865` or where `ANDROID_NDK` says. Runs on Android 8 (API 26) and later |
| `darwin-arm64-lib` | a Mac | Xcode's command line tools. For the tests of `internal/ffmpeg` |

Serifu is then built with cgo, the tag `inside`, and these, where `$ff` is the `<out-dir>`:

    CGO_ENABLED=1 CGO_CFLAGS="-I$ff/include" CGO_LDFLAGS="-L$ff/lib"

- **Android** also wants `-Wl,--gc-sections` in `CGO_LDFLAGS`, which leaves out what isn't used, and `CC` as `aarch64-linux-android26-clang` or `armv7a-linux-androideabi26-clang` from the NDK.
- **iOS** wants `-target arm64-apple-ios17.0 -isysroot $(xcrun --sdk iphoneos --show-sdk-path)` in both, or `-target arm64-apple-ios17.0-simulator` and the SDK `iphonesimulator`. With `-buildmode=c-archive` the libraries are not in the archive, so Xcode has to link them too: `-lavformat -lavcodec -lavutil`.

Without the tag nothing changes, and no library is needed.

    SERIFU_FFMPEG=/path/to/the/small/ffmpeg CGO_CFLAGS=… CGO_LDFLAGS=… go test -race -tags inside ./internal/ffmpeg

gives both the same command lines, and wants the same files from them, to the byte. The films for that are made with whatever `ffmpeg` and `ffprobe` are in `PATH`.

## What is in it

- **Reads** MPEG-TS, mp4 (whole or in fragments), ffconcat lists, AAC, MP3 and AC-3 as they are, WebVTT, SRT, ASS.
- **Writes** mp4, WebVTT, SRT, ASS, and nothing (`null`).
- **Turns** subtitles between mp4's own kind, WebVTT, SRT and ASS.
- **Copies** H.264, HEVC, AV1, VP9, AAC, MP3, AC-3, E-AC-3, Opus, FLAC.
- **Decodes** nothing but AAC, and that only to find out its rate and channels, which a transport stream doesn't say anywhere else.
- **Opens** `file:` and `pipe:`, nothing else.

It does not read HLS or an address on the web. `internal/fetch` does that, and hands it files.

## Who calls it

| where | what for |
|---|---|
| `internal/fetch/parts.go` | puts the pieces of a film together |
| `internal/downloads/film.go` | `Look`: what is in a file. `Fit`: marks HEVC so that Safari plays it. `Text`: reads the subtitles out |
| ani-cli | puts subtitles into the mp4 (`-c:s mov_text`), and asks for `-h demuxer=hls` |
| `internal/doctor` | `-version` |

`SERIFU_FFMPEG=/path/to/ffmpeg go test ./internal/fetch ./internal/demo ./internal/anicli` runs these with the ffmpeg you name. The films for it are made up by `internal/fetch/fetchtest`, so no other ffmpeg is needed.

## Licence and source

LGPL 2.1 or later. `build.sh` never passes `--enable-gpl`, `--enable-version3` or `--enable-nonfree`, and it stops when configure names another licence. `LICENCE.txt` goes into every package. Nothing in the source is changed. It is at <https://ffmpeg.org/releases/ffmpeg-9.1.tar.xz>, SHA-256 `1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433`. On a computer Serifu starts ffmpeg as a program of its own, so anyone can put another build in its place. In the phone apps it is linked in. There the way to another ffmpeg is to build the app again, and all it takes is here: this script and Serifu's source.

For a newer version change `version` and `sum` in `build.sh`, the same two here and in `LICENCE.txt`, and run the tests above.
