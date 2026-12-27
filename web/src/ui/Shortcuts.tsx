import { For } from "solid-js";
import { cmdK } from "../App";
import { alone } from "../lib/app";
import { MENU_KEYS } from "../lib/menukeys";
import { cmd, os } from "../lib/platform";
import { Dialog, SheetHead } from "./bits";
import "./palette.css";

/** The one key of the menus that a tab leaves to us. On a Mac it opens the browser's own settings. */
const tab: [string, string][] = alone || os === "mac" ? [] : [[cmd(","), "Settings"]];
/** Two spaces stand between keys that are pressed one or the other. */
const groups: [string, [string, string][]][] = [
  ["Anywhere", [["/", "Search"], ['"', "Find a spoken line"], [alone ? `${cmdK}  ${cmd("F")}` : cmdK, "Search, also in the player"], ["←  ↑  ↓  →", "Move across pictures and rows"], ["Enter", "Open"], ...tab, ["?", "This list"], ["Esc", "Close"]]],
  ["While watching", [["Space", "Play or pause"], ["←  →", "Back or ahead 5 seconds"], ["Shift ←  Shift →", "Previous or next line"], ["R", "Repeat the last line"], ["N", "Jump to the next line"], ["T", "Script"], ["C", "Subtitles"], ["F", "Full screen"], ["S", "Save the frame"], ["D", "Download this episode"], ["Enter", "Skip the opening, or play the next one"], ["Shift N", "Next episode"]]],
  ...(alone ? [["In the app", MENU_KEYS.filter(([k]) => k !== cmd("F") && k !== cmd("/"))] as [string, [string, string][]]] : []),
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
