# Serifu

A local front end for [ani-cli](https://github.com/pystardust/ani-cli). *Serifu* (台詞) means a character's spoken lines.

**The idea.** Every other front end treats an episode as a picture with a play button. Serifu reads the subtitles, so it knows what is said and when. That one fact drives the scrubber, search, resume and the look.

**Files of record.** `web/src/lib/types.ts` is the API. `web/src/styles/tokens.css` is the palette and scale. `design/reference.html` (open `#home`, `#media`, `#player`; add `?theme=light` or `?hue=200`) is the look. If this document disagrees with those, they win. Do not edit them without saying so in your report.

## 1. Shape

```
browser (Solid, embedded in the binary)
   │  same origin, 127.0.0.1:4649
Go server (one static binary, standard library only)
   ├─ anicli     runs the user's ani-cli and reads what it finds
   ├─ relay      streams video from the server ani-cli found, with the headers ani-cli says to send
   ├─ subs       parses VTT/ASS/SRT into cues, ribbons and the line index
   ├─ meta       AniList, ani.zip, AniSkip, Jikan, all disk-cached
   ├─ store      library, progress, settings, saved lines
   ├─ external   mpv, IINA, VLC, Syncplay
   ├─ downloads  a queue over `ani-cli -d`
   ├─ door       the second way in, for phones (section 18)
   ├─ qr         the code a phone scans
   └─ demo       the whole app with openly licensed films, no ani-cli needed
```

**ani-cli is the only thing that finds video.** Serifu contains no scraper and no source hostnames. When a source changes, updating ani-cli fixes Serifu.

## 2. Driving ani-cli (verified against 5.2.4)

Run it with stdin closed and:

| env | value | why |
|---|---|---|
| `ANI_CLI_PLAYER` | `debug` | prints links instead of playing |
| `ANI_CLI_MENU` | path of our bridge | ani-cli calls `bridge "<prompt>"` with the choices on stdin and reads the pick from stdout |
| `ANI_CLI_HIST_DIR` | a fresh private dir per run | keeps the user's history clean, and tells us the AniList id it really picked |
| `ANI_CLI_LOG` | `0` | nothing in the system log |
| `TERM` | `xterm` | it calls `tput` |

- The bridge is our own binary reached by a symlink (`argv[0]` = `serifu-menu`). With no tty, ani-cli prefers `dmenu` then `rofi` if they exist, so put symlinks with those two names in a private dir at the front of `PATH`; all three names behave the same. Prompts arrive as any argument.
- `Select anime: ` gives lines `N title` (index and title only, no id). Pick the exact normalised match on any known title or synonym, else the closest. `Select episode: ` gives one number per line: record the whole list, return the wanted one. If it is not there return nothing; ani-cli exits 1 and we still have the list. Any other prompt returns `quit`.
- Lists with one line skip the menu entirely. Handle that for single results and films.
- So **one run yields everything**: candidates, episode list, links and the confirmed id. Never run it twice for one play.
- After a run the private `ani-hsts` holds `ep⇥al:<anilistId>⇥title`. If the id is not the one asked for, retry with the next candidate (max 3) and remember the winning choice on disk so later runs get it right the first time.
- Output, after ANSI codes: `All links:` then one line per quality and server, `1080p SERVER NAME >url|referer|origin|hls(1/0)|audioUrl|subtitleUrl`, then `Selected link:` and so on. Server names can contain spaces. The quality can be `default`. Audio and subtitle can be empty.
- Failures are the last coloured line: map `No results found!`, `No sources found for`, `Episode not released`, `Episodes not released yet!`, `Invalid episode selection`, `Blocked by cloudflare`, `Connection error` to `ApiError` codes.
- A run takes 2 to 10 s because it asks every server in turn. At most two at once; one for the person always goes ahead of a prefetch; identical runs share one process; a superseded prefetch is killed (whole process group). Timeout 45 s. Keep results 30 min in memory.

**Prefetch is what makes it feel instant.** The server prefetches the top resume item at start. The client asks for: the next unwatched episode after 400 ms on a title page, and the following episode at 50% of the current one. Nothing on hover. Off when `settings.prefetch` is false.

## 3. Relay

- `src` for a server is `/relay/{sid}/{server}/master.m3u8`: a master playlist we write, holding every quality of that server as a variant and the separate audio track as an `EXT-X-MEDIA` group. No external URL ever reaches the page.
- Child playlists are fetched and rewritten so every URI (segments, `EXT-X-KEY`, `EXT-X-MAP`, nested playlists) becomes `/relay/{sid}/u/{token}`. Tokens are unforgeable (HMAC with a per-process key), so the relay is never an open proxy.
- The dialer refuses loopback, private, link-local and multicast addresses after DNS resolution, on every hop including redirects. Demo and tests may opt out explicitly.
- Segments are often labelled `image/jpeg` or `text/html`. Ignore that label and send the right type by content (0x47 → `video/mp2t`, `ftyp`/`styp`/`moof` → `video/mp4`, `#EXTM3U` → playlist). Pass `Range`, `Content-Length`, `Content-Range` through. Stream with pooled buffers, never buffer a segment whole. One tuned `http.Transport` with keep-alive and HTTP/2. Cancel upstream as soon as the client goes.
- **Race.** Once links arrive, probe servers in parallel (child playlist, then the first 128 KB of one segment, 2.5 s limit). Return from `/api/play` as soon as the first healthy server has answered plus at most 150 ms for others; sort by `ms`. Finish the rest in the background.
- Server closed to the world: bind 127.0.0.1 only; reject any `Host` that is not 127.0.0.1/localhost with our port; reject writes whose `Origin` or `Sec-Fetch-Site` is not same-origin.

## 4. Reading subtitles

Parse once when first needed (also during prefetch), then keep `CueTrack`, `RibbonData` and a lowercase text block on disk per title, episode and language.
- **Spoken or not.** ASS: style names matching sign/title/op/ed/song/karaoke/note, or lines with `\pos`, `\move`, `\k`, or drawing mode are `signs`. VTT: cues with `line:` in the top third are `top`, and music marks (♪) are `signs`. Strip all tags and override blocks; keep italics as `i`; `\an7-9` is `top`; merge exact duplicates and back-to-back repeats.
- **Ribbon.** 480 buckets; value is characters per second in that bucket, scaled so the episode's 95th percentile is 9.
- **Finding a line.** Case, accent and punctuation insensitive; all words must appear, in order scores higher, exact phrase highest; then recency. Under 20 ms for 1,000 episodes: keep the normalised text in memory and scan it.

## 5. State

`os.UserConfigDir()/serifu/` (override with `--state`): `library.json`, `settings.json`, `saved.json`, `picks.json` written atomically and debounced; `cues/`, `stills/`, `meta/` caches. A corrupt file is set aside as `.bad`, never fatal.
- An episode is done at 90% or when the ending starts with less than 3 min after it. Finishing the last episode moves the title to `completed`; starting any moves it to `watching`.
- **Shared history with ani-cli.** With `syncHistory`, read `${ANI_CLI_HIST_DIR:-${XDG_STATE_HOME:-~/.local/state}/ani-cli}/ani-hsts` at start and whenever it changes, taking entries newer than ours; when an episode is finished here, write it there in ani-cli's own format (drop the old line for that id, append the new one, temp file then rename). Never lose lines we don't understand. Never create the directory if ani-cli has not.

## 6. HTTP

Reads are `GET`, writes are `POST`/`PUT`/`DELETE` with JSON. Errors are `ApiError`.

| | |
|---|---|
| `GET /api/home` | `Home` |
| `GET /api/find?q&more` | `Found`: whatever the words can mean, at once and from this computer. `more=1` asks AniList for the rest (section 16) |
| `GET /api/search?q&kind&person&genre&year&from&to&season&format&status&sort&page` | `SearchResult`. `sort`: `match` `trending` `popular` `score` `newest`. `genre` and `kind` repeat |
| `GET /api/media/{id}` | `Media` |
| `GET /api/media/{id}/chain` | `ChainItem[]` |
| `GET /api/week?from=<unix>` | `Airing[]`, seven days |
| `POST /api/play` | `PlayRequest` → `Session` |
| `POST /api/prefetch` | `PlayRequest` → 202 |
| `GET /api/cues/{sid}` | `CueTrack` |
| `GET /api/skips?id&ep&len` | `Skip[]` (empty when unknown) |
| `POST /api/progress` | `ProgressReport` → 204. Accepts `text/plain` for `sendBeacon` |
| `POST /api/mark` | `{id, ep, done}`; also `{id, upTo}` |
| `PUT /api/still/{id}/{ep}` | JPEG body, 800 KB at most → 204. From a phone `404` when the episode isn't in the library |
| `GET /stills/{id}-{ep}.jpg` | the captured frame |
| `GET /api/library` | `{items: Card[], history: Resume[]}` |
| `PUT /api/library/{id}` · `DELETE` | `{status?, score?}` → `Entry` |
| `POST /api/library/import` | `{user}` → `{added, updated}` from a public AniList list |
| `GET /api/quotes?q&limit` | `Quote[]` |
| `GET /api/saved` · `POST` · `DELETE /api/saved?key=` | `Quote[]` · `{id, ep, s}` → `Quote` |
| `GET /api/downloads` · `POST` · `DELETE /{key}` · `POST /{key}/retry` · `POST /{key}/reveal` | `Download[]` · `{id, eps[], mode, quality}` |
| `POST /api/external` | `{id, ep, mode, player, pos}` → 202 |
| `GET /api/settings` · `PUT` | `Settings` (PUT takes a deep partial) |
| `GET /api/doctor` | re-checks, `Doctor` |
| `POST /api/ani-cli/install` | fetches the official script from the ani-cli repository into our state dir (or updates that copy). Only on an explicit click |
| `GET /api/events` | SSE of `ServerEvent` |
| `GET /api/boot` | `Boot`, for development when the page comes from Vite |
| `GET /api/health` | `{app:"serifu", version}` |

Every external API is best effort with a 4 s limit: AniList is required for browsing (its limit is 30-90 requests a minute, so batch, cache and honour `Retry-After`), ani.zip gives episode titles and stills, AniSkip gives openings and endings, Jikan gives filler flags and is often down. Serve stale cache at once and refresh behind it (home 10 min, search 1 h, media 6 h or 1 h while airing, chain 7 d, skips 30 d). Nothing about the user is ever sent out; the User-Agent is `Serifu/<version>`.

**Colour.** From AniList's cover colour: convert to OKLCH; `hue` is H, `tint` is `clamp(C / 0.12, 0, 1)`; no colour gives `{215, 0.4}`.

## 7. What people can do

**Home** is the show you were watching, paused: the captured frame, and on it the last line you heard, the name, Resume, *Episodes* and download, with the ribbon along the foot. Clicking anywhere on the frame resumes. Below: *Keep watching*; *Out today* in local time with a now-marker; *Tonight*; *Popular this season*, *Trending*. With nothing to resume, the top trending show takes the stage and the subtitle says `Nothing paused yet. Pick something.`

**Tonight.** "I have 1 h 30 tonight. That's four episodes, done by 22:47." Drag either underlined value or use arrow keys. It fills the time from what you're watching, continuing episodes first, one show at a time in rotation, minus skipped openings and endings and adjusted for speed. *Start* plays them in order.

**Search** (⌘K, `/`) shows titles as you type, with commands after them. Starting with a quote mark searches lines from everything you've watched and jumps to that second.

**Title page.** Resume or play, sub/dub, download, list status, score; open in another player, trailer and AniList behind "…". Episodes with stills and progress, in as many columns as fit, each with its own download button. Over 50 episodes: groups of 100 plus a jump-to box. *Watch order* shows the franchise. **Nothing is given away by default.** *Hide spoilers* (on) covers titles, stills and descriptions of episodes not yet started, and script and scrubber lines past the furthest point reached. *Episode labels* (off) is the only thing that shows filler and recap marks.

**Player.** See section 9.

**Browse** (filters live in the URL), **Week** (seven columns, *only mine*), **Library** (watching, planned, paused, completed, dropped, history, saved lines; AniList import), **Downloads** (what is under way, what is here by show, space; section 14), **Settings** (playback, subtitles with a live preview, downloads, ani-cli and tools, data).

**First run.** If ani-cli is missing, everything except playing works, and Play opens one clear panel: *Get ani-cli* (one click, our own copy) or the Homebrew command to copy.

## 8. Look and words

A quiet dark room with one bright thing in it. The pictures and what is playing carry the colour; everything else stays out of the way, lines up, and is easy to hit. (`design/reference.html` shows the first look. Where it differs, this section wins.)

**Signatures**, used only for what they mean:
1. **「 」** Corner brackets mark the picture in focus: hover, keyboard focus, current selection, and the logo. Plain controls get a 2 px `--now` outline.
2. **Voice.** `--say`, bold, yellow, black edge. Only for spoken lines, and the few times the app itself speaks: empty states and first run. Small lines on a light page are amber without the edge.
3. **Ribbon.** Dialogue over time: in the player's scrubber, and under the paused episode on Home. Never drawn empty. Small progress is a plain line (`.prog`) in `--show`.
4. **Mincho** native titles, system fonts. Down the side of the big picture on Home when there is room (over 1100 px), across under the name on a title page. Left out when it isn't in Japanese or only repeats the name.
5. **The room takes the show's colour.** Surfaces are nearly neutral; `--show` is the full colour, for progress, the current tab and downloads under way. Both ease over 420 ms. Without a show the room is at rest: warm paper, hue 75, tint 0.15, and `--show` is then close to ink. So switches, sliders, tabs and the rail are neutral there, never a colour of their own.
6. **One show among others wears its own colour** (`.its`, `--own`): the progress line on its picture, and the dot that says a release is on your list.

Yellow means *spoken* or *now*. Nothing else is yellow.

**Layout.**
- *Rail*, 84 px, on the left: an icon over a word for Home, Browse, Week, Library, Downloads, and Settings at the foot. The current one stands on a raised square. Downloads shows the ring of what is under way. On a phone it is a bar of five along the bottom, and Settings is in the top bar.
- *Top bar*, 56 px, fixed: back and forward (in the app only), then search. Clear over a picture until the page is scrolled, then solid. No content is ever under the search field at rest except a picture.
- *Page head*: the name of the page in `--t-2xl`, with its controls on the same line at the right.
- Content uses the width. Text columns stop at 68 characters, but something useful stands beside them.
- Spacing comes in `--s1` to `--s8`. Things that belong together are 8 to 16 px apart, sections 56.
- *First run* (`pages/Welcome.tsx`): Home before anything was watched. Six shows written down in the page, so it needs no answer from anybody: art, two lines that spoil nothing, Play episode 1, More about it, and Sub or Dub asked in passing. Everything lies on one place, so nothing moves from one show to the next. Nothing turns by itself. A row of popular shows is partly in view at 1280 x 800.
- *Week*: seven columns from 1200 px, below that a row for each day. In narrow columns the name goes under the picture and has the whole column.
- *An empty place* says what goes there in one line, offers the next step, and has a row of shows below (`ui/Suggest.tsx`) when there is nothing else on the page.
- *Scrollbars* are thin and in the page's colours, and their room is always kept, except in the player.
- One primary button per view (`.go`). The next in weight are `.btn`, and what can be said with a known sign is a `.tool` (icon, 40 px, with a title and a label).

**Parts** (all in `base.css` and `ui/`; pages arrange them and add as little as they can): `.go`, `.btn`, `.btn.small`, `.tool`, `.seg`, `.pick`, `.field`, `.tabs`, `.chips`, `.panel`, `.prog`, `.night`, `Menu`, `Dialog` with `.sheet`, `Pic`, `Poster`, `FrameCard`, `DownloadButton`, `Empty`, `Failed`.

**Rules.** Text on a picture sits on a scrim in a `.night` block, so it is light in both themes. No other gradients, no glass. A shadow (`--lift`) only under what floats: menus, sheets, toasts. No pill badges, no icons beside headings, no eyebrow labels, no all caps. Body text is `--ink` or `--ink-2`; `--ink-3` is for what can be missed. Nothing under 12 px. Low-resolution art is never blown up past twice its size: it is shown small on a dark blur of itself. Shelves show whole rows only.

**Motion** says what changed and is over quickly. Presses answer at once (`:active` settles by 2%). Hover and menus under 150 ms, view transitions for poster to title page and picture to player, the download ring fills smoothly, one ribbon draw-in on load. Pictures fade in over 200 ms the first time they are seen. What stands in for a page that loads has the shape of what comes. All of it off with `prefers-reduced-motion`.

**Words**: sentence case, short, plain, active. Buttons say what happens (`Skip opening`, `Resume 12:41`). Times are local and relative when near ("in 40 min", "last night"). Errors say what happened and what to do, with a button that does it. One word for one thing. Names that differ between systems come from `lib/platform.ts`. No em dashes, no exclamation marks, no "Oops". Nothing that spoils: no filler or recap captions unless `episodeLabels` is on.

Works from 360 px to 2560 px, dark and light, by mouse, touch, or keyboard alone. Real links for navigation, real buttons for actions, labelled controls, a live region for player messages, 4.5:1 text contrast, touch targets of 44 px on phones.

## 9. Player

- hls.js (full build, loaded only here), native HLS where MSE is missing, plain `<video>` for files. Player settings: `maxBufferLength` 60, `backBufferLength` 60, start at the preferred quality. Change server or sub/dub in place, keeping the time. On a fatal error try the next server without being asked and say so in one line; when all fail re-ask with `fresh`; then show the error with *Try again* and *Open in mpv*.
- **Paints before the stream exists.** Shows a picture that gives nothing away, the ribbon and the last line at once while ani-cli looks, with an honest status ("Asking ani-cli for servers, 3 s").
- **Scrubber.** The ribbon at full detail (each bar is one line: width is duration, height is speed of speech), openings and endings as ticks, buffered range on the baseline. Hovering shows the time and *the line spoken there*, up to the furthest point reached. Drag, click, arrow keys. Drawn to canvas once per size; playing only moves a clip and the playhead (transform, no redraw).
- **Script** panel: every line up to the furthest point reached, the current one in the voice, follows along until you scroll, click to jump, filter, save a line. Notes gaps over 30 s ("42 seconds without dialogue").
- Subtitles drawn by us so they can be styled, moved, delayed and selected; they rise when controls show.
- **Hear it again** (`R`): jump to the start of the current or previous line. `Shift+←/→` steps line by line.
- **Skip talk-free stretches?** No. But `N` jumps to the next line when nobody is speaking.
- Skip opening/ending/recap button, or automatic. End card at the ending: next episode with a 10 s countdown ring, already prefetched; skips filler when set, without saying so.
- **Night audio**: Web Audio compressor so speech is clear and explosions aren't. Created on first use only.
- Speed 0.5-3 (pitch kept), picture in picture, fullscreen, capture frame (`S`, with subtitles drawn in), volume with boost to 150%, sleep after this episode, open here in mpv/IINA/VLC.
- Media Session metadata and handlers. Screen stays awake while playing. Controls hide after 2.5 s without input.
- On pause and on leaving, store a frame (JPEG, 1280 wide, q 0.82, off the main thread) and the last line, so Home shows it.
- One line hands over to the next: the old one leaves in the frame in which the new one comes, even when the file lets them overlap by up to 0.25 s. Longer overlaps are two people talking, and both lines stay.
- Keys: `Space/K` play, `J/L` 10 s, `←/→` 5 s, `Shift+←/→` line, `R` again, `↑/↓` volume, `M` mute, `F` fullscreen, `P` picture in picture, `C` subtitles, `T` script, `S` capture, `A` night audio, `Shift+N/B` next/previous episode, `N` next line, `,/.` frame, `</>` speed, `0-9` position, `?` list, `Esc` back.

## 10. Speed budgets (checked by `make check`)

| | |
|---|---|
| First JS (gzip) | ≤ 38 KB, player and hls.js apart |
| Player JS (gzip) | ≤ 29 KB, and hls.js ≤ 132 KB |
| CSS (gzip) | ≤ 14 KB on any page (the first sheet plus that page's own) |
| Fonts | one file, 44 KB |
| Home, local, warm | first contentful paint < 250 ms, no request needed before it |
| Route change | < 100 ms with data prefetched |
| Playing | no long tasks over 50 ms, no React-style rerenders on `timeupdate` |
| Server | start < 60 ms, idle < 40 MB, cached API p50 < 2 ms |
| Prefetched play → first frame | < 1 s |

How: data inlined in the page; the page embedded once, as it is, since it never crosses a network; hashed files cached for good; routes split and loaded when their link is touched; `content-visibility` on long lists; images with fixed ratio, lazy, `srcset`, cover colour behind; no layout reads in scroll or time handlers.

## 11. Ownership

| who | files |
|---|---|
| Backend | everything outside `web/`, `design/`, `docs/`, plus `web/embed.go`, `Makefile`, `README.md` |
| App | `web/` except the next row. Owns `package.json`, Vite config, router, stores, shared UI, pages |
| Player | `web/src/player/**`, `web/src/ui/Ribbon.tsx`, `web/src/ui/Say.tsx`, `web/src/lib/cues.ts` |

Shared component contracts:

```ts
// ui/Ribbon.tsx: canvas, resizes itself, redraws on theme or hue change, draws once when it scrolls near
<Ribbon data={RibbonData | undefined} pos={0..1} size="big" | "small" animate?={boolean} />
// ui/Say.tsx: the voice
<Say text={string} size?="hero" | "player" | "inline" />
// player/index.tsx: default export, lazy route /watch/:id/:ep?mode&t&queue
export default function PlayerPage(props: { id: number; ep: string; mode?: Mode; t?: number; queue?: string }): JSX.Element
// lib/router.ts (App): navigate(path, {replace?, transition?}), back(), <A href>, useRoute()
// lib/api.ts (App): api.play(req, signal), api.prefetch, api.cues(url), api.skips, api.progress, api.beacon, api.still, api.save, api.external … throws ApiFailure {code, message, hint}
// lib/state.ts (App): settings(), setSettings(deepPartial), doctor(), on(eventType, fn), setRoom(color), toast(text, action?)
```

Stack: solid-js 1.9 (not 2.x: `vite-plugin-solid` needs 1.x), Vite 8, TypeScript, hls.js. No other runtime packages in `web/`, none at all in Go. Ports: app 4649, Backend tests 4651, App 4652 with Vite 4653, Player 4654 with Vite 4655.

## 12. The Mac app

`Serifu.app` is a small Swift program (`app/`) with one window, a system WebKit view and the same Go server inside (`Contents/Helpers/serifu`). No Electron, no browser tab, no terminal. `make app` builds `dist/Serifu.app` for this Mac, signed ad hoc. macOS 14 and later. The command line version stays and shares the same library.

**Starting.** Window and server start at the same time. The window shows at once in the colour the page last had, never white. Target: under 500 ms from click to Home, warm.

**Server flag `--app`** (only the app uses it). Prints one line of JSON on stdout, then nothing more: `{"url":"http://127.0.0.1:4649","joined":false,"version":"0.2.0"}` or `{"error":"..."}` with exit 1. Never opens a browser. Stops as if by SIGTERM when stdin ends, so it can't outlive the app.
- Port 4649, so that what the page keeps in the web view stays. If something else has it, any free port.
- One library, one server: the `lock` file holds the port of the copy that owns it. A second copy, app or command line, finds the first by it, checks `/api/health`, and joins (`joined: true`, exits 0) instead of failing. A copy with another version is not joined: `{"error":"older","url":...,"version":...}`, and the app says that Serifu is still running in a terminal, with *Try again*.

**Page and window.** The app sets `<html data-app="mac">` before the page's own scripts run and adds `window.webkit.messageHandlers.serifu`.

| page → app `postMessage(...)` | |
|---|---|
| `{type:"drag"}` | mouse went down on empty space at the top: move the window |
| `{type:"zoom"}` | double click there: what the system does for title bars |
| `{type:"room", bg:"#0f1a12", dark:true}` | background and appearance, once settled |
| `{type:"player", open, playing, controls}` | for menus, and the traffic lights hide with the player's controls |
| `{type:"badge", n}` | running downloads, on the Dock icon; 0 clears |
| `{type:"folder", dir}` | choose a folder; the answer is the event `serifu:folder` (section 14) |

App → page: `window.dispatchEvent(new CustomEvent("serifu:do", {detail: name}))` with `search home browse week library downloads settings back forward reload play next-episode previous-episode back-10 forward-10 next-line previous-line again script subtitles night-audio pip save-picture download louder quieter mute shortcuts`. Before quitting: `await window.serifuLeave?.()`, half a second at most, which saves the place.

**The top left 80 x 56 px belongs to the traffic lights**, centred on the top bar (y = 28, the first one's left edge at 14), except in full screen (`data-app="mac-full"`). The logo gives way to them; on narrow windows the search moves right. What is empty in the top 56 px drags the window on every page.

**Native things.** Menus with the usual keys (⌘, settings, ⌘F and ⌘K search, ⌘1-5 pages, ⌘[ ⌘] back and forward, ⌃⌘F full screen, ⌘M, ⌘W, ⌘Q) and a Playback menu that is only enabled in the player; the player's single-letter keys are shown there but handled by the page. Media keys and Now Playing through Media Session. Pictures saved with `S` go to `~/Pictures/Serifu`. Links to other sites open in the person's browser. Closing the window quits; with downloads running it asks first. A crashed web view reloads, a crashed server restarts, both without a word if they recover.

## 13. Finding an episode, quickly

Measured on ani-cli 5.2.4: 7.0 s, 11 requests one after another. Search 0.5 s, the show's page for its episode list 0.7 s, the episode's page 0.5 s, then every server's playlist in turn, 4 to 5 s. Serifu then fetched the same playlists again, all at once.

ani-cli keeps doing all the finding and all the reading of its source. Serifu only stands where `curl` is: ani-cli picks the first of `curl_firefox135`, ... it finds on PATH, and each run already has a private directory at the front of it. There our binary answers under every curl name the script mentions:

1. **The site** (the host of the run's first request) goes to the real curl, unchanged. Answers to the search (7 days) and the episode list (7 days for a finished show, 3 hours for one that airs) are kept in `pages/` in the state directory, so a known show skips both. The episode's own page is never reused.
2. **The servers** (every other host) are not fetched. ani-cli gets a stand-in playlist and passes on the address with its headers and subtitles, as it does for any playlist without variants. The relay tries each as soon as ani-cli names it, all at once, and reads heights and variants from the real playlists. After the first good one the others get 50 ms more when a person waits, 400 ms when nobody does.
3. **It has to fail safe.** If a quick run gives nothing that plays, the same search runs again plainly, without the stand-in, before anyone sees an error. If plain works where quick did not, quick is off for that ani-cli version for a day. `SERIFU_PLAIN=1` turns it off. Nothing in the code names a source, a host or a page format.
4. **On Windows the script runs inside Serifu** (`internal/anicli/within.go`). One lookup starts 220 to 510 small programs, a copy of the shell for every `$(...)` and one for each `sed` or `grep`. A Mac needs under 1 ms for each and Windows 10 to 40, more with a virus scanner. The shell of the phone apps (section 17) needs none of them. `curl` is Serifu itself then, over one connection that stays open; what that doesn't get, the real `curl.exe` is asked for, and from then on only that. One that acts as a browser (`curl_firefox135` and so on) always comes first.
   - As long as this shell has not found an episode with this very ani-cli, a lookup that fails is repeated with busybox before anyone sees an error. If busybox finds it, busybox has the next day. Once it has (`pages/shell`), its word counts.
   - Not on Macs and Linux: there it would save 0.1 to 0.3 s and add half a megabyte to each program. `-tags ownshell` with `SERIFU_SHELL=own` tries it anywhere, `SERIFU_SHELL=system` turns it off on Windows.
   - `serifu.log` has a line for each lookup: how long ani-cli took, and how long the servers.

Reached on real lookups: known show 1.7-1.9 s, new show 2.7-3.0 s, looked up ahead 0.1 s, from click to the first video. What is left is the source's own answer, about 0.5 s a page, and ani-cli's shell work. 1 request for a known show and 3 for a new one, where ani-cli alone makes 11.

At start the two likeliest next episodes are looked up, the second only if its show is known. The library is saved within 0.4 s of a change; with more than 1,000 shows a position may wait 25 s, because each save writes everything.

## 14. Downloads

A downloaded episode is an episode: it plays in Serifu, with its subtitles, script and place, and needs neither ani-cli nor the internet.

**One press.** `DownloadButton` (one component, everywhere) stands on every episode, on the title page, in the player and on Home. A press queues that episode in the page's language (sub or dub) and in `settings.downloadQuality`, with no dialog. It then shows its own state in place:

| state | looks | a press |
|---|---|---|
| none | arrow onto a line | queues it |
| queued | the arrow in a dotted ring | opens a menu: Stop |
| finding | a ring that turns | the same |
| downloading | a ring that fills, the arrow inside | the same, with percent, speed and time left |
| held | the ring stands still | the same, saying "Waiting for the server" |
| done | a tick on a line | menu: Play, Show in Finder, Delete the file |
| failed | an exclamation mark in `--bad` | tries again; the reason is its title |

*Download…* on the title page opens the sheet for several at once.

**Server.**
- `POST /api/downloads` without `quality` takes `settings.downloadQuality` (default `best`).
- `POST /api/play`: when that episode and language is downloaded and its file is there, the session comes back at once with one server, `{name:"file", label:"This Mac", "This PC" or "This computer", kind:"mp4", local:true, ok:true, ms:0, src:"/api/file/<key>"}`, and no ani-cli runs. `fresh: true` goes past it to the internet. Prefetching such an episode does nothing. Opening one in mpv, IINA or VLC hands over the file.
- `GET /api/file/{key}`: the video, with ranges. Only files the queue wrote, by key, never by path.
- Subtitles: when a download finishes they are read out of it and kept like any others, so the ribbon, the script and line search know the episode. If a session's cues are missing they are read from the file then.
- `DELETE /api/downloads/{key}?file=1` deletes the file as well. It only ever removes a regular file that this queue wrote and that is still inside the folder it was written to, then the show's folder if that is empty.
- `GET /api/downloads/space` → `{dir, free, used}` in bytes; `used` counts the files in the list. `POST /api/downloads-folder/open` opens the folder.
- `missing: true` on a finished one whose file is gone.
- `speed` and `eta` are words ("24 MB/s", "3 min"), made in `internal/downloads/words.go`.
- **Subtitles.** A subbed episode that came without a subtitle track gets the file of another server, next to the video under the same name.
- **Manners.** ani-cli takes the first server listed, wants 16 pieces at once, and repeats every refused one at once, for ever. Some servers allow about 30 pieces a minute and then answer 403, later 429. Serifu stands in as `yt-dlp` and fetches by itself (`internal/fetch`, section 15): 8 at once, and after a refusal the whole download pauses, not just that piece. Then one request tries alone, with waits that double up to 30 s, and after 12 refusals in a row it gives up. When a server refuses and nothing new has come for 3 s, the download leaves it: ani-cli runs again, and our curl makes that server look dead, so ani-cli picks the next one with its own subtitles. After three, or when no other has the episode in the chosen quality, it stays with one, 2 at once, and shows `held: true` while it waits. When it gives up there too, the download fails and says why; it must not fall through to ffmpeg, which leaves out the pieces it can't get.

**App.** *Playback > Download Episode* (`D`, does `download`), *Go > Downloads* (⌘5, does `downloads`). The page may post `{type:"folder", dir}`; the app shows an open panel for a folder and answers with the event `serifu:folder`, `detail` the path, or nothing when cancelled.

## 15. Windows, Linux, and packages that stand alone

Someone gets one file in a chat, opens it, and watches. Nothing else has to be installed, no terminal, no questions about tools. Every package is **under 10 MB**, so it can be sent anywhere.

| file in `dist/packages/` | holds |
|---|---|
| `Serifu for Windows.zip` | `Serifu Setup.exe` and `How to install.txt` |
| `Serifu for Mac.dmg` | `Serifu.app` (Apple silicon and Intel), a link to Applications, `How to install.txt` |
| `Serifu for Linux.AppImage` | runs as it is |
| `serifu_<version>_amd64.deb` | for Debian, Ubuntu and Mint |

**Inside each one:** the program with the page in it, `ani-cli` (the official script, fetched when the package is made and never kept in this repository), and a small `ffmpeg` built from source with only what is used (LGPL, no network, no encoders but subtitles). Windows also has `busybox.exe` as the shell for ani-cli. yt-dlp is not needed any more: Serifu fetches videos itself. Licences and where to get the sources go in `Licences.txt`.

**`internal/host`** is the only Go package that knows which system it is on (besides build tags in the two `cmd`s). Standard library only.

```go
func ToolDirs() []string                 // bundled tools, next to the program: tools/ on Windows and Linux, ../Helpers and ../Resources/tools in Serifu.app. Only ones that exist
func Quiet(cmd *exec.Cmd)                // no console window on Windows. Every exec in Serifu goes through this or Group
func Group(cmd *exec.Cmd)                // Quiet, and stopping it (Cancel) stops everything it started: a process group, or a job object
func EndGroup(cmd *exec.Cmd)             // stops what is left of it after Wait
func Detach(cmd *exec.Cmd)               // outlives Serifu
func Open(target string) error           // an http(s) address in the browser, or a folder in the file manager
func Reveal(file string) error           // the file manager with the file marked
func Free(dir string) (int64, error)     // bytes
func Lock(f *os.File) (got bool, err error) // without waiting; let go when f closes
func Running(program string) bool
func LibraryDir() (string, error)        // Mac: Application Support/serifu. Windows: %LocalAppData%\Serifu. Linux: $XDG_CONFIG_HOME/serifu
```

**`internal/serve`** is the whole server without a window; `cmd/serifu` (terminal, and inside Serifu.app) and `cmd/serifu-app` (the window on Windows and Linux) both use it.

```go
func Bridge()                            // first thing in every main: when ani-cli started this process as a stand-in, does that and exits
type Config struct {
	Port, DevPort  int                   // Port 0 means the usual one
	AnyPort        bool                  // take any free port when Port is taken
	State, AniCli  string                // "" means the usual place
	Demo           bool
	Fault, Version string
}
type Older struct{ URL, Version string } // an error: a copy with another version has the library
func Start(ctx context.Context, c Config) (*Server, error) // returns as soon as the page can be opened
func (s *Server) URL() string
func (s *Server) Joined() bool           // another copy has the library, and this is its page
func (s *Server) Downloading() int       // how many are under way or waiting
func (s *Server) Viewers() int           // pages that listen to /api/events
func (s *Server) Wait() error            // until ctx is done and all is saved
func Forget(state string, library, downloads bool) error // for the uninstaller: only what Serifu wrote itself, never while a copy runs
```

**ani-cli anywhere.** The stand-ins (section 7) are links to our own program: symbolic ones, or hard links on Windows, or copies where those fail. Names are compared without `.exe`. Windows runs the script in its own shell, and with the bundled `busybox sh` where that fails (section 13). When there is no real `curl`, Serifu answers for that too, in Go. The bundled ani-cli is used unless the system's or our own newer copy is newer; when the one in use is ours, a newer official one is fetched at most once a day in the background, checked as section 7 says, and used from the next lookup on (*Settings > Keep ani-cli up to date*, on by default).

**Fetching videos** (`internal/fetch`). Serifu stands in as `yt-dlp` on every system and does the work itself: playlists with variants, byte ranges, `EXT-X-MAP`, AES-128, separate audio, and plain files. 8 pieces at once (2 when calm), waits that double up to 30 s, 12 tries. It prints what yt-dlp would, so the queue follows it the same way, and then has ffmpeg copy the result into an mp4. It never leaves out a piece: all of it or an error. It also stands in as `ffmpeg` when ani-cli gives that a web address. The relay's rules on addresses hold here too.

**The window on Windows** (`cmd/serifu-app`, WebView2 through `github.com/wailsapp/go-webview2`, no cgo). One process, no console. Shows at once in the last colour, never white. `<html data-app="win">` before the page's scripts, and `window.webkit.messageHandlers.serifu` as on the Mac, so the page is the same. The system's own title bar in the page's colour (`room`), light or dark. Keeps its size and place, on screens that still exist. F11 and the player's button for full screen. No browser keys, status bar, autofill or developer tools. A second start brings the first window forward. Closing quits; with downloads running it asks first. Running downloads show on the taskbar. Links to other sites open in the browser. Media keys work. Without the WebView2 runtime it says so and offers to get it.

**The window on Linux.** Serifu starts its server and opens the page as an app window of the Chromium-like browser it finds (Chrome, Chromium, Brave, Edge, Vivaldi, also as Flatpak or Snap), with a profile of its own, and quits when that window closes. Without one it uses the default browser, and quits a minute after the last page is closed, unless something is downloading.

**Keys** (`web/src/lib/platform.ts` has the words that differ). Where there are no menus the page handles them: Ctrl+K and Ctrl+F search, Ctrl+1 to 5 pages, Ctrl+, settings, Alt+← → back and forward, F11 full screen, Ctrl+R reload, Ctrl+/ shortcuts.

**The Windows installer** (NSIS, `packaging/windows`). For this person only, so no administrator question. One page with one button, a progress bar, then *Open Serifu*. Installs to `%LocalAppData%\Programs\Serifu`, adds a Start menu entry and a desktop shortcut, closes a running Serifu first, and installs the WebView2 runtime when it is missing. Installing over an older version keeps the library. The uninstaller is in Settings > Apps. It has two separate choices, to delete the library and to delete downloaded episodes, both off. `/S` installs or uninstalls silently and always keeps both.

**Not signed.** Nobody here has a paid certificate, so Windows says "Windows protected your PC" (*More info*, *Run anyway*) and macOS wants *Open Anyway* in Privacy & Security, once. `How to install.txt` says so in four lines. Nothing in Serifu tries to get around these.

**Built and tested** by `.github/workflows/packages.yml` on real Windows and Linux, against a made-up source on the same machine: never the real one. Programs for that are built with the tag `rig`, which lets Serifu talk to this computer's own addresses when `SERIFU_RIG` is set, and lets a test drive the window. Packages never hold such a build, and packaging checks it.

## 16. Search

**The promise.** Whatever somebody types, the thing they mean is on the first screen, while they type, also offline and also with mistakes in it. In 0.4 a title was found when AniList's own search knew every whole word of it: 19 of 54 ordinary queries, 0 of 8 with a typo. From now on Serifu knows all titles itself, and the internet only adds to that.

**What can be found**

| | Where it comes from |
|---|---|
| Shows, by any of their names, in any script | the catalogue, plus every show this computer has met |
| An episode: `frieren 10`, `aot s3 e5` | the query itself |
| Shows by kind: `mappa`, `cooking fantasy`, `romance 2016`, `films by ghibli`, `spring 2024` | the catalogue |
| Characters and people: `levi`, `miyazaki` | AniList, ranked here |
| Lines that were heard, no quote mark needed | the subtitles (`"` still means: lines only) |
| Episodes by title | shows in the library. Only watched ones, unless *Hide spoilers* is off |
| Pages, commands and single settings: `subtitle size`, `autoplay` | the page |

**What it forgives.** Letters missing, doubled, swapped, wrong or next to the right one on a keyboard. Words joined, split, left out, added or in another order. Half a word at the end. Accents, case, punctuation, width. Romanisation: `ou oo ō o`, `si shi`, `tu tsu`, `zi ji`, `wo o`, `n m` before `b p`, `l r`, `v b`, long and double sounds. Kana for romaji and the other way round. Numbers in every form: `2`, `II`, `two`, `2nd`, `second`, `s2`, `season 2`, `part 2`. Letters for a name: `fmab`, `hxh`, also ones that nobody listed. Words that only ask: `watch`, `anime`, `online`, `english dub`, `episode`. They count when a title has them.

**What it must not do.** Give a wrong thing first when the right one was typed exactly. Correct a query of one or two letters. Bury the first season under its sequels, films and specials: `attack on titan` is the series of 2013, and the rest follows in order. Move rows that are on screen when more arrives. **Spoil**: no kind of show that tells how it ends or turns (deaths, loops, betrayals, memory, "tragedy"), no names that AniList marks as spoilers, no pictures or descriptions of characters, no line that wasn't heard yet.

**`internal/find`** knows nothing of files, network or HTTP. Standard library only.

```go
type Doc struct {               // a show, as search sees it
	ID        int
	Names     []string          // the best first: English, romaji, then the others
	Format    string            // as AniList has it: TV MOVIE OVA …, "" when unknown
	Year      int
	Season    string            // WINTER SPRING SUMMER FALL or ""
	Eps       int
	Weight    float32           // 0 to 1: how well known
	Kinds     []string          // "cooking", "romance", "studio:mappa"
}
func Open(data []byte) (*Index, error)        // the catalogue
func (x *Index) Put(docs ...Doc)              // shows met since. Replaces by ID, keeps names it had
func (x *Index) Drop(ids ...int)              // AniList doesn't have them, or they are for adults
func (x *Index) Doc(id int) (Doc, bool)
type Ask struct {
	Text  string
	Limit int
	Mine  func(id int) float32  // 0 to 1: how close to the person. nil is fine
}
type Answer struct {
	Hits  []Hit                 // shows, the best first
	Kinds []Kind                // "Fantasy", "MAPPA", "2016": what else the words can mean, the best first
	Sure  float32               // 0 to 1: how likely the first hit is what was meant
	Loose []string              // other ways to ask a search that needs whole, right words, the best first
}
type Hit struct {
	ID    int
	Name  string                // the name that matched
	Marks [][2]int              // which parts of it, in UTF-16 units, as the page counts
	Ep    string                // "10", when an episode was asked for as well
	Score float32               // comparable within one answer, and with Rate
	Exact bool                  // nothing had to be forgiven
}
type Kind struct {
	Label string                // "Romance, 2016", "By MAPPA"
	Terms Terms                 // for List
	Count int
	Score float32
}
type Terms struct { Kinds []string; Format string; YearFrom, YearTo int; Season string }
func (x *Index) Find(a Ask) Answer
func (x *Index) List(t Terms) []int           // all of a kind, the best known first
func Rate(query string, names ...string) (score float32, name string, marks [][2]int) // the same measure for something that isn't in the index
type Words struct{ … }                        // a vocabulary, for the lines
func (w *Words) Add(word []byte) uint32
func (w *Words) Near(word string, last bool) []Near // words it may be, the closest first. last: may be half typed
type Near struct{ Word uint32; Cost float32 } // 0 is the same
```

An `Index` is safe for many readers and one writer, and a `Find` never waits for a `Put`.

**The catalogue** is `internal/find/titles.txt`, made by `packaging/titles` from [anime-offline-database](https://github.com/manami-project/anime-offline-database) (ODbL 1.0, week 27 of 2026, the last one). Plain text, one show a line, with its licence and source in the first lines, because whoever gets Serifu also gets this database and may use it. About 20,600 shows. Names that add nothing to search are left out. Kinds come from a list written by hand, of settings, activities and genres that give nothing away. Nothing is taken from AniList in bulk: its terms forbid it, and we keep to them.

**`GET /api/find?q=&more=1`** → `Found` (`types.ts`). Without `more` it answers from this computer alone, in 10 ms. With `more=1` it also asks AniList, once, for: cards of the shows found that aren't known yet, titles newer than the catalogue, characters, people. `meta` keeps every card it has met, so that a second search needs nothing. An answer that AniList didn't give in time is left out and never an error. What a search needs of AniList's 30 requests a minute is at most one for each `more=1`. When it failed, `more` stays true and the page asks again after 5, 20 and 40 seconds, as long as the words are the same.

`GET /api/search?q=…` (*Browse*, and "Show all") goes through the same index, so that filters and typos work together. `GET /api/quotes?q=` keeps its form and gets `marks`.

**Lines** forgive in the same way: words with mistakes, other endings (`run`, `running`), left out little words, contractions, `2` for `two`, and a sentence that is spread over two subtitles. Exact words in order come first, always.

**The page.** The first answer is drawn as it is typed, without waiting. `more=1` is asked for after 180 ms of rest. What it brings fills in covers and is added below in its group; nothing above the pointer or the chosen row moves. The group with the best hit leads. Matched letters are marked. When a show was found by another name than the one shown, that name is on its second line. When nothing fits exactly, the closest is shown as if it were right, without a lecture.

**How good it is** is measured, not felt: `go test ./internal/find -run Quality -v` prints the share of queries whose right answer is first and among the first five, for every kind of mistake, and fails when one falls below its bar. Mistakes are made by a seeded generator from the 1,500 best known shows, and there is a list written by hand.

| Queries | First | First five |
|---|---|---|
| Exact names, any language | 97 % | 99.5 % |
| One mistake | 92 % | 98 % |
| Two mistakes, 9 letters or more | 85 % | 95 % |
| Half typed (two thirds of the name) | 85 % | 96 % |
| Joined, split, other order, words added | 93 % | 98 % |
| By ear (other romanisations) | 85 % | 95 % |
| Seasons and parts | 90 % | 97 % |

**Budgets** on an M-series Mac: `Find` 5 ms at the 95th percentile over those queries, `/api/find` 10 ms, lines 20 ms in 1,000 episodes. Ready 200 ms after it is first wanted, and it is first wanted when the search window opens, so that starting takes no longer and no more memory. 45 MB more memory at most, and 80 with 1,000 episodes of subtitles. The catalogue at most 5 MB, and 1.4 MB as LZMA. Every package stays under 10 MB: the page is embedded once, uncompressed (it never crosses a network), and in the Mac app page and catalogue lie once in Resources instead of in both halves of the program.

## 17. Android and iPhone

Two apps that stand alone, like the packages of section 15, and are not in any store: `Serifu for Android.apk` and `Serifu for iPhone.ipa`. Same page, same Go code, no other computer needed. Android 8 and later on 64-bit ARM; iOS and iPadOS 17 and later. Each file under 10 MB.

**One process.** A phone doesn't let an app start programs, so everything that is one elsewhere runs inside: builds with the tag **`inside`** have the shell for ani-cli (`internal/shell`, on `mvdan.cc/sh`, with our own sed, grep and so on, compared with the real ones in its tests), the stand-ins as functions, and ffmpeg's libraries (`internal/ffmpeg`). Computers never get such a build, but it runs there, and `make check` runs all tests with it too. The shell library needs corrections that `packaging/phone/shell.go` makes in a copy.

**The core** is `internal/phone`: one server on 127.0.0.1, usual port 4649. `cmd/serifu-phone` makes a C library of it with four functions:

| | |
|---|---|
| `char *SerifuStart(const char *config)` | `phone.Config` as JSON → `{"url":"http://127.0.0.1:4649/?key=…"}` or `{"error":"…"}`. The app calls it at the start and each time it comes to the front, off the main thread: a server that still answers stays, a lost port is opened again |
| `char *SerifuNext(void)` | waits for the next event, as JSON (below). On a thread of its own, in a loop |
| `void SerifuStop(void)` | saves and ends, in 4 s at most |
| `void SerifuFree(char *)` | for what the first two return |

Java has the same as `app.serifu.Core.start/next/stop` with UTF-8 bytes.

| core → app | |
|---|---|
| `{type:"open", target}` | an address for the browser, or the downloads folder |
| `{type:"file", file}` | offer what can be done with this download: open elsewhere, share, save |
| `{type:"downloads", n, title, ep, pct, held}` | how many are under way or waiting, and the one at work. Until `n` is 0 the app does what it can to stay awake |
| `{type:"downloaded", key, title, ep}`, `{type:"undownloaded", …, error}` | say so when the app isn't in front. Title and number only, nothing that spoils |

**Only our app.** On Android every app can reach 127.0.0.1. So each process makes up a key; `?key=` on the first address becomes a cookie (HttpOnly, SameSite=Strict), and without it nothing answers but the relay, whose addresses can't be guessed. The web view opens nothing but that address; any other link goes to the browser. Only that page can call the app.

**The page knows** by `boot.app`, `"android"` or `"ios"`, which the inline script puts on `<html data-app>`. `tell` posts to `window.webkit.messageHandlers.serifu` on iOS and calls `window.serifuApp.post(JSON)` on Android.

| page → app | |
|---|---|
| `{type:"room", bg, dark, over}` | colour behind the page, and whether it is dark. `over`: a dark picture lies under the status bar right now, so clock and battery have to be light in any case |
| `{type:"player", open, playing, controls}` | open: the system's bars go, and the screen may turn. Playing: it stays on |
| `{type:"now", show, title, art, pos, dur, rate, playing, next, prev}` | for the lock screen, headphones and the small window. After every change and seek, not every second. `null` for `show` when nothing is open. Android only: on iOS Media Session does it |
| `{type:"turn", wide}` | the player's full screen button: keep it landscape, or as the phone is held |
| `{type:"pip"}` | the player's button for a small window. Android only |
| `{type:"picture", file}` | a frame was saved with `POST /api/pictures`; put it with the other pictures |

| app → page | |
|---|---|
| `serifu:do` with a name of section 12 | `next-episode previous-episode back-10 forward-10`, from headphones and the small window. And two that only phones have, because `play` is a switch: `pause` and `resume`. After `pause` nothing starts by itself again, even if the system had already stopped the video |
| `serifu:seek`, seconds | from the lock screen |
| `serifu:small`, true or false | Android's small window shows the whole page, so everything but picture and lines has to go |
| `serifu:turned`, true or false | whether `turn` is in force |
| `serifu:edges`, `"24 0 48 0"` | Android: the four are different now |
| `await window.serifuLeave?.()` | the app goes to the back: save the place |
| `window.serifuBack()` → bool | Android's back: closes what is on top (menu, sheet, player), else goes back a page. False on the first page, and then the app goes to the back |

**On a phone** the page leaves out what isn't there: other players, the path of ani-cli, the choice of a folder, ani-cli's own history, keyboard keys. *Show in Finder* becomes *Share or open…*, *This Mac* becomes *This phone*. The page has the whole screen, also under the system's bars and the camera, and keeps what matters clear of them: `--safe-top`, `--safe-right`, `--safe-bottom` and `--safe-left` in CSS. They are `env(safe-area-inset-*)`; on Android the inline script sets them on `<html>` from `serifuApp.edges()`, `"24 0 48 0"` in pixels, top, right, bottom, left, because older web views don't know them.

**By touch** (`web/src/player/touch.tsx`): one tap on the picture shows or hides the controls, two on the left or right third jump ten seconds, and every further one ten more. A tap that brings the controls never presses one of them: browsers send the click after the finger has lifted, to whatever is there by then. The ribbon hears of a thumb only once it goes sideways, because it may be on its way up from the edge of the phone. A slider in Settings goes back to what it was when the touch turns out to be a scroll. Held upright, the script is under the picture until somebody closes it.

`GET /licences.txt` has the licences of everything inside, since there is no folder to find them in. Settings shows them.

**Android** (`app/android`): Java and the system's own classes only, built by the Makefile with the SDK's tools, no Gradle. While something downloads or a copy is being saved, a foreground service with a quiet notification keeps it alive. While something plays, leaving the app makes a small window; where that isn't allowed, and when the screen goes off, it pauses. Downloads are in the app's own folder, which can stay when the app is removed.

**iPhone** (`app/ios`): Swift, UIKit, built by the Makefile with Xcode's tools. Downloads show in Files under *On My iPhone > Serifu*. They only go on for a short while after the app leaves the front, and continue when it is back. The sound of an episode goes on, also with the screen locked: the video comes from our own process, so the app plays silence beside it to stay awake. An iPad lets no app turn its screen, so the button for that isn't there.

**Signing.** Android: with our own key, which is never in the repository. The same key every time, or nobody can update. Installing asks once to allow it. iPhone: Apple lets nobody install an app that no paid account has signed, so the `.ipa` is unsigned, and whoever wants it signs it with an Apple ID of their own (AltStore, Sideloadly); with a free one that lasts 7 days at a time. The README says so plainly.

## 18. On any phone, as a web app

Serifu on a computer lets phones in. The phone scans a code, gets the same page, and puts it on its Home Screen. Nothing to install, no store, no signature. ani-cli, the library and the downloads stay on the computer, so it works while Serifu is open there. A web page alone can't do it: browsers don't let one ask other sites the way ani-cli has to.

**Off until somebody turns it on**, in Settings under *Your phone*, or with `serifu --phones`, which also prints the code in the terminal. `--phones-at <address:port>` listens only there, for trying things out. Not in the apps for phones.

**A second door.** The first one stays as it is: 127.0.0.1:4649, only this computer. The second is `internal/door`: another listener on all IPv4 addresses, port 4650, or a free one if that is taken; the number is kept in `phones.json`, because the icon on a phone has it, and changes only while no phone is in or when one is let in. Same server behind it, but it knows who comes through which door. A request through the second is answered only if all of this is true, checked in this order:

1. It comes from a private address: 10/8, 172.16/12, 192.168/16, 169.254/16, 100.64/10 (Tailscale) or this computer. Anybody else gets no answer at all. The same goes for what a program on this computer passes on from a public address (`X-Forwarded-For`), as Tailscale's Funnel does.
2. `Host` is the address that the connection really came in on, or `<name of this computer>.local`, with our port; or a name under `.ts.net` when the connection comes from this computer (`tailscale serve`). That defeats DNS rebinding.
3. `Origin`, if there is one, has the same host as `Host`; and the rules of `Sec-Fetch-Site` from section 6 hold.
4. It has the token of a phone that was let in. Without one there is only the page that asks for the code, `POST /api/pair`, `/api/health` and the icons. Pages lead there (`303` to `/pair`), everything else says `401`.

Until the token is known a request has 20 seconds for everything, and then its connection is closed. There are at most 256 connections, 48 of them from one device (those from this computer only count in all, because `tailscale serve` comes from there). So nobody without a code can use up what the computer's own page needs.

**Letting a phone in.** The computer makes a secret of 128 bits for the QR code and six digits for typing. Both are for one phone and 10 minutes, and a new pair replaces the old one. Ten wrong digits end the digits. Wrong secrets don't count, because nobody guesses 128 bits, and otherwise anybody in the network could keep a phone out that has the QR code in front of it. The QR code is `http://<address>:4650/pair#<secret>`. Opening an address never uses it up (previews of links do that); the page there sends it with `POST /api/pair`. Before that it tries whether `<name>.local` answers from this phone (1.5 s) and moves there if so, because that name outlives a new address from the router. The answer sets a cookie of 400 days (`HttpOnly`, `SameSite=Strict`, `Secure` over HTTPS) with a token of 256 bits, of which the computer only keeps the SHA-256.

**On the Home Screen** an iPhone gives the page a cookie jar of its own, which is empty. So the manifest that a phone gets has the token in `start_url` (`/?key=…`), and its address has it too, since manifests are fetched without cookies. The key becomes the cookie and leaves the address at once, as in section 17. Only Apple's devices get that manifest (`iPhone`, `iPad`, or `Macintosh` without `Chrome/`). Elsewhere the icon has the browser's cookies, and Chrome on Android sends the manifest's addresses to Google, which makes the app.

**What a phone may do**: watch, search, keep the library, save lines, download to the computer, and save a finished download to itself (`GET /api/file/{key}?save` with a name). **What it may not**: anything that opens, starts, installs, chooses or shows something on the computer, change where ani-cli or the downloads are, or let in others. Every route has to say that it is for phones; one that doesn't say so is closed to them (`403`). No path of this computer goes to a phone. It can only leave a still of an episode that is in the library, and no show takes more than 5,000 episodes.

**What this doesn't protect from.** At home everything goes over plain http, so whoever controls that network can read along, take a phone's token, or answer to the computer's name. That is why it is off until somebody turns it on, why every phone is on the list and can be removed, and why a phone can't do anything to the computer itself. Tailscale encrypts all of it.

**Settings.** A phone has its own `theme`, `quality`, `speed`, `nightAudio` and `subs`, which start as they are on the computer and are kept in `phones.json`. It shares `mode`, `titleLang`, `autoNext`, `autoSkip`, `hideSpoilers`, `episodeLabels` and `downloadQuality`. The rest it neither changes nor sees.

**While a phone watches** (it asked for video in the last three minutes) the computer doesn't go to sleep by itself, and closing Serifu asks first, as it does with downloads. On Linux the window doesn't ask, for downloads neither.

| | |
|---|---|
| `GET /api/phones` | `Phones` |
| `PUT /api/phones` | `{on}` → `Phones` |
| `POST /api/phones/code` | `{way?: "home" or "tailscale"}` → `PhoneCode`. Ends the one before |
| `DELETE /api/phones/{id}` | → `Phones`. Its token is worth nothing from then on, and its open connections end |
| `GET /api/phones/watching` | → `{names}`, the phones that watch right now. For the windows, which ask before they close |
| `POST /api/pair` | from a phone: `{secret}` or `{code}` → `{next}`, the address to open. Wrong: `bad_request`, with what to do as `hint` |
| event `phones` | `{type:"phones", phones: Phones, joined?: string}`, only to pages on this computer. `joined` is the name of the phone that has just been let in |

`Boot` has `guest: {computer, name}` for a page that came through the second door.

**Tailscale** is offered as a second way when this computer has an address in 100.64/10 on it: that address never changes and works from anywhere. If `tailscale serve` already leads to our port, the way is its `https` address, and then Android installs a real app. Serifu only reads what Tailscale says and never changes it.

**The page** (`phone` in `lib/platform.ts` is true on any phone, `inApp` only in ours; `guest` says that it is another computer's page):
- It looks and works as in the apps of section 17: same touch, same sheets, clear of the camera and the bars.
- After the first pairing it says once how to put it on the Home Screen, for this very phone and browser, and again in Settings. Not where it already is on it. On Android over plain http, which is what a home network has, browsers make a shortcut that opens a tab and no app; the page says so, and that there is an app for Android.
- iPhones only start sound from a touch. The press on *Play* has to count for the video that comes seconds later; where it doesn't, there is one big *Play* to press, never a silent still.
- Downloads are *on your computer*. A finished one can be saved to the phone.
- When the computer doesn't answer, it says so in plain words and goes on by itself once it does.
