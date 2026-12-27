# Developing Serifu

    make dev ARGS=--demo    # server on 4652 with the demo library, page with live reload on 4653
    make check              # everything that has to pass

`SPEC.md` is the design, `../web/src/lib/types.ts` the API, `../design/reference.html` the look.

# The page (`web/src`)

## Shared modules

- `src/lib/router.tsx`: `navigate(path, {replace?, transition?, from?, keepScroll?})`, `back(fallback?)`, `<A href>`, `useRoute()` (an accessor: `useRoute()().params`), `preload(href)`. Any plain `<a href="/...">` is handled too.
- `src/lib/api.ts`: `api.*`, `ApiFailure {code, message, hint, status}`, `asFailure(e)`, `isAbort(e)`.
- `src/lib/state.ts`: `settings()`, `setSettings(deepPartial)`, `doctor()`, `on(type, fn)`, `setRoom(color?)`, `room()`, `theme()`, `toast(text, {label, run}?)`, `nameOf(title)`, `needAniCli()` (opens the Get ani-cli panel and returns true when it is missing), `connected()`, `online()`.

### Rules for the player

- `/watch/:id/:ep?mode&t&queue` renders the default export of `src/player/index.tsx` with **reactive props**. Moving from one episode to the next changes the props of the same component, it is not remounted, so fullscreen survives. Use `navigate("/watch/1/5?queue=...", {replace: true, transition: false})`.
- The toasts stay mounted, the rail and the top bar are gone on this route; toasts sit above the player (z-index 60). Give your root `position: fixed; inset: 0; z-index: 30`, and `<main tabindex="-1">` as the landmark.
- `queue` is a comma separated list of `id:ep` or `id:ep:dub`, **not** including the episode that is playing. `parseQueue` and `writeQueue` are in `src/lib/queue.ts`.
- For the frame to carry over from Home, mark your still or video box `data-morph={"still:" + id}`. The router gives it a view transition name for the length of the move.
- `Ribbon.tsx` and `Say.tsx`: export both default and named. Canvas colours should depend on `room()` and `theme()`.
- hls.js must only be imported from `src/player/**`.

### What the server expects from `web/dist`

- `web/dist` after `npm run build`: hashed files in `assets/` (cache for good), and `/fonts/*`, `/icon*.png`, `/icon.svg`, `/manifest.webmanifest` at the root. Nothing is packed: it never crosses a network. In `index.html` you replace the literal `<script id="boot" type="application/json">null</script>` in it. Escape `<` as `\u003c` in the JSON.
- Serve `index.html` for any other path: `/browse`, `/week`, `/title/1`, `/library/lines`, `/settings`, `/watch/1/2`.
- `index.html` has one small inline script (theme before first paint). If you send a Content-Security-Policy, allow it by hash or with `'unsafe-inline'` for scripts.

### More modules

- `lib/handoff.ts`: `guardPlaying()` is asked before every move to `/watch/...` from another page. Without ani-cli it opens the panel that gets it. With `settings.player` other than `app` it calls `POST /api/external` and the page stays. A link with a `queue` always plays in Serifu, and moves from one `/watch` page to another are never stopped.
- `lib/router.tsx`: `guardRoutes(stop)`, `onLost(f)` for page code that can't be fetched, `warm()` which fetches all page code but the player when the browser is idle. Going back returns focus to the link the page was left by.
- `lib/data.ts`: `seen`, cards that have been on screen. A title page opens with that cover and name while its answer loads.
- `Download.pct` is read as 0 to 100, as the backend sends it.
- `npm run budget` checks CSS as the first sheet plus the heaviest page's sheet. All sheets together are printed, not checked.
- `ui/bits.tsx`: use `Img` for pictures, never a bare `<img srcset>` in a template. Solid clones templates from an inert document that keeps such images, and with them the whole page, in memory.
- `lib/ready.ts`: fetches the first piece of video for the next likely episode, so play starts at once. It relies on the relay's `Cache-Control` on segments.

# The server (`cmd`, `internal`)

**Vite.** The server checks `Host` and `Origin`. The proxy in `web/vite.config.ts` already rewrites both, so nothing else is needed. If you ever proxy without rewriting, start the server with `--dev-port 4653`.

**Extra endpoint.** `GET /api/boot` returns the `Boot` object, for when the page came from Vite and the inline one is `null`.

**Demo behaviour**
- Cold play takes about 2.5 s plus the probe; the top resume item is prefetched at start, so it is instant. Send `fresh: true` to see the wait again. Shows in progress: 154587 ep 14, 101348 ep 6, 130003 ep 4, 5114 ep 22; next up: 21507 ep 8, 140960 ep 3.
- Three servers, all the same film (Big Buck Bunny 634 s for even `id + ep`, Tears of Steel 734 s for odd). Subtitles, openings and endings are made up and differ per episode.
- Lines and ribbons are seeded for the last six finished episodes and the paused one of each show. Try `/api/quotes?q=blue one`.
- `--demo-fault` (or `SERIFU_DEMO_FAULT`): `server` first server dies after five segments, `servers` all refuse (`/api/play` fails with `no_sources`), `play` ani-cli finds nothing, `missing` ani-cli is not installed until `POST /api/ani-cli/install`, `slow` nine second wait.
- `POST /api/external` with `player: "mpv"` pretends to play for 15 s and sends `external` events. Any other player gives `no_player`.
- Downloads fetch one of the two open films for real, into `<state>/downloads`, so they need ffmpeg and a network. The progress is real and takes at least 14 s. Episode 13 always fails.

**Details worth knowing**
- `Server.ms` is `null` and `ok` is `true` for a server not measured yet. `label` ("Server 3") follows ani-cli's order, the array follows speed.
- `RibbonData.op`, `ed` and `len` are in seconds. `Entry.score` is 0-100, like `Card.score`.
- `Cue.t` may contain `\n`, and so may `Resume.line` and `Quote.line`.
- `Episode.airedAt` is in the future for episodes not out yet; `aired` is the thing to test.
- `POST /api/mark` takes `{id, ep, done}` or `{id, upTo}`; `POST /api/saved` answers with the `Quote`; `POST /api/downloads` answers 202 with the whole list; `POST /api/ani-cli/install` answers with the new `Doctor`.
- `DELETE /api/downloads/{key}` cancels one that is waiting or running (state `cancelled`), and removes any other from the list (`download-gone`). The file stays, unless `?file=1` asks for it to be deleted too.
- `/api/week` without `from` gives this week from Monday, local time. Home uses the same week, so asking for the same Monday is free.
- The CSP allows `script-src 'self'` plus the hash of inline `<script>` blocks found in `index.html` when the server starts. Inline styles are allowed. No `eval`.
- Files under `/assets/` are cached for good. Everything else is revalidated.

**The real thing.** Without `--demo` the same server drives ani-cli: `go run ./cmd/serifu --port 4652 --no-open --state /some/dir --ani-cli /path/to/ani-cli`. Everything above still holds. For a server with `kind: "mp4"` add `?q=720` to `src` to choose a quality; without it you get the best one. `make check` runs every check, the size budgets included.

# The web app on phones (`internal/door`, `internal/server/guest.go`, `web/src/phone`)

`SPEC.md`, section 18, is the design. To try it without a phone:

    go run ./cmd/serifu --demo --no-open --state /some/dir --port 4660 --phones --phones-at 127.0.0.1:4650   # prints an address, open it in another browser
    cd web && SERIFU_FIXTURE=guest npx vite                                                          # the page as a phone gets it

- `internal/door` is the second listener: who may come, the codes, the keys of the phones. `internal/qr` draws the code. Neither knows anything else of Serifu.
- **A route is closed to phones unless it is registered with `both(...)`** in `server.go`. A new one also has to go into the list `forAPhone` in `guest_test.go`, or that test fails. Never give a phone anything that takes a path, starts a program or changes this computer.
- In the page, `guest` means that Serifu runs on another computer, `phone` that this is a phone, `inApp` that it is one of our own apps. See `lib/platform.ts`.
- At home a phone comes over plain http. There a browser has no service worker, clipboard or wake lock, so nothing may need them.
- An iPhone's browser only lets a video sound that was started by a touch, and finding an episode takes longer than that lasts. `web/src/phone/bless.ts` says how it is done. Try every change to the start of playback in Safari with `--demo-fault slow`.
- In the iPhone simulator, `xcrun simctl openurl booted '<address>'` does what the camera does.

# The Mac app (`app`)

    make app                # dist/Serifu.app, with the page built fresh
    make app-only           # the same with the page as it was last built
    make app DEBUG=1        # with the web inspector and the test rig in app/Rig.swift
    make install-app        # copies it to /Applications

- `Server.swift` starts and watches `Contents/Helpers/serifu --app`. `Page.swift` is the web view and the only place that listens to the page. `Window.swift`, `Menus.swift` and `App.swift` are what they say.
- Test copies must stay away from the real library: `SERIFU_DEMO=1 SERIFU_PORT=4660 dist/Serifu.app/Contents/MacOS/Serifu`. `SERIFU_STATE` picks another library and `SERIFU_PICTURES` another folder for pictures. Any of the first three also gives the window and the web view their own storage.
- `SERIFU_TRACE=1` prints how long after launch the window, the server and the first paint arrive.
- `SERIFU_PLAIN=1` makes every lookup a plain ani-cli run. Compare with it when an episode can't be found.
- Don't run `BenchmarkLargeLibrary` and `BenchmarkSegment` in a loop together: they use up the Mac's local ports for some minutes.

# The apps for phones (`app/android`, `app/ios`, `internal/phone`)

`SPEC.md`, section 17, has the whole agreement between the core, the page and the two apps. Change it there first.

    make test-inside                                # all Go tests, built as for a phone
    go run packaging/phone/try.go android 5210      # the page as the app has it, in a browser, with the demo
    make android iphone

- The build tag `inside` is what makes a phone's build: `internal/shell` instead of `/bin/sh`, `internal/ffmpeg` with the libraries linked in, no other programs. Code that starts a program needs an answer for it, see `host.OnPhone()`.
- `internal/shell` has its own `sed`, `grep`, `tr`, `cut` and so on, only with the options that ani-cli uses. An unknown option is an error, never ignored. When a new ani-cli needs more, the tests compare with the real tools: `go test -tags inside ./internal/shell`. A phone only accepts a newer ani-cli when every program in it is known (`anicli.Fits`).
- On Android, the page of a test build shows up in `chrome://inspect` of Chrome on a computer that adb is connected to. In the Simulator, use Safari's Develop menu.
- Go doesn't see environment variables that an app sets after the library was loaded. Use `phone.Config`.
