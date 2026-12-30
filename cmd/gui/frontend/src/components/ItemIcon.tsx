import { createSignal, Show } from "solid-js";

/**
 * Picture of an item, by the name the game's files use. A bag of the same size
 * takes its place while it loads, and stays when there is none. fallback replaces it.
 */
export default function ItemIcon(props: { name: string; fallback?: string }) {
  const [state, setState] = createSignal<"loading" | "shown" | "missing">("loading");
  return (
    <span class="relative flex size-8 shrink-0 items-center justify-center" aria-hidden="true">
      <Show when={state() !== "shown"}>
        <span>{props.fallback ?? "🎒"}</span>
      </Show>
      <Show when={props.name !== "" && state() !== "missing"}>
        <img
          src={`/icons/${props.name}.png`}
          alt=""
          loading="lazy"
          onLoad={() => setState("shown")}
          onError={() => setState("missing")}
          class={`absolute inset-0 size-8 ${state() === "shown" ? "" : "opacity-0"}`}
        />
      </Show>
    </span>
  );
}
