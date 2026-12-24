import { Show } from "solid-js";
import { homeQ } from "../lib/data";
import { Posters } from "./bits";

/** A row of shows under an empty place, so there is always a next step. */
export default function Suggest() {
  const home = homeQ.use();
  return (
    <Show when={home.data()?.shelves.find((s) => s.items.length)}>
      {(s) => <><div class="head after"><h2>{s().title}</h2><a class="quiet" href={`/browse?${s().query}`}>See all</a></div><Posters items={s().items} rows={1} /></>}
    </Show>
  );
}
