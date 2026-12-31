import { Show } from "solid-js";
import { activeView, snapshot } from "../store";

/**
 * Tells how to be recognized. The game names the character by itself only when a map loads. The
 * damage meter has its own hints.
 */
export default function CharacterNotice() {
  // The outer element is always there, so that screen readers read what appears in it.
  return (
    <div role="status">
      <Show when={snapshot().online && !snapshot().player && activeView() !== "damage"}>
        <div
          id="character-notice"
          class="mx-6 mt-4 rounded-xl border border-gold/30 bg-panel-2 px-4 py-3 text-sm"
        >
          <p class="font-medium text-gold-bright">
            Albion Lens does not know yet which character you are playing.
          </p>
          <p class="mt-1 text-mist">Any of these in the game can tell:</p>
          <ul class="mt-1 list-disc space-y-0.5 pl-5 text-mist">
            <li>Pick up silver from the ground, while no one shares it with you</li>
            <li>Gain some fame</li>
            <li>Open your profile</li>
            <li>Create or join a party</li>
            <li>Change maps or log in again, which also tells the zone</li>
          </ul>
          <p class="mt-1 text-xs text-mist">
            If you played with Albion Lens closed, gain some fame and also open your profile.
          </p>
        </div>
      </Show>
    </div>
  );
}
