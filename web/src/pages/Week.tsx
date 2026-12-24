import { createMemo, createSignal, For, Show } from "solid-js";
import { libraryQ, weekQ } from "../lib/data";
import { narrow, now } from "../lib/layout";
import { useRoute } from "../lib/router";
import { setRoom } from "../lib/state";
import { clockTime, dayMonth, daysApart, dayStart, weekday, weekStart } from "../lib/time";
import { Empty, Failed } from "../ui/bits";
import { BackIcon, ForwardIcon } from "../ui/icons";
import { Air, gather, isMine, type Batch } from "./Home";
import "./week.css";

const [mine, putMine] = createSignal(localStorage.getItem("serifu.mine") === "1");
const setMine = (v: boolean) => { putMine(v); localStorage.setItem("serifu.mine", v ? "1" : ""); };
/** "21 – 27 December", in the order and with the words of this computer. */
const span = (from: number, short: boolean) => new Intl.DateTimeFormat(undefined, { day: "numeric", month: short ? "short" : "long" }).formatRange(from * 1000, dayStart(from, 6) * 1000);

/** Monday to Sunday, this week or the one holding ?from=<unix>. */
export default function Week() {
  const route = useRoute();
  const today = createMemo(() => dayStart(now()));
  const from = createMemo((was: number) => (route().path === "/week" ? weekStart(Number(route().query.get("from")) || now()) : was), 0);
  /** Weeks from this one. */
  const off = () => Math.round(daysApart(from(), weekStart(now())) / 7);
  const name = () => { const n = off(); return n === 0 ? "This week" : n === 1 ? "Next week" : n === -1 ? "Last week" : n > 0 ? `In ${n} weeks` : `${-n} weeks ago`; };
  const week = weekQ.use(from);
  const library = libraryQ.use();
  setRoom();
  // On a phone the days are one long list, so open at today instead of Monday.
  let opened = false;
  const toToday = (el: HTMLElement, d: number) => { if (narrow() && !off() && d === today() && d !== from() && !opened) { opened = true; requestAnimationFrame(() => { if (scrollY < 10) el.scrollIntoView(); }); } };
  const ids = createMemo(() => new Set((library.data()?.items ?? []).filter(isMine).map((c) => c.id)));
  const follows = (a: Batch) => isMine(a.card) || ids().has(a.card.id);
  const list = createMemo(() => (week.data() ?? []).filter((a) => !mine() || follows(a)));
  const days = () => Array.from({ length: 7 }, (_, i) => dayStart(from(), i));
  const link = (add: number) => { const d = dayStart(from(), add); return d === weekStart(now()) ? "/week" : `/week?from=${d}`; };
  return (
    <main id="main" tabindex="-1" class="week">
      <header class="pagehead">
        <h1>{name()}</h1>
        <div class="side">
          <div class="turn">
            <a class="tool" href={link(-7)} data-scroll="keep" aria-label="The week before" title="The week before"><BackIcon /></a>
            <span class="num">{span(from(), narrow())}</span>
            <a class="tool" href={link(7)} data-scroll="keep" aria-label="The week after" title="The week after"><ForwardIcon /></a>
            <Show when={off()}><a class="btn small" href="/week" data-scroll="keep">Today</a></Show>
          </div>
          <div class="seg small" role="group" aria-label="What is shown">
            <button aria-pressed={!mine()} onClick={() => setMine(false)}>All</button>
            <button aria-pressed={mine()} onClick={() => setMine(true)}>Only mine</button>
          </div>
        </div>
      </header>
      <section>
        <Show when={week.data()} fallback={<Show when={week.error()} fallback={<Bones />}>{(e) => <Failed error={e()} retry={week.refetch} />}</Show>}>
          <Show when={list().length} fallback={
            <Empty say={mine() ? "Nothing of yours is out this week." : "Nothing is listed for this week."}>
              <Show when={mine()}><p>Shows on your list turn up here in the weeks they air.</p><button class="btn small" onClick={() => setMine(false)}>Show everything</button></Show>
            </Empty>}>
            <div class="days">
              <For each={days()}>{(d, i) => {
                const items = createMemo(() => gather(list().filter((a) => a.at >= d && a.at < (days()[i() + 1] ?? dayStart(d, 1)))));
                return (
                  <div ref={(el) => toToday(el, d)} class="day" classList={{ is: d === today(), none: !items().length }}>
                    <h2>{weekday(d)}<span>{d === today() ? "Today, " : ""}{dayMonth(d)}</span></h2>
                    <Show when={items().length} fallback={<p>Nothing{mine() ? " of yours" : ""}</p>}><Day items={items()} today={d === today()} follows={follows} /></Show>
                  </div>
                );
              }}</For>
            </div>
          </Show>
        </Show>
      </section>
    </main>
  );
}

function Day(props: { items: Batch[]; today: boolean; follows: (a: Batch) => boolean }) {
  /** The first that is still to come. Today the time stands above it. */
  const next = () => (props.today ? props.items.findIndex((a) => a.at > now()) : -1);
  return (
    <ol>
      <For each={props.items}>{(a, i) => (
        <>
          <Show when={i() && next() === i()}><li class="nowline" aria-label={`Now, ${clockTime(now())}`}>{clockTime(now())}</li></Show>
          <li><Air a={a} mine={props.follows(a)} soon={a.at === props.items[next()]?.at} /></li>
        </>
      )}</For>
    </ol>
  );
}
function Bones() {
  return <div class="days wait" aria-busy="true"><For each={[5, 3, 4, 6, 4, 7, 5]}>{(n) => <div class="day"><h2><span class="bone" style="height:20px;width:60%;margin:2px 0 8px" /><span class="bone" style="height:13px;width:44%" /></h2><ol><For each={Array.from({ length: n })}>{() => <li><span class="bone" style="height:96px" /></li>}</For></ol></div>}</For></div>;
}
