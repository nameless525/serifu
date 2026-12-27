import { toast } from "../lib/state";
/** Over plain http there is no clipboard, only the old way: what is selected in a field. A sheet lets nothing outside it have the focus, so it goes in there. */
function byHand(text: string): boolean {
  const was = document.activeElement as HTMLElement | null;
  const t = document.createElement("textarea");
  t.value = text;
  t.readOnly = true;
  t.style.cssText = "position:fixed;top:0;opacity:0";
  (was?.closest("dialog") ?? document.body).append(t);
  t.select();
  try { return document.execCommand("copy"); } catch { return false; } finally { t.remove(); was?.focus({ preventScroll: true }); }
}
export const copy = (text: string) => (navigator.clipboard ? navigator.clipboard.writeText(text) : byHand(text) ? Promise.resolve() : Promise.reject())
  .then(() => toast("Copied."), () => toast("That couldn’t be copied."));
