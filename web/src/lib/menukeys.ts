import { alone, inApp } from "./app";
import { cmd, os, phone } from "./platform";

/** The keys of a window of its own. In the Mac app they are in the menus. The page shows them in its lists of shortcuts. */
const menus = inApp && os === "mac";
export const MENU_KEYS: [string, string][] = alone && !phone ? [
  [cmd("F"), "Search"], [os === "mac" ? "⌘1 to ⌘5" : "Ctrl 1 to 5", "Home, Browse, Week, Library, Downloads"], [cmd(","), "Settings"], [menus ? "⌘[  ⌘]" : "Alt ←  Alt →", "Back, forward"],
  [menus ? "⌃⌘F" : "F11", "Full screen window"], [cmd("R"), "Reload"], [cmd("/"), "This list"],
] : [];
