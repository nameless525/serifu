/** The keys that do what the menus of the Mac app do, for windows without menus (spec, section 15). */

/**
 * Who has the keys: the "menus" of the Mac app, our "app" on Windows, a browser's "window" without tabs,
 * as on Linux, or a "tab", where most of them are the browser's and stay so.
 */
export type Place = "menus" | "app" | "window" | "tab";
type Press = Pick<KeyboardEvent, "key" | "code" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey" | "repeat">;

const PAGES = ["home", "browse", "week", "library", "downloads"];

/** What a key asks for, by the names in the spec. Undefined when it is not ours. */
export function commandOf(e: Press, place: Place, mac: boolean): string | undefined {
  if (place === "menus" || e.repeat || (mac && place === "tab")) return;
  const key = e.key.toLowerCase();
  const bare = !e.ctrlKey && !e.metaKey && !e.shiftKey;
  if (place === "app" && bare) { // a browser does these by itself
    if (e.altKey) return key === "arrowleft" ? "back" : key === "arrowright" ? "forward" : undefined;
    if (key === "f5") return "reload";
  }
  // Ctrl and Alt together write signs on many keyboards.
  if (e.altKey || (mac ? !e.metaKey || e.ctrlKey : !e.ctrlKey || e.metaKey)) return;
  if (key === "/") return "shortcuts"; // some keyboards need Shift for it
  if (e.shiftKey) return;
  if (key === ",") return "settings";
  if (place === "tab") return;
  if (key === "f") return "search";
  if (key === "r" && place === "app") return "reload";
  // By the place of the key, because in France it writes "&".
  const n = /^(?:Digit|Numpad)([1-5])$/.exec(e.code)?.[1];
  return n && PAGES[+n - 1];
}
