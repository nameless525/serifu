import { test } from "node:test";
import assert from "node:assert/strict";
import { commandOf, type Place } from "./keys.ts";

/** "ctrl+1" on a keyboard where that is the first key of the row. */
function press(what: string, place: Place, more: object = {}, mac = false) {
  const parts = what.split("+");
  const key = parts.pop()!;
  const code = /^\d$/.test(key) ? `Digit${key}` : "";
  return commandOf({ key, code, ctrlKey: parts.includes("ctrl"), metaKey: parts.includes("cmd"), altKey: parts.includes("alt"), shiftKey: parts.includes("shift"), repeat: false, ...more }, place, mac);
}

test("our own window on Windows has all of them", () => {
  const want = { "ctrl+f": "search", "ctrl+F": "search", "ctrl+1": "home", "ctrl+5": "downloads", "ctrl+,": "settings", "ctrl+r": "reload", F5: "reload", "ctrl+/": "shortcuts", "ctrl+shift+/": "shortcuts", "alt+ArrowLeft": "back", "alt+ArrowRight": "forward" };
  for (const [k, name] of Object.entries(want)) assert.equal(press(k, "app"), name, k);
  for (const k of ["f", "1", ",", "/", "ArrowLeft", "ctrl+6", "ctrl+0", "ctrl+c", "ctrl+v", "ctrl+shift+f", "ctrl+shift+1", "ctrl+alt+/", "ctrl+alt+1", "ctrl+ArrowLeft", "ctrl+k"]) assert.equal(press(k, "app"), undefined, k);
});

test("a browser's window keeps what the browser does well", () => {
  assert.equal(press("ctrl+2", "window"), "browse");
  assert.equal(press("ctrl+f", "window"), "search");
  for (const k of ["ctrl+r", "F5", "alt+ArrowLeft"]) assert.equal(press(k, "window"), undefined, k);
});

test("a tab loses none of the keys people need", () => {
  for (const k of ["ctrl+f", "ctrl+r", "F5", "ctrl+1", "ctrl+2", "ctrl+5", "alt+ArrowLeft", "ctrl+l", "ctrl+t", "ctrl+w"]) assert.equal(press(k, "tab"), undefined, k);
  assert.equal(press("ctrl+,", "tab"), "settings");
  assert.equal(press("ctrl+/", "tab"), "shortcuts");
  assert.equal(press("cmd+,", "tab", {}, true), undefined, "the browser's own settings on a Mac");
});

test("the Mac app's menus have them already", () => {
  for (const k of ["cmd+f", "cmd+1", "ctrl+f"]) assert.equal(press(k, "menus", {}, true), undefined, k);
  assert.equal(press("cmd+3", "window", {}, true), "week");
  assert.equal(press("ctrl+3", "window", {}, true), undefined);
});

test("a key held down counts once, and other keyboards have the same pages", () => {
  assert.equal(press("ctrl+f", "app", { repeat: true }), undefined);
  assert.equal(press("ctrl+&", "app", { code: "Digit1" }), "home");
  assert.equal(press("ctrl+4", "app", { code: "Numpad4" }), "library");
});
