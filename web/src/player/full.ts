/**
 * How the picture gets the whole screen under a thumb. "turn": our app keeps it on its side, it has the screen anyway.
 * "page": the browser can do it. "video": an iPhone's Safari only shows the video alone, with its own controls.
 * undefined: not at all, so there is no button. An iPad lets no app turn its screen, and a page on the Home Screen of an iPhone has all of it.
 */
export type Full = "turn" | "page" | "video" | undefined;
export const fullBy = (o: { app: boolean; pad: boolean; page: boolean; video: boolean; home: boolean }): Full =>
  o.app ? (o.pad ? undefined : "turn") : o.page ? "page" : o.video && !o.home ? "video" : undefined;
