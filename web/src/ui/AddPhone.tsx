/** The code that lets one phone in (spec, section 18): to scan, or to type. A new one comes when it has run out or was used. */
import { createEffect, createMemo, createSignal, For, on as follow, onCleanup, Show } from "solid-js";
import { asFailure, type ApiFailure } from "../lib/api";
import { newCode, phones } from "../lib/phones";
import { os } from "../lib/platform";
import { qrPath } from "../lib/qr";
import { on } from "../lib/state";
import { mediaTime } from "../lib/time";
import type { PhoneCode, PhoneWay } from "../lib/types";
import { Dialog, Failed, SheetHead } from "./bits";
import Say from "./Say";
import "./addphone.css";

const HOW: Record<PhoneWay["kind"], [name: string, what: string]> = {
  home: ["At home", "For a phone on the same Wi-Fi as this computer."],
  tailscale: ["Anywhere, with Tailscale", "The address never changes and also works away from home, while Tailscale is on, here and on the phone."],
};
const port = (url: string) => { try { return new URL(url).port || "443"; } catch { return ""; } };

export default function AddPhone(props: { onClose: () => void }) {
  const ways = () => phones()?.ways ?? [];
  const [kind, setKind] = createSignal<PhoneWay["kind"]>(ways()[0]?.kind ?? "home");
  const way = createMemo(() => ways().find((w) => w.kind === kind()) ?? ways()[0]);
  const [code, setCode] = createSignal<PhoneCode>();
  const [wrong, setWrong] = createSignal<ApiFailure>();
  const [joined, setJoined] = createSignal<string>();
  const [left, setLeft] = createSignal(0);

  let turn = 0;
  async function ask() {
    const mine = ++turn;
    setWrong();
    try { const c = await newCode(way()?.kind ?? kind()); if (mine === turn) { setCode(c); count(); } } catch (e) { if (mine === turn) { setCode(); setWrong(asFailure(e)); } }
  }
  /** Nobody is looking at a window in the back, so it waits for a new code until somebody does. */
  const count = () => {
    const c = code();
    if (!c || joined() !== undefined) return;
    setLeft(Math.max(0, c.until - Math.floor(Date.now() / 1000)));
    if (!left() && !document.hidden) { setCode(); void ask(); }
  };
  createEffect(follow(() => way()?.url, () => { setCode(); void ask(); }));
  const tick = setInterval(count, 1000);
  on("phones", (e) => { if (e.joined !== undefined) { turn++; setCode(); setJoined(e.joined || "The phone"); } });
  onCleanup(() => { turn++; clearInterval(tick); });
  const more = () => { setJoined(); void ask(); };

  const Code = (o: { c: PhoneCode }) => {
    const qr = createMemo(() => qrPath(o.c.qr));
    return (
      <div class="ways-in">
        {/* Whole pixels for each square, or some lines would be thinner than others. */}
        <svg class="qr" role="img" aria-label="The code to scan" viewBox={`0 0 ${qr().size} ${qr().size}`} style={{ width: `${Math.floor(248 / qr().size) * qr().size}px` }} shape-rendering="crispEdges"><path d={qr().d} /></svg>
        <div>
          <p>Point the phone’s camera at this and open the page it finds.</p>
          <p class="quiet">Or open this address in its browser and type the digits there.</p>
          <p class="addr">{way()?.url}</p>
          <p class="digits num" aria-label={[...o.c.code].join(" ")}><span>{o.c.code.slice(0, 3)}</span><span>{o.c.code.slice(3)}</span></p>
          <p class="quiet num" role="timer" aria-live="off">For one phone, {mediaTime(left())} left</p>
        </div>
      </div>
    );
  };
  return (
    <Dialog label="Add a phone" class="addphone" onClose={props.onClose}>
      <div class="sheet">
        <SheetHead title="Add a phone" onClose={props.onClose} />
        <Show when={joined() === undefined} fallback={
          <div class="joined" role="status">
            <Say text={`${joined()} is in.`} size="inline" />
            <p>Serifu is open there now. It says how to put it on the Home Screen.</p>
            <div class="row"><button class="go plain" autofocus onClick={() => props.onClose()}>Done</button><button class="btn" onClick={more}>Add another</button></div>
          </div>
        }>
          <Show when={ways().length > 1}>
            <div class="seg small" role="group" aria-label="Where the phone will be"><For each={ways()}>{(w) => <button type="button" aria-pressed={way()?.kind === w.kind} onClick={() => setKind(w.kind)}>{HOW[w.kind][0]}</button>}</For></div>
          </Show>
          <p class="which">{HOW[way()?.kind ?? "home"][1]}</p>
          <Show when={!wrong()} fallback={<Failed error={wrong()!} retry={() => void ask()} />}>
            <Show when={code()} fallback={<div class="ways-in" aria-busy="true"><span class="qr" /></div>}>{(c) => <Code c={c()} />}</Show>
          </Show>
          <details class="stuck">
            <summary>The page doesn’t open on the phone<i class="chev" aria-hidden="true" /></summary>
            <ul>
              <Show when={way()?.kind === "tailscale"} fallback={<><li>Both have to be on the same Wi-Fi, and mobile data doesn’t count.</li><li>A guest network often keeps its devices apart. Use the main one.</li></>}><li>Tailscale has to be turned on, here and on the phone, with the same account.</li></Show>
              <li>{os === "mac" ? "If the Mac asks whether Serifu may accept connections, press Allow. Later that is in System Settings, under Network, then Firewall." : os === "win" ? "If Windows asks about the firewall, allow Serifu on private networks. Later that is in Windows Security, under Firewall." : `A firewall on this computer has to let port ${port(way()?.url ?? "")} in.`}</li>
              <li>Serifu has to stay open on this computer, and the computer awake.</li>
            </ul>
          </details>
        </Show>
      </div>
    </Dialog>
  );
}
