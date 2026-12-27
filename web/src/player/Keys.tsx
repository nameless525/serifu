import { For } from "solid-js";
import { MENU_KEYS } from "../lib/menukeys";
import { Dialog, SheetHead } from "../ui/bits";

const GROUPS: [string, [string, string][]][] = [
  ["Lines", [["R", "Repeat the last line"], ["Shift ←  Shift →", "One line back, one line on"], ["N", "Go to the next line when nobody is speaking"], ["C", "Subtitles"], ["T", "Script"], ["/", "Find a line in this episode"]]],
  ["Moving", [["Space  K", "Play and pause"], ["←  →", "5 seconds"], ["J  L", "10 seconds"], [",  .", "One frame"], ["0 to 9", "Tenths of the episode"], ["Shift B  Shift N", "Previous episode, next episode"], ["Enter", "Skip the opening, or play the next one"]]],
  ["Sound and speed", [["↑  ↓", "Volume"], ["M", "Mute"], ["A", "Night audio"], ["<  >", "Speed"]]],
  ["Window", [["F", "Full screen"], ["P", "Picture in picture"], ["S", "Save this picture"], ["D", "Download this episode"], ["?", "This list"], ["Esc", "Close, or go back"]]],
  ...(MENU_KEYS.length ? [["In the app", MENU_KEYS] as [string, [string, string][]]] : []),
];

export default function Keys(props: { onClose: () => void }) {
  return (
    <Dialog label="Keyboard shortcuts" class="p-keys" onClose={props.onClose}>
      <div class="sheet">
        <SheetHead title="Keyboard shortcuts" onClose={props.onClose} />
        <div class="p-keys-in">
          <For each={GROUPS}>{([name, keys]) => (
            <section><h3>{name}</h3><dl><For each={keys}>{([k, what]) => <div><dt><For each={k.split("  ")}>{(x) => <kbd>{x}</kbd>}</For></dt><dd>{what}</dd></div>}</For></dl></section>
          )}</For>
        </div>
      </div>
    </Dialog>
  );
}
