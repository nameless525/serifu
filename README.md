# Serifu

An app for watching anime, built on [ani-cli](https://github.com/pystardust/ani-cli). It runs on Windows, Mac and Linux, in its own window or in your browser.

*Serifu* (台詞) means a character's spoken lines. Serifu reads the subtitles, so it knows what is said and when. The scrubber shows where people talk, you can search for a line from anything you have watched and jump to that second, and coming back to an episode shows the last thing you heard.

## Install

The files are on the [Releases page](../../releases/latest) of this repository, under *Assets*. They are not among the code, because they are built from it. `make packages` puts new ones in `dist/packages`, a folder that stays on your computer.

Open the one file for your system, or send it to somebody. Everything Serifu needs is inside, and each file is under 10 MB. GitHub writes dots for the spaces in a name.

| | File | What to do |
|---|---|---|
| Windows 10 and 11 | `Serifu for Windows.zip` | Open it, open *Serifu Setup*, press *Install* |
| macOS 14 or later | `Serifu for Mac.dmg` | Open it and drag Serifu onto Applications |
| Linux, 64-bit Intel or AMD | the file ending in `amd64.deb` or `Serifu for Linux.AppImage` | Install the .deb, or make the AppImage executable and open it |

Serifu is not signed, because a certificate costs money every year. So the first time:

- **Windows** may say "Windows protected your PC". Press *More info*, then *Run anyway*.
- **A Mac** says that it can't check Serifu. Press *Done*, open System Settings > Privacy & Security, scroll down and press *Open Anyway*.

Only do that with a file from somebody you know.

Installing a new version over an old one keeps your library and your downloads. On Windows you remove Serifu in Settings > Apps, and it asks whether the library and the downloads should go too. On a Mac, drag it to the Trash.

On Linux, Serifu opens in a window of its own when there is Chrome, Chromium, Brave, Edge or Vivaldi, and otherwise in your usual browser.

## First run

Open Serifu, choose subtitles or dubbing, and pick something to watch. There is no account.

The very first start on Windows can take about ten seconds, while Microsoft's WebView2 gets ready. A PC without WebView2 gets it from Microsoft during the setup, and needs the internet for that.

These are optional, and found by themselves when installed: mpv, IINA, VLC and Syncplay to watch outside Serifu; curl-impersonate if ani-cli says it is blocked. *Settings* shows what is here.

If you already use ani-cli in a terminal, both keep the same history. You can turn that off in Settings.

## Downloads

Every episode has a download button: on the show's page, on Home, and in the player, where the key is `D`. One press is enough. The button then shows how far it is, and in the end that the episode is here. *Download* at the top of a show's page takes several at once.

A downloaded episode plays in Serifu like any other, with its subtitles and script, and needs neither ani-cli nor the internet. *Downloads* shows what is under way and what is here, and can delete files. They are ordinary video files in a folder called *Serifu* among your videos (*Movies* on a Mac), unless you pick another one in Settings, where you can also choose the quality.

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

Your library, settings, saved lines and captured frames are plain files in `~/Library/Application Support/serifu` on a Mac, `%LocalAppData%\Serifu` on Windows and `~/.config/serifu` on Linux.

## How it works

1. Titles, covers and air dates come from AniList, episode names from ani.zip, openings from AniSkip, filler marks from Jikan. All of it is cached on disk. Search knows about 20,000 shows by itself: their names come from the [anime-offline-database](https://github.com/manami-project/anime-offline-database), used under the [Open Database License](https://opendatacommons.org/licenses/odbl/1-0/).
2. When you play an episode, Serifu runs ani-cli and answers its menus, so ani-cli does all the finding. The packages bring it along.
3. It tries every server ani-cli found at the same time and starts with the quickest. If one fails, the next takes over.
4. The video passes through Serifu on its way to the page, because browsers cannot send the headers those servers ask for.
5. The subtitles are read once and kept, which is where the ribbons and line search come from.

## Good to know

Serifu listens on this computer only. Nobody else on your network can open it, and other web sites cannot send it commands. It has no accounts and no tracking.

It hosts no video and contains no sources of its own. What plays depends on what ani-cli finds on third-party sites, which change and go away without notice. When playing stops working, update ani-cli in Settings first. Whether you may watch something there is for you to know.

## Building it

You need Go 1.26 and Node 24, and Xcode or its command line tools for the Mac app.

    make                # builds ./serifu, one file that opens in your browser
    make install        # copies it to ~/.local/bin (or set PREFIX)
    make app            # builds dist/Serifu.app
    make install-app    # builds it and copies it to /Applications

`docs/PACKAGING.md` says how to make the files for other people.

## Working on it

    make dev                # server on 4652, page with live reload on 4653
    make dev ARGS=--demo    # the same with the demo library
    make check              # vet, tests, types, build and size budgets
    make app DEBUG=1        # the Mac app with the web inspector

The Mac app is in `app/`. These variables keep a test copy away from your real library: `SERIFU_DEMO=1` for the demo, `SERIFU_STATE` for another folder, `SERIFU_PORT` for another port and `SERIFU_PICTURES` for saved pictures. `SERIFU_TRACE=1` prints how long each step of starting takes. For example:

    SERIFU_DEMO=1 SERIFU_TRACE=1 dist/Serifu.app/Contents/MacOS/Serifu

`docs/SPEC.md` describes the design and `docs/DEVELOPING.md` the modules. `web/src/lib/types.ts` is the contract between the server and the page.
