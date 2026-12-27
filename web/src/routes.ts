import Home from "./pages/Home";
import { kit } from "./lib/app";
import type { RouteDef } from "./lib/router";
import { browseKey, downloadsQ, homeQ, libraryQ, mediaQ, searchQ, weekQ } from "./lib/data";
import { phone } from "./lib/platform";
import { weekStart } from "./lib/time";

/** Every page. Home is in the first bundle, the rest arrive when their link is touched. */
export const routes: RouteDef[] = [
  { path: "/", tab: "home", load: () => Promise.resolve({ default: Home }), data: () => homeQ.prefetch() },
  { path: "/browse", tab: "browse", load: () => import("./pages/Browse"), data: (_, q) => searchQ.prefetch(browseKey(q)) },
  { path: "/week", tab: "week", load: () => import("./pages/Week"), data: (_, q) => weekQ.prefetch(weekStart(Number(q.get("from")) || Date.now() / 1000)) },
  { path: "/title/:id", load: () => import("./pages/Title"), data: (p) => mediaQ.prefetch(Number(p.id)) },
  { path: "/downloads", tab: "downloads", load: () => import("./pages/Downloads"), data: () => downloadsQ.prefetch() },
  { path: "/library/downloads", tab: "downloads", load: () => import("./pages/Downloads"), data: () => downloadsQ.prefetch() }, // where it was before 0.3
  { path: "/library", tab: "library", load: () => import("./pages/Library"), data: () => libraryQ.prefetch() },
  { path: "/library/:view", tab: "library", load: () => import("./pages/Library"), data: () => libraryQ.prefetch() },
  { path: "/settings", tab: "settings", load: () => import("./pages/Settings") },
  { path: "/watch/:id/:ep", load: async () => { const page = import("./player/index"); if (phone) kit.touch = await import("./player/touch"); return page; } },
];
