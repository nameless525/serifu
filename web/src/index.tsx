import { render } from "solid-js/web";
import "./styles/tokens.css";
import "./styles/base.css";
import App from "./App";
import { guardPlaying, watchIntent } from "./lib/handoff";
import { guest, phone } from "./lib/platform";
import { onLost, startRouter, warm } from "./lib/router";
import { api } from "./lib/api";
import { adoptSettings, applyTheme, boot, connect, setDemo, setDoctor, setVersion, toast } from "./lib/state";
import { routes } from "./routes";

applyTheme();
guardPlaying();
onLost(() => toast("That page could not be opened. Serifu may have stopped.", { label: "Reload", run: () => location.reload() }));
void startRouter(routes);
const show = () => { render(() => <App />, document.getElementById("app")!); };
// What only phones need, styles too. In our app it comes from the same phone, in a browser from the next room.
if (phone) void import("./phone").then((m) => m.startPhone()).finally(show); else show();

if (!boot) {
  // Under `vite dev` nothing is inlined.
  api.boot().then((b) => { adoptSettings(b.settings); setDoctor(b.doctor); setVersion(b.version); setDemo(b.demo); }, () => {});
}
// Everything below can wait until the first page is on screen.
requestAnimationFrame(() => setTimeout(() => {
  if (guest) void import("./lib/guest").finally(connect); else connect();
  watchIntent();
  void import("./lib/shell").then((m) => m.startShell());
  (window.requestIdleCallback ?? setTimeout)(warm);
}, 0));
