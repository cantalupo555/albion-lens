import { createSignal, For, onSettled, Show } from "solid-js";
import type { PartyMemberDTO } from "../api";
import { snapshot } from "../store";

function label(member: PartyMemberDTO): string {
  return (member.name || "Name not known yet") + (member.self ? " (you)" : "");
}

/** How many players are in the party, and who they are after a click. */
export default function PartyMenu() {
  const [open, setOpen] = createSignal(false);
  let box: HTMLDivElement | undefined;
  let button: HTMLButtonElement | undefined;

  onSettled(() => {
    const outside = (event: PointerEvent) => {
      if (!box?.contains(event.target as Node)) {
        setOpen(false);
      }
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape" && open()) {
        setOpen(false);
        button?.focus();
      }
    };
    document.addEventListener("pointerdown", outside);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", outside);
      document.removeEventListener("keydown", onKey);
    };
  });

  return (
    <div
      ref={(el) => {
        box = el;
      }}
      class="relative row-span-2 ml-7"
    >
      <dt class="text-xs text-mist">Party</dt>
      <dd class="text-lg font-semibold">
        <button
          ref={(el) => {
            button = el;
          }}
          type="button"
          aria-expanded={open() ? "true" : "false"}
          title={snapshot().party.map(label).join("\n")}
          onClick={() => setOpen(!open())}
          class="rounded underline decoration-mist decoration-dotted underline-offset-4 hover:text-gold-bright focus-visible:outline-2 focus-visible:outline-gold-bright"
        >
          {snapshot().party.length} players
        </button>
        <Show when={open()}>
          <ul class="absolute left-0 top-full mt-2 max-h-80 min-w-44 space-y-1 text-sm font-normal overflow-y-auto rounded-xl border border-white/15 bg-panel-2 p-3 shadow-lg">
            <For each={snapshot().party} keyed={false}>
              {(member) => (
                <li
                  class={`whitespace-nowrap ${member().self ? "font-medium text-gold-bright" : member().name ? "" : "text-mist"}`}
                >
                  {label(member())}
                </li>
              )}
            </For>
          </ul>
        </Show>
      </dd>
    </div>
  );
}
