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

LGPL 2.1 or later. `build.sh` never passes `--enable-gpl`, `--enable-version3` or `--enable-nonfree`, and it stops when configure names another licence. `LICENCE.txt` goes into every package. Nothing in the source is changed. It is at <https://ffmpeg.org/releases/ffmpeg-9.1.tar.xz>, SHA-256 `1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433`. Serifu starts ffmpeg as a program of its own, so anyone can put another build in its place.

For a newer version change `version` and `sum` in `build.sh`, the same two here and in `LICENCE.txt`, and run the tests above.
