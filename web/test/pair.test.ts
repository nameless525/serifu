import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

// The page stands alone, so what it decides is read out of it.
const page = readFileSync(new URL("../public/pair.html", import.meta.url), "utf8");
const pure = /\/\* pure:.*?\*\/([\s\S]*?)\/\* end of pure \*\//.exec(page)![1];
const { digits, better, scanned, trouble } = new Function(`${pure}; return { digits, better, scanned, trouble };`)() as {
  digits: (s: string) => string; scanned: (hash: string) => string; better: (at: URL, local: string) => string; trouble: (answer: unknown, computer: string) => string;
};

test("the digits come out of whatever is typed or pasted", () => {
  assert.equal(digits("123 456"), "123456");
  assert.equal(digits("Code: 12-34-56."), "123456");
  assert.equal(digits("12345678"), "123456");
  assert.equal(digits("abc"), "");
});

test("a phone moves to the computer's name once, and only where that is better", () => {
  const local = "http://name.local:4650";
  assert.equal(better(new URL("http://192.168.1.5:4650/pair"), local), local);
  assert.equal(better(new URL("http://name.local:4650/pair"), local), "", "it is there already");
  assert.equal(better(new URL("http://other.local:4650/pair"), local), "", "never on from a name");
  assert.equal(better(new URL("http://100.101.1.2:4650/pair"), local), "", "Tailscale's address stays");
  assert.equal(better(new URL("https://pc.example.ts.net/pair"), local), "");
  assert.equal(better(new URL("http://192.168.1.5:4650/pair"), ""), "");
  assert.equal(better(new URL("http://192.168.1.5:4650/pair"), "nonsense"), "");
});

test("only what a code holds is taken for a secret", () => {
  assert.equal(scanned("#Zm9vYmFyYmF6cXV4-_1234"), "Zm9vYmFyYmF6cXV4-_1234");
  for (const other of ["", "#", "#phones", "#downloads", "#<b>not a secret at all</b>", "#" + "x".repeat(400)]) assert.equal(scanned(other), "", other);
});

test("what went wrong is said in the server's words, or in plain ones", () => {
  assert.equal(trouble({ error: { message: "That code isn’t right.", hint: "Look again." } }, "The Mac"), "That code isn’t right. Look again.");
  assert.match(trouble({}, "The Mac"), /Try once more/);
  assert.match(trouble(null, "The Mac"), /^The Mac isn’t answering/);
});

test("the server can fill it in, and nothing is fetched but icons", () => {
  assert.ok(page.includes('<script id="boot" type="application/json">null</script>'));
  const own = [...page.matchAll(/(?:src|href)="([^"]+)"/g)].map((m) => m[1]);
  assert.deepEqual(own.filter((u) => !/^\/icon(-\d+)?\.(svg|png)$/.test(u)), []);
});
