/** How to put Serifu on the Home Screen of this phone. Comes once by itself (lib/guest.tsx), and from Settings. */
import { createSignal, For, onCleanup, Show, type JSX } from "solid-js";
import { tellNoMore } from "../lib/home";
import { helpFor, whereIs, type Sign } from "../lib/install";
import { os, tablet } from "../lib/platform";
import { Dialog, SheetHead } from "./bits";
import "./homescreen.css";

/** Drawn as the phone draws them, so that they are found. */
const SIGNS: Record<Sign, () => JSX.Element> = {
  round: () => <g class="dot"><circle cx="6" cy="12" r="1.7" /><circle cx="12" cy="12" r="1.7" /><circle cx="18" cy="12" r="1.7" /></g>,
  dots: () => <g class="dot"><circle cx="12" cy="6" r="1.8" /><circle cx="12" cy="12" r="1.8" /><circle cx="12" cy="18" r="1.8" /></g>,
  bars: () => <path d="M4.5 7h15M4.5 12h15M4.5 17h15" />,
  share: () => <path d="M12 14.5V3M8 6.8 12 3l4 3.8M8.5 9.5H5.5V21h13V9.5h-3" />,
  down: () => <path d="m6 9.5 6 6 6-6" />,
  add: () => <path d="M7 3.5h10A3.5 3.5 0 0 1 20.5 7v10a3.5 3.5 0 0 1-3.5 3.5H7A3.5 3.5 0 0 1 3.5 17V7A3.5 3.5 0 0 1 7 3.5zM12 8v8M8 12h8" />,
  done: () => <path d="m5 12.5 4.5 4.5L19 7.5" />,
};

/** Android's browsers make an app only of a page that came over https. At home it comes without, and the icon opens a tab. */
const tab = os !== "ios" && !isSecureContext;

export default function HomeScreen(props: { onClose: () => void }) {
  const help = helpFor(whereIs(navigator.userAgent, os === "ios" ? "ios" : "android", tablet));
  const [offer, setOffer] = createSignal(window.serifuInstall);
  const heard = () => setOffer(() => window.serifuInstall);
  addEventListener("serifu:install", heard);
  onCleanup(() => removeEventListener("serifu:install", heard));
  const close = () => { tellNoMore(); props.onClose(); };
  const install = async () => {
    const o = offer()!;
    window.serifuInstall = undefined; // it can be asked only once
    setOffer();
    void o.prompt();
    if ((await o.userChoice).outcome === "accepted") close();
  };
  return (
    <Dialog label="Put Serifu on the Home Screen" class="homescreen" onClose={close}>
      <div class="sheet">
        <SheetHead title="Put Serifu on the Home Screen" onClose={close} />
        {/* Nobody pressed anything for this, so no button gets the ring of the keyboard. */}
        <p class="why" tabindex="-1" autofocus>{tab ? "One press on its icon then opens Serifu in this browser." : "It then opens like an app, with the whole screen to itself."}</p>
        <Show when={!offer()} fallback={<div class="row"><button class="go plain" onClick={() => void install()}>Install Serifu</button><button class="btn" onClick={close}>Not now</button></div>}>
          <Show when={help.steps.length}>
            <ol><For each={help.steps}>{(s) => <li><svg class="i" viewBox="0 0 24 24" aria-hidden="true">{SIGNS[s.sign]()}</svg><span>{s.text}</span></li>}</For></ol>
          </Show>
          <Show when={help.note}><p class="quiet">{help.note}</p></Show>
          <Show when={tab}><p class="quiet">There is also <a class="text" href="https://github.com/nameless525/serifu/releases/latest" target="_blank" rel="noreferrer">an app for Android</a>. It fills the screen and needs no computer.</p></Show>
          <div class="row"><button class="go plain" onClick={close}>Got it</button><span class="quiet">You find this again in Settings.</span></div>
        </Show>
      </div>
    </Dialog>
  );
}
