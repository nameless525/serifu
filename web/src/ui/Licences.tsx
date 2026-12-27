import { createSignal, onMount, Show } from "solid-js";
import { api, asFailure, type ApiFailure } from "../lib/api";
import { Dialog, Failed, SheetHead } from "./bits";

/** The licences of everything inside, where there is no folder to find them in. */
export default function Licences(props: { onClose: () => void }) {
  const [text, setText] = createSignal("");
  const [wrong, setWrong] = createSignal<ApiFailure>();
  const read = () => { setWrong(); api.licences().then(setText, (e) => setWrong(asFailure(e))); };
  onMount(read);
  return (
    <Dialog label="Licences" onClose={props.onClose}>
      <div class="sheet licences">
        <SheetHead title="Licences" onClose={props.onClose} />
        <Show when={!wrong()} fallback={<Failed error={wrong()!} retry={read} />}>
          <Show when={text()} fallback={<p class="quiet">Reading…</p>}><pre>{text()}</pre></Show>
        </Show>
      </div>
    </Dialog>
  );
}
