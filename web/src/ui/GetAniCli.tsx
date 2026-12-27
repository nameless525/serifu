import { createEffect, createSignal, Show } from "solid-js";
import { api, asFailure } from "../lib/api";
import { phone } from "../lib/platform";
import { doctor, setDoctor, toast } from "../lib/state";
import { copy } from "./copy";
import { Dialog, SheetHead } from "./bits";
import Say from "./Say";
import "./palette.css";

/** Shown when Play is pressed and there is no ani-cli. Nothing is fetched until the button is. */
export default function GetAniCli(props: { onClose: () => void }) {
  const [busy, setBusy] = createSignal<"get" | "look">();
  const [wrong, setWrong] = createSignal("");
  const tool = () => doctor()?.tools.find((t) => t.id === "ani-cli");
  createEffect(() => { if (doctor()?.ready) { toast("ani-cli is ready."); props.onClose(); } });
  const run = async (what: "get" | "look") => {
    setBusy(what);
    setWrong("");
    try {
      const d = (what === "get" && (await api.installAniCli())) || (await api.doctor());
      setDoctor(d);
      if (!d.ready) setWrong(what === "look" ? "It still isn’t found. A new install can need a moment, or a new terminal window." : d.tools.filter((t) => t.need === "required" && !t.found).map((t) => `${t.name} is still missing.`).join(" ") || "ani-cli is here, but it didn’t start.");
    } catch (e) { const f = asFailure(e); setWrong([f.message, f.hint].filter(Boolean).join(" ")); }
    setBusy();
  };
  return (
    <Dialog label="Get ani-cli" onClose={props.onClose}>
      <div class="sheet">
        <SheetHead title="Get ani-cli" onClose={props.onClose} />
        <div class="plea"><Say text="One small thing first." size="player" /></div>
        <p style="color:var(--ink-2)">ani-cli is the free program that looks for episodes. Serifu keeps its own copy, {phone ? "" : "apart from anything else on this computer, "}and you can update it in Settings.</p>
        <Show when={wrong()}><p role="alert" style="color:var(--bad)">{wrong()}</p></Show>
        <Show when={tool()?.managed !== false}>
          <Show when={busy() !== "get"} fallback={<div class="getting" role="status"><span>Getting ani-cli. This takes a few seconds.</span><span class="prog"><i /></span></div>}>
            <div class="row"><button class="go" autofocus onClick={() => void run("get")} disabled={!!busy()}>{wrong() ? "Try again" : "Get ani-cli"}</button></div>
          </Show>
        </Show>
        <Show when={!phone && tool()?.install}>{(cmd) => (
          <div class="byhand">
            <span class="quiet">Or install it yourself in a terminal, then check again.</span>
            <div class="row"><code class="cmd">{cmd()}</code><button class="btn small" onClick={() => copy(cmd())}>Copy</button><button class="btn small" disabled={!!busy()} onClick={() => void run("look")}>{busy() === "look" ? "Checking…" : "Check again"}</button></div>
          </div>
        )}</Show>
      </div>
    </Dialog>
  );
}
