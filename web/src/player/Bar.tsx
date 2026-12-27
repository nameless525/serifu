/** The one layer over the picture: above it what is playing, under it the ribbon and the controls. */
import { createEffect, For, Match, onCleanup, onMount, Show, Switch as Pick } from "solid-js";
import { clock } from "../lib/cues";
import { isGoing, isHere } from "../lib/downloads";

import { back } from "../lib/router";
import { doctor, setAskAniCli, setSettings, settings } from "../lib/state";
import type { PlayerId, Server } from "../lib/types";
import DownloadButton from "../ui/DownloadButton";
import { BackIcon, DownDoneIcon, DownIcon, MoreIcon, OutIcon, PlayIcon, RetryIcon } from "../ui/icons";
import Say from "../ui/Say";
import { kit } from "../lib/app";
import { desk, guest } from "../lib/platform";
import { LOUDEST } from "./audio";
import type { Player } from "./core";
import { AheadTenIcon, BackTenIcon, FullIcon, KeysIcon, NextIcon, NightIcon, PauseIcon, PictureIcon, PipIcon, PrevIcon, ScriptIcon, SleepIcon, SpeedIcon, SubsIcon, VolumeIcon } from "./icons";
import { Act, Choice, Fact, Group, Menu, Row, Step, Switch } from "./Menu";
import { canPip } from "./platform";
import { episodeName, rateText, waitText } from "./rules";
import { Scrubber } from "./Scrubber";

const SPEEDS = [0.75, 1, 1.25, 1.5, 2, 2.5, 3];
const PLAYERS: [PlayerId, string][] = [["mpv", "mpv"], ["iina", "IINA"], ["vlc", "VLC"], ["syncplay", "Syncplay"]];
/** A download is on "This Mac" there, and on another computer here. */
const named = (s?: Server) => (guest && s?.local ? "Your computer" : s?.label);
const installed = () => PLAYERS.filter(([id]) => desk && doctor()?.tools.some((t) => t.id === id && t.found));

export interface BarActions { leave: () => void; full: () => void; pip: () => void; capture: () => void; keys: () => void; script: () => void; busy: (b: boolean) => void }
interface Props { p: Player; id: number; ep: string; do: BarActions; scriptOpen: boolean; full: boolean }

/** Nothing has been seen yet, so the name of the episode is written large beside what is going on. */
const early = (p: Player) => !p.shown() && p.phase() !== "away" && p.phase() !== "error";

export function Top(props: Props) {
  const p = props.p;
  return (
    <>
      <button type="button" class="tool p-back" aria-label="Back" title="Back, Esc" onClick={() => props.do.leave()}><BackIcon /></button>
      <Show when={!early(p) && p.title()}>
        <div class="p-meta">
          <a class="p-name" href={`/title/${props.id}`}>{p.title()}</a>
          <Show when={!p.film()}><span class="p-ep">{episodeName(props.ep, p.epTitle())}</span></Show>
        </div>
      </Show>
      <span class="p-right">
        <Show when={p.names()}>{(t) => <DownloadButton show={{ id: props.id, title: t() }} ep={props.ep} mode={p.mode()} class="tool p-worded" text />}</Show>
        <button type="button" class="tool p-worded" classList={{ on: props.scriptOpen }} aria-label="Script" aria-pressed={props.scriptOpen} title="Script, T" onClick={() => props.do.script()}><ScriptIcon /><span class="word">Script</span></button>
      </span>
    </>
  );
}

export function Bar(props: Props) {
  const p = props.p;
  return (
    <div class="p-bar" classList={{ bare: !p.shown() && !p.early().ribbon }}>
      <Pick>
        <Match when={p.phase() === "error"}><Trouble p={p} id={props.id} /></Match>
        <Match when={p.phase() === "away"}><Elsewhere p={p} /></Match>
        <Match when={!p.shown()}><Opening p={p} id={props.id} ep={props.ep} /></Match>
      </Pick>
      <div class="p-line" hidden={p.phase() === "error"}>
        <Show when={p.shown()}><Ends p={p} /></Show>
        <Scrubber p={p} onBusy={props.do.busy} />
      </div>
      <Pick>
        <Match when={p.phase() === "error" || p.phase() === "away"}>{null}</Match>
        <Match when={!p.shown()}>
          <div class="p-wait">
            <i class="p-turn" aria-hidden="true" />
            <span role="status" aria-live="off">{waitText(p.phase() === "opening" ? "opening" : "asking", p.waited(), p.mode(), p.mode() === "dub")}</span>
            <button type="button" class="btn small" onClick={() => props.do.leave()}>Cancel</button>
          </div>
        </Match>
        <Match when={true}><Controls {...props} /></Match>
      </Pick>
    </div>
  );
}

/** How far it is and how much is left. Written once a second, so nothing else has to run. */
function Ends(props: { p: Player }) {
  const p = props.p;
  let now!: HTMLSpanElement;
  let left!: HTMLSpanElement;
  let last = "";
  const put = (t: number) => {
    const s = Math.floor(t);
    const l = Math.floor(p.len());
    if (last === (last = `${s} ${l}`)) return;
    now.textContent = clock(s);
    left.textContent = l ? `${clock(Math.max(0, l - s))} left` : "";
  };
  onMount(() => onCleanup(p.clock.on((t) => { if (p.phase() === "ready") put(t); })));
  createEffect(() => { p.len(); put(p.at()); });
  return <div class="p-ends"><span ref={now} /><span ref={left} /></div>;
}

/* ---------- before the picture, and when there is none ---------- */
function Opening(props: { p: Player; id: number; ep: string }) {
  const p = props.p;
  return (
    <div class="p-told p-soon">
      <Show when={p.early().line}>{(l) => <div class="p-said" classList={{ white: settings().subs.color === "white" }}><Say text={l()} size="player" /></div>}</Show>
      <h1>{p.title()}</h1>
      <Show when={!p.film()}><p>{episodeName(props.ep, p.epTitle())}</p></Show>
    </div>
  );
}

function Trouble(props: { p: Player; id: number }) {
  const p = props.p;
  const code = () => p.failure()?.code ?? "";
  const missing = () => code() === "no_ani_cli";
  return (
    <div class="p-told" role="alert">
      <h1>{p.failure()?.message}</h1>
      <Show when={p.failure()?.hint}><p>{p.failure()!.hint}</p></Show>
      <div class="p-acts">
        <Show when={missing()} fallback={<button type="button" class="go" onClick={p.retry}>Try again</button>}>
          <button type="button" class="go" onClick={() => setAskAniCli(true)}>Get ani-cli</button>
        </Show>
        <Show when={!missing()}>
          <Show when={(p.session()?.servers.length ?? 0) > 1}><Menu label="Another server" tip="Another server" class="p-btn" face="Another server"><Servers p={p} /></Menu></Show>
          <Show when={["no_sources", "no_match", "not_out"].includes(code())}>
            <button type="button" class="btn" onClick={() => void p.setDub(p.mode() === "dub" ? "sub" : "dub")}>Try the {p.mode() === "dub" ? "sub" : "dub"}</button>
          </Show>
          <For each={installed().slice(0, 1)}>{([id, name]) => <button type="button" class="btn" onClick={() => p.openIn(id, name)}><OutIcon />Open in {name}</button>}</For>
        </Show>
        <button type="button" class="btn" onClick={() => back(`/title/${props.id}`)}>Back to the show</button>
      </div>
    </div>
  );
}

function Elsewhere(props: { p: Player }) {
  const p = props.p;
  const a = () => p.away()!;
  const head = () => ({ starting: `Opening ${a().name}`, playing: `Playing in ${a().name}`, paused: `Paused in ${a().name}`, closed: `${a().name} was closed` })[a().state];
  return (
    <Show when={p.away()}>
      <div class="p-told">
        <h1 role="status">{head()}</h1>
        <p class="num">{a().dur ? `${clock(a().pos)} of ${clock(a().dur)}` : `From ${clock(a().pos)}`}. Serifu keeps your place.</p>
        <div class="p-acts"><button type="button" class="go" onClick={p.backHere}><PlayIcon />Watch here from {clock(a().pos)}</button></div>
      </div>
    </Show>
  );
}

/* ---------- the controls ---------- */
function Servers(props: { p: Player }) {
  const p = props.p;
  const all = () => p.session()?.servers ?? [];
  return (
    <Group name="Server">
      <Show when={all().length > 1} fallback={<Fact text={named(all()[0]) ?? "None yet"} />}>
        <For each={all()}>{(s) => <Choice on={s.name === p.server()?.name} text={named(s)!} aside={s.ms === null ? undefined : s.ok ? `${s.ms} ms` : "Not answering"} pick={() => p.useServer(s)} />}</For>
      </Show>
      <Show when={p.server()?.local}><Act icon={RetryIcon} text="Play from the internet instead" run={p.online} /></Show>
    </Group>
  );
}

function Controls(props: Props) {
  const p = props.p;
  const subs = () => settings().subs;
  const put = (s: Partial<ReturnType<typeof subs>>) => setSettings({ subs: s });
  const near = (v: number, d: number, min: number, max: number) => Math.min(max, Math.max(min, Math.round((v + d) * 10) / 10));
  const speed = (d: number) => p.setRate(settings().speed + d);
  const heights = () => [...new Set(p.heights().filter(Boolean))].sort((a, b) => b - a);
  const mode = () => p.swapping() ?? p.mode();
  const pct = (v: number) => `${Math.round(v * 100)}%`;
  const file = () => p.file();

  const Speeds = (o: { class?: string }) => (
    <Group name="Speed" class={o.class}>
      <Row name="Speed" values={SPEEDS} now={settings().speed} word={(v) => `${v}`} pick={p.setRate} />
      <Step text="Exactly" value={rateText(settings().speed)} less={() => speed(-0.05)} more={() => speed(0.05)} reset={() => p.setRate(1)} />
    </Group>
  );

  return (
    <div class="p-ctl">
      <button type="button" class="tool p-main" aria-label={p.playing() ? "Pause" : "Play"} title={p.playing() ? "Pause, Space" : "Play, Space"} onClick={p.toggle}>{p.playing() ? <PauseIcon /> : <PlayIcon />}</button>
      <button type="button" class="tool p-roomy" aria-label="Previous episode" title="Previous episode, Shift B" disabled={!p.prevEp()} onClick={p.prev}><PrevIcon /></button>
      <button type="button" class="tool p-tight" aria-label="Next episode" title="Next episode, Shift N" disabled={!p.nextUp()} onClick={p.next}><NextIcon /></button>
      <button type="button" class="tool p-tight" aria-label="Back 10 seconds" title="Back 10 seconds, J" onClick={() => p.by(-10)}><BackTenIcon /></button>
      <button type="button" class="tool p-tight" aria-label="Ahead 10 seconds" title="Ahead 10 seconds, L" onClick={() => p.by(10)}><AheadTenIcon /></button>
      <span class="p-vol">
        <button type="button" class="tool" aria-label={p.muted() ? "Unmute" : "Mute"} aria-pressed={p.muted()} title={p.muted() ? "Unmute, M" : "Mute, M"} onClick={p.mute}><VolumeIcon level={p.muted() || !p.volume() ? 0 : p.volume() < 0.5 ? 1 : 2} /></button>
        <input type="range" min="0" max={LOUDEST} step="0.01" aria-label="Volume" aria-valuetext={pct(p.volume())} value={p.muted() ? 0 : p.volume()} style={{ "--v": p.muted() ? 0 : p.volume() / LOUDEST }}
          onInput={(e) => { let v = Number(e.currentTarget.value); if (LOUDEST > 1 && Math.abs(v - 1) < 0.035) { v = 1; e.currentTarget.value = "1"; } p.setVolume(v); }} />
      </span>
      <span class="p-sp" />

      <Menu label="Language, quality and server" tip="Language, quality and server" class="p-value" face={<><span classList={{ dim: !!p.swapping() }}>{mode() === "dub" ? "Dub" : "Sub"}</span><Show when={p.height()}><small class="p-roomy">{p.height()}p</small></Show></>}>
        <Group name="Language">
          <Choice on={mode() === "sub"} text="Original, with subtitles" pick={() => void p.setDub("sub")} />
          <Choice on={mode() === "dub"} text="English dub" pick={() => void p.setDub("dub")} />
        </Group>
        <Group name="Quality">
          <Show when={heights().length > 1} fallback={<Fact text={p.height() ? `${p.height()}p` : "The only one there is"} />}>
            <Choice on={p.quality() === "auto"} text="Automatic" aside={p.quality() === "auto" && p.height() ? `${p.height()}p` : undefined} pick={() => p.setQuality("auto")} />
            <For each={heights()}>{(h) => <Choice on={p.quality() !== "auto" && p.height() === h} text={`${h}p`} pick={() => p.setQuality(`${h}`)} />}</For>
          </Show>
        </Group>
        <Servers p={p} />
      </Menu>

      <Menu label="Subtitles" tip="Subtitles, C" face={<SubsIcon off={!subs().shown} />}>
        <Group name="Subtitles" quiet>
          <Switch on={subs().shown} text="Show subtitles" key="C" flip={() => put({ shown: !subs().shown })} />
          <Switch on={subs().signs} text="Signs and songs" flip={() => put({ signs: !subs().signs })} />
        </Group>
        <Group name="Subtitles" quiet>
          <Step text="Size" value={pct(subs().size)} less={() => put({ size: near(subs().size, -0.1, 0.7, 1.6) })} more={() => put({ size: near(subs().size, 0.1, 0.7, 1.6) })} reset={() => put({ size: 1 })} />
          <Step text="Height" value={`${subs().lift}%`} less={() => put({ lift: near(subs().lift, -2, 0, 30) })} more={() => put({ lift: near(subs().lift, 2, 0, 30) })} reset={() => put({ lift: 6 })} />
          <Step text="Timing" value={`${subs().delay > 0 ? "+" : ""}${subs().delay.toFixed(1)} s`} less={() => put({ delay: near(subs().delay, -0.1, -60, 60) })} more={() => put({ delay: near(subs().delay, 0.1, -60, 60) })} reset={() => put({ delay: 0 })} />
        </Group>
      </Menu>

      <Menu label="Speed" tip="Speed, < and >" class="p-mid p-value" face={settings().speed === 1 ? <SpeedIcon /> : rateText(settings().speed)}><Speeds /></Menu>

      <Menu label="More" tip="More" face={<MoreIcon />}>
        <Group name="This episode" quiet>
          <Act icon={isHere(file()) ? DownDoneIcon : DownIcon} text={isHere(file()) ? "Downloaded" : isGoing(file()) ? "Downloading" : "Download this episode"} aside={file()?.state === "downloading" ? `${Math.round(file()!.pct ?? 0)}%` : undefined} key="D" run={p.download} />
          <Act icon={PictureIcon} text="Save this picture" key="S" run={props.do.capture} />
          <Show when={p.ix().cues.length}><Act icon={RetryIcon} text="Repeat the last line" key="R" run={p.again} /></Show>
        </Group>
        <Group name="Playing" quiet>
          <Act class="p-less" icon={PrevIcon} text="Previous episode" key="Shift B" off={!p.prevEp()} run={p.prev} />
          <Show when={canPip(p.video)}><Act class="p-less" icon={PipIcon} text="Picture in picture" key="P" run={props.do.pip} /></Show>
          <Switch on={settings().nightAudio} icon={NightIcon} text="Night audio" key="A" flip={() => p.night()} />
          <Switch on={p.sleep()} icon={SleepIcon} text="Stop after this episode" flip={() => p.setSleep(!p.sleep())} />
          <Step class="p-least" icon={() => <VolumeIcon level={2} />} text="Volume" value={pct(p.muted() ? 0 : p.volume())} less={() => p.setVolume(p.volume() - 0.1)} more={() => p.setVolume(p.volume() + 0.1)} reset={() => p.setVolume(1)} />
        </Group>
        <Speeds class="p-least" />
        <Show when={installed().length}>
          <Group name="Other players" quiet><For each={installed()}>{([id, name]) => <Act icon={OutIcon} text={`Open in ${name}`} run={() => void p.openIn(id, name)} />}</For></Group>
        </Show>
        <Group name="Help" quiet><Act icon={KeysIcon} text="Keyboard shortcuts" key="?" run={props.do.keys} /></Group>
      </Menu>
      <Show when={canPip(p.video)}><button type="button" class="tool p-roomy" aria-label="Picture in picture" title="Picture in picture, P" onClick={() => props.do.pip()}><PipIcon /></button></Show>
      <button type="button" class="tool p-full" aria-label={props.full ? "Leave full screen" : "Full screen"} title={props.full ? "Leave full screen, F" : "Full screen, F"} onClick={() => props.do.full()}>{kit.touch?.TurnIcon() || <FullIcon on={props.full} />}</button>
    </div>
  );
}
