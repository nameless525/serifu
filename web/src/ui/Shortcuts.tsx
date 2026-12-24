import { For } from "solid-js";
import { cmdK } from "../App";
import { inApp, MENU_KEYS } from "../lib/app";
import { Dialog, SheetHead } from "./bits";
import "./palette.css";

/** Two spaces stand between keys that are pressed one or the other. */
const groups: [string, [string, string][]][] = [
  ["Anywhere", [["/", "Search titles"], ['"', "Find a spoken line"], [inApp ? "⌘K  ⌘F" : cmdK, "Search, also in the player"], ["←  ↑  ↓  →", "Move across pictures and rows"], ["Enter", "Open"], ["?", "This list"], ["Esc", "Close"]]],
  ["While watching", [["Space", "Play or pause"], ["←  →", "Back or ahead 5 seconds"], ["Shift ←  Shift →", "Previous or next line"], ["R", "Hear that line again"], ["N", "Jump to the next line"], ["T", "Script"], ["C", "Subtitles"], ["F", "Full screen"], ["S", "Save the frame"], ["D", "Download this episode"], ["Enter", "Skip the opening, or play the next one"], ["Shift N", "Next episode"]]],
  ...(inApp ? [["In the app", MENU_KEYS.filter(([k]) => k !== "⌘F" && k !== "⌘/")] as [string, [string, string][]]] : []),
];
export default function Shortcuts(props: { onClose: () => void }) {
  return (
    <Dialog label="Keyboard shortcuts" class="keys" onClose={props.onClose}>
      <div class="sheet">
        <SheetHead title="Keyboard shortcuts" onClose={props.onClose} />
        <div class="keycols">
          <For each={groups}>{([name, keys]) => (
            <section><h3>{name}</h3><dl><For each={keys}>{([k, what]) => <div><dt><For each={k.split("  ")}>{(x) => <kbd class="cap">{x}</kbd>}</For></dt><dd>{what}</dd></div>}</For></dl></section>
          )}</For>
        </div>
      </div>
    </Dialog>
  );
}
