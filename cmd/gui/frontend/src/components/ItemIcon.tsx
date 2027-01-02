import { createSignal, Show } from "solid-js";

/**
 * Picture of an item, by the name the game's files use. A bag of the same size
 * takes its place while it loads, and stays when there is none. fallback replaces it.
 */
export default function ItemIcon(props: { name: string; fallback?: string; large?: boolean }) {
  const [state, setState] = createSignal<"loading" | "shown" | "missing">("loading");
  const size = () => (props.large ? "size-12" : "size-8");
  return (
    <span class={`relative flex ${size()} shrink-0 items-center justify-center`} aria-hidden="true">
      <Show when={state() !== "shown"}>
        <span class={props.large ? "text-3xl" : ""}>{props.fallback ?? "🎒"}</span>
      </Show>
      <Show when={props.name !== "" && state() !== "missing"}>
        <img
          src={`/icons/${props.name}.png`}
          alt=""
          loading="lazy"
          onLoad={() => setState("shown")}
          onError={() => setState("missing")}
          class={`absolute inset-0 ${size()} ${state() === "shown" ? "" : "opacity-0"}`}
        />
      </Show>
    </span>
  );
}
