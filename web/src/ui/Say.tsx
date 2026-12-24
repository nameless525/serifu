import { For, type JSX } from "solid-js";
import "../player/signature.css";

/**
 * Signature 2: the voice. Only for lines somebody speaks, and the few times the
 * app itself does. Text goes in as text nodes, so markup in a subtitle stays text.
 *
 * hero    on the paused frame, sized by the window
 * player  takes its size from the parent
 * inline  in running lists, takes its alignment from the parent
 */
export function Say(props: { text: string; size?: "hero" | "player" | "inline"; italic?: boolean; class?: string }): JSX.Element {
  return (
    <span class={`voice voice-${props.size ?? "hero"}${props.class ? ` ${props.class}` : ""}`} style={props.italic ? { "font-style": "italic" } : undefined}>
      <For each={props.text.split("\n")}>
        {(line, i) => (
          <>
            {i() > 0 && <br />}
            {line}
          </>
        )}
      </For>
    </span>
  );
}
export default Say;
