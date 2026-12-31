import { createSignal, Show } from "solid-js";
import type { DamageSetupDTO } from "../api";
import { snapshot } from "../store";

// Until the app closes, since the answer to "are you in a party" can stay no.
const [hidden, setHidden] = createSignal(false);

/** The one thing to do next so that every hit counts, or nothing. */
function hint(setup: DamageSetupDTO): string {
  const party = "If you are in a party, open the game's party finder.";
  if (!setup.self) {
    return `Open your profile in the game.${setup.party ? "" : ` ${party}`}`;
  }
  if (!setup.party) {
    return party;
  }
  return setup.waiting.length > 0 ? `Get close to ${setup.waiting.join(", ")}.` : "";
}

export default function DamageHints(props: { setup: DamageSetupDTO | undefined }) {
  const shown = () =>
    props.setup?.mid_map && snapshot().online && !hidden() ? hint(props.setup) : "";
  // The outer element is always there, so that screen readers read what appears in it.
  return (
    <div role="status">
      <Show when={shown()}>
        <div
          id="damage-hints"
          class="mb-4 flex items-center gap-4 rounded-xl border border-gold/30 bg-panel-2 px-4 py-3 text-sm"
        >
          <p class="min-w-0 flex-1">
            <span class="font-medium text-gold-bright">To count everyone's damage:</span> {shown()}{" "}
            <span class="text-mist">Or change maps together.</span>
          </p>
          <button
            type="button"
            onClick={() => setHidden(true)}
            class="shrink-0 rounded-lg px-2 py-1 text-xs text-mist hover:text-fg focus-visible:outline-2 focus-visible:outline-gold-bright"
          >
            Hide
          </button>
        </div>
      </Show>
    </div>
  );
}
