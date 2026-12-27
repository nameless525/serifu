/** Whether this page is on the phone's Home Screen, and whether it has been told how it gets there. */
interface Offer extends Event { prompt(): Promise<unknown>; userChoice: Promise<{ outcome: "accepted" | "dismissed" }> }
declare global { interface Window { /** Chrome's own way to install a page, kept by index.html. Only over https. */ serifuInstall?: Offer } }

export const onHome = () => matchMedia("(display-mode: standalone), (display-mode: minimal-ui)").matches || (navigator as { standalone?: boolean }).standalone === true;

const TOLD = "serifu.home";
export const told = () => { try { return localStorage.getItem(TOLD) === "1"; } catch { return true; } };
export const tellNoMore = () => { try { localStorage.setItem(TOLD, "1"); } catch { /* private window */ } };
