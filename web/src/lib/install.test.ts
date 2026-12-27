import { test } from "node:test";
import assert from "node:assert/strict";
import { helpFor, whereIs } from "./install.ts";

const I = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) ";
const A = "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) ";
const signs = (ua: string, os: "ios" | "android", tablet = false) => helpFor(whereIs(ua, os, tablet)).steps.map((s) => s.sign).join(" ");

test("the browser is told from its name", () => {
  const is = (ua: string, os: "ios" | "android") => whereIs(ua, os).browser;
  assert.equal(is(`${I}Version/26.3 Mobile/15E148 Safari/604.1`, "ios"), "safari");
  assert.equal(is(`${I}CriOS/140.0.0.0 Mobile/15E148 Safari/604.1`, "ios"), "chrome");
  assert.equal(is(`${I}FxiOS/140.0 Mobile/15E148 Safari/605.1.15`, "ios"), "firefox");
  assert.equal(is(`${I}Version/18.0 EdgiOS/140.0 Mobile/15E148 Safari/604.1`, "ios"), "edge");
  assert.equal(is(`${I}Mobile/15E148 Instagram 300.0`, "ios"), "inside");
  assert.equal(is(`${I}Mobile/15E148`, "ios"), "inside");
  assert.equal(is(`${A}Chrome/140.0.0.0 Mobile Safari/537.36`, "android"), "chrome");
  assert.equal(is(`${A}SamsungBrowser/28.0 Chrome/130.0.0.0 Mobile Safari/537.36`, "android"), "samsung");
  assert.equal(is(`${A}Chrome/140.0.0.0 Mobile Safari/537.36 EdgA/140.0`, "android"), "edge");
  assert.equal(is("Mozilla/5.0 (Android 15; Mobile; rv:140.0) Gecko/140.0 Firefox/140.0", "android"), "firefox");
  assert.equal(is("Mozilla/5.0 (Linux; Android 15; Pixel; wv) AppleWebKit/537.36 Version/4.0 Chrome/140.0 Mobile Safari/537.36", "android"), "inside");
});

test("Safari's way is another one since 26, whose system calls itself 18 for good", () => {
  assert.equal(whereIs(`${I}Version/26.3 Mobile/15E148 Safari/604.1`, "ios").version, 26);
  assert.equal(signs(`${I}Version/26.3 Mobile/15E148 Safari/604.1`, "ios"), "round share down add done");
  assert.equal(signs(`${I}Version/18.5 Mobile/15E148 Safari/604.1`, "ios"), "share add done");
  const ipad = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.3 Safari/605.1.15";
  assert.equal(signs(ipad, "ios", true), "share down add done");
});

test("inside another app there is only the way out", () => {
  const h = helpFor(whereIs(`${I}Mobile/15E148`, "ios"));
  assert.equal(h.steps.length, 0);
  assert.match(h.note!, /Safari/);
});

test("every browser gets steps that name the Home Screen or installing", () => {
  for (const browser of ["safari", "chrome", "firefox", "edge", "samsung", "opera", "other"] as const) for (const os of ["ios", "android"] as const) {
    const h = helpFor({ os, browser, version: 26 });
    assert.ok(h.steps.length >= 2, `${os} ${browser}`);
    assert.match(h.steps.map((s) => s.text).join(" "), /Home [Ss]creen|phone/);
  }
});
