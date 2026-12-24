/** What comes next. The ring on its picture is the time left; it stops when the video does. */
import { onCleanup, Show } from "solid-js";
import { back } from "../lib/router";
import type { Title } from "../lib/types";
import DownloadButton from "../ui/DownloadButton";
import { PlayIcon } from "../ui/icons";
import type { Player } from "./core";
import { episodeName } from "./rules";

export function EndCard(props: { p: Player; id: number }) {
  const p = props.p;
  const n = () => p.nextUp();
  /** The queue may go on with another show, whose name in every language is not at hand. */
  const names = (): Title | undefined => { const t = n(); return !t ? undefined : t.id === props.id ? p.names() : t.show ? { main: t.show, romaji: t.show, native: "" } : undefined; };
  return (
    <section class="p-end" aria-label="Next">
      <span class="sr" role="status">{p.counting() ? "The next episode starts in 10 seconds." : ""}</span>
      <Show when={n()} fallback={
        <div class="p-end-t">
          <b>{p.film() ? "That was the film" : "That was the last episode out"}</b>
          <span>{p.media.data()?.next ? `Episode ${p.media.data()!.next!.ep} is on its way.` : ""}</span>
          <div class="p-acts"><button type="button" class="go small" onClick={() => back(`/title/${props.id}`)}>Done</button><button type="button" class="btn small" onClick={p.closeCard}>Stay</button></div>
        </div>
      }>
        <button type="button" class="p-next" tabindex="-1" aria-hidden="true" onClick={p.next}>
          <Show when={n()!.still ?? n()!.art}>{(s) => <img src={s()} alt="" decoding="async" classList={{ cover: !n()!.still }} />}</Show>
          <Show when={!n()!.still}><b>{n()!.ep}</b></Show>
          <Ring p={p} />
        </button>
        <div class="p-end-t">
          <b>{n()!.show ?? episodeName(n()!.ep)}</b>
          <span>{n()!.show ? episodeName(n()!.ep, n()!.title) : n()!.title}</span>
          <div class="p-acts">
            <button type="button" class="go small" title="Play now, Enter" aria-label="Play now" onClick={p.next}><PlayIcon />Play now</button>
            <button type="button" class="btn small" onClick={p.closeCard}>Stay</button>
            <Show when={names()}>{(t) => <DownloadButton show={{ id: n()!.id, title: t() }} ep={n()!.ep} mode={n()!.mode} />}</Show>
          </div>
        </div>
      </Show>
    </section>
  );
}

function Ring(props: { p: Player }) {
  let arc!: SVGCircleElement;
  const draw = (left: number) => { arc.style.strokeDashoffset = String(100 * (1 - left)); };
  props.p.ring.draw = draw;
  onCleanup(() => { if (props.p.ring.draw === draw) props.p.ring.draw = undefined; });
  return (
    <svg class="p-ring" classList={{ off: !props.p.counting() }} viewBox="0 0 48 48" aria-hidden="true">
      <circle cx="24" cy="24" r="22" /><circle ref={arc} cx="24" cy="24" r="22" pathLength="100" stroke-dasharray="100" /><path d="M19 15.5v17L33 24z" />
    </svg>
  );
}
