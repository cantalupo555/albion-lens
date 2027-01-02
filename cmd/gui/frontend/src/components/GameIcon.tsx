import type { JSX } from "@solidjs/web";
import { createMemo, createSignal, Show } from "solid-js";
import { snapshot } from "../store";

/**
 * A picture of the game's own windows, by the name the game's files use. It is read
 * from the installed game, so fallback has to do when there is none. The size comes
 * from class. Without alt, what it stands for must also be there in text.
 */
export default function GameIcon(props: {
  name: string;
  class: string;
  alt?: string;
  fallback?: JSX.Element;
}) {
  // The game can be found after the page opened, and another name is another picture.
  const source = createMemo(() =>
    snapshot().game_data.folder ? `/game-icons/${props.name}.png` : "",
  );
  const [missing, setMissing] = createSignal(() => source() === "");
  return (
    <Show when={!missing()} fallback={props.fallback}>
      <img
        src={source()}
        alt={props.alt ?? ""}
        onError={() => setMissing(true)}
        class={`shrink-0 object-contain ${props.class}`}
      />
    </Show>
  );
}
