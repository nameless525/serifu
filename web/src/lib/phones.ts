/** The phones that may use this Serifu (spec, section 18). Only the computer's own page has them, and Settings fetches this. */
import { createSignal } from "solid-js";
import { asFailure, get, send } from "./api";
import { desk } from "./platform";
import { on } from "./state";
import type { PhoneCode, Phones, PhoneWay } from "./types";

/** null: this Serifu has no such thing. */
const [phones, put] = createSignal<Phones | null>();
export { phones };
const keep = (p: Phones) => { put(p); };

export const loadPhones = () => (desk ? get<Phones>("/api/phones").then(keep, (e) => { if (asFailure(e).status === 404) put(null); }) : undefined);
/** The switch moves at once. `loadPhones` puts it back when that was refused. */
export const letPhones = (yes: boolean) => { put((p) => p && { ...p, on: yes }); return send<Phones>("PUT", "/api/phones", { on: yes }).then(keep); };
export const removePhone = (id: string) => send<Phones>("DELETE", `/api/phones/${encodeURIComponent(id)}`).then(keep);
/** Ends the code before it. */
export const newCode = (way: PhoneWay["kind"]) => send<PhoneCode>("POST", "/api/phones/code", { way });
on("phones", (e) => keep(e.phones));
