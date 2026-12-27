/** What lies on what, from the top. */
const ORDER = ["menu", "sheet", "script", "player", "page"] as const;
export type Layer = (typeof ORDER)[number];

/**
 * What Android's back closes. `page` says that there is one to go back to. Without any, a page that was
 * opened directly leads home, and home is the end: undefined.
 */
export function topmost(open: Partial<Record<Layer, boolean>>, home: boolean): Layer | "home" | undefined {
  return ORDER.find((k) => open[k]) ?? (home ? undefined : "home");
}
