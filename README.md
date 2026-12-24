# Serifu

A front end for [ani-cli](https://github.com/pystardust/ani-cli) that runs on your own computer, as a Mac app or in your browser.

*Serifu* (台詞) means a character's spoken lines. Serifu reads the subtitles, so it knows what is said and when. The scrubber shows where people talk, you can search for a line from anything you have watched and jump to that second, and coming back to an episode shows the last thing you heard.

## Install

You need Go 1.26 and Node 24 to build it.

    make            # builds ./serifu, one file with everything in it
    make install    # copies it to ~/.local/bin (or set PREFIX)

## The Mac app

    make app            # builds dist/Serifu.app
    make install-app    # builds it and copies it to /Applications

It needs macOS 14 or later, and Xcode or its command line tools to build. It is signed for this Mac only, so build it on the Mac you use it on.

The app is one window with the same Serifu inside. It shares its library with the command line version, and if one is running the other joins it. Versions have to match: if an older Serifu is still open in a terminal, the app asks you to close it.

- The menus hold everything, and *Playback* shows the player's keys.
- Pictures you save with `S` go to `~/Pictures/Serifu`.
- The Dock icon counts running downloads.
- Closing the window quits. If something is still downloading, it asks first.

## First run

Open the app, or run `serifu`, which opens http://127.0.0.1:4649. Browsing works straight away. To play something it needs ani-cli: use the one you have, or press *Get ani-cli* and Serifu fetches the official script into its own folder.

Optional, and found by themselves when installed: mpv, IINA, VLC and Syncplay to watch outside Serifu; curl-impersonate if ani-cli says it is blocked. Downloads need ffmpeg, which the packages bring along. yt-dlp is not needed. *Settings* shows what is here and the command for what is not.

If you already use ani-cli in a terminal, both keep the same history. You can turn that off in Settings.

## Downloads

Every episode has a download button: on the show's page, on Home, and in the player, where the key is `D`. One press is enough. The button then shows how far it is, and in the end that the episode is here. *Download* at the top of a show's page takes several at once.

A downloaded episode plays in Serifu like any other, with its subtitles and script, and needs neither ani-cli nor the internet. *Downloads* shows what is under way and what is here, and can delete files. They are ordinary video files in `~/Movies/Serifu`, unless you pick another folder in Settings, where you can also choose the quality.

## Spoilers

Nothing is given away unless you ask. Titles and pictures of episodes you haven't started stay covered, and so do lines you haven't reached, in the script and on the scrubber. Filler and recap marks are off. Settings has a switch for each: *Hide spoilers* and *Episode labels*.

## Demo

    make demo       # or: serifu --demo

The whole app with a made-up library, original dialogue and two openly licensed films. It needs no ani-cli, but it does need the internet for covers and the films. Your real library is not touched; only a small cache of titles stays in the temporary folder.

## Keys in the player

| Key | |
|---|---|
| `Space` `K` | play or pause |
| `←` `→` | 5 seconds back or forward |
| `J` `L` | 10 seconds back or forward |
| `Shift` `←` `→` | previous or next line |
| `R` | hear that line again |
| `N` | go to the next line when nobody is speaking |
| `T` | the script |
| `C` | subtitles on or off |
| `↑` `↓` `M` | volume, mute |
| `A` | night audio: clear speech, quiet explosions |
| `<` `>` | speed |
| `,` `.` | one frame |
| `0` to `9` | jump to that tenth of the episode |
| `S` | save a picture |
| `D` | download the episode |
| `Enter` | skip the opening, or play the next one |
| `F` `P` | full screen, picture in picture |
| `Shift` `N` `B` | next or previous episode |
| `?` | all keys |

Anywhere else, `⌘K`, `Ctrl K` or `/` opens search. Start with a quote mark to search spoken lines.

## Options

    --port N        listen on another port (4649)
    --no-open       do not open the browser
    --state DIR     keep the library and settings somewhere else
    --ani-cli PATH  use this ani-cli
    --demo          demo mode

Your library, settings, saved lines and captured frames are plain files in `~/Library/Application Support/serifu` on a Mac and `~/.config/serifu` on Linux.

## How it works

1. Titles, covers and air dates come from AniList, episode names from ani.zip, openings from AniSkip, filler marks from Jikan. All of it is cached on disk.
2. When you play an episode, Serifu runs your ani-cli and answers its menus, so ani-cli does all the finding.
3. It tries every server ani-cli found at the same time and starts with the quickest. If one fails, the next takes over.
4. The video passes through Serifu on its way to the page, because browsers cannot send the headers those servers ask for.
5. The subtitles are read once and kept, which is where the ribbons and line search come from.

## Good to know

Serifu listens on this computer only. Nobody else on your network can open it, and other web sites cannot send it commands. It has no accounts and no tracking.

It hosts no video and contains no sources of its own. What plays depends on what ani-cli finds on third-party sites, which change and go away without notice. When playing stops working, update ani-cli first. Whether you may watch something there is for you to know.

## Working on it

    make dev                # server on 4652, page with live reload on 4653
    make dev ARGS=--demo    # the same with the demo library
    make check              # vet, tests, types, build and size budgets
    make app DEBUG=1        # the Mac app with the web inspector

The Mac app is in `app/`. These variables keep a test copy away from your real library: `SERIFU_DEMO=1` for the demo, `SERIFU_STATE` for another folder, `SERIFU_PORT` for another port and `SERIFU_PICTURES` for saved pictures. `SERIFU_TRACE=1` prints how long each step of starting takes. For example:

    SERIFU_DEMO=1 SERIFU_TRACE=1 dist/Serifu.app/Contents/MacOS/Serifu

`docs/SPEC.md` describes the design and `docs/DEVELOPING.md` the modules. `web/src/lib/types.ts` is the contract between the server and the page.
