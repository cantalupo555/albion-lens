import { createSignal, For, Show } from "solid-js";
import type { DamageSetupDTO } from "../api";
import { snapshot } from "../store";

// Until the app closes, since the answer to "are you in a party" can stay no.
const [hidden, setHidden] = createSignal(false);

/** What to do so that every hit counts, by what is known so far. */
function hints(setup: DamageSetupDTO, player: string): { who: string; what: string }[] {
  const out = [];
  if (!setup.self) {
    out.push({
      who: "You",
      what: "Open your profile in the game, where your attributes are. Your damage then counts from the first hit.",
    });
  } else if (!player) {
    out.push({
      who: "You",
      what: "Your damage already counts. Gain some fame or pick up silver alone, and your name appears.",
    });
  }
  if (!setup.party) {
    out.push({
      who: "Are you in a party?",
      what: "Leave it and join again, and Albion Lens learns who is in it.",
    });
  } else if (setup.waiting.length > 0) {
    out.push({
      who: setup.waiting.join(", "),
      what: "Damage counts once they come into your sight again.",
    });
  }
  return out;
}

export default function DamageHints(props: { setup: DamageSetupDTO | undefined }) {
  const shown = () =>
    props.setup?.mid_map && snapshot().online && !hidden()
      ? hints(props.setup, snapshot().player)
      : [];
  // The outer element is always there, so that screen readers read what appears in it.
  return (
    <div role="status">
      <Show when={shown().length > 0}>
        <div
          id="damage-hints"
          class="mb-4 flex items-start gap-4 rounded-xl border border-gold/30 bg-panel-2 px-4 py-3 text-sm"
        >
          <div class="min-w-0 flex-1">
            <p class="font-medium text-gold-bright">To count everyone's damage</p>
            <dl class="mt-1 space-y-1">
              <For each={shown()} keyed={false}>
                {(hint) => (
                  <div>
                    <dt class="inline font-medium">{hint().who}</dt>{" "}
                    <dd class="inline text-mist">{hint().what}</dd>
                  </div>
                )}
              </For>
            </dl>
            <p class="mt-2 text-xs text-mist">
              Changing maps together with your party does all of this at once.
            </p>
          </div>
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
