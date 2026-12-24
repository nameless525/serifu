import { toast } from "../lib/state";
export const copy = (text: string) => navigator.clipboard.writeText(text).then(() => toast("Copied."), () => toast("That couldn’t be copied."));
