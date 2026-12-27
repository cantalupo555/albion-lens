import { createMemo, For, Show } from "solid-js";
import EmptyState from "../components/EmptyState";
import PageHeader from "../components/PageHeader";
import { formatClock } from "../format";
import {
  clearZoneHistory,
  createZoneClearHandler,
  createZoneElapsed,
  snapshot,
  zoneHistory,
} from "../store";

export default function Zone() {
  const newestFirst = createMemo(() => [...zoneHistory()].reverse());
  const elapsed = createZoneElapsed();

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <section aria-labelledby="zone-heading">
        <PageHeader title="Map history" id="zone-heading" />
        <p class="text-sm">
          <span class="text-mist">Current:</span> {snapshot().zone.display || "Unknown"}
        </p>
        <p class="text-sm">
          <span class="text-mist">Time in zone:</span> {elapsed()}
        </p>

        <div class="mt-6 flex items-center justify-between">
          <h3 id="zone-history-heading" class="section-title">
            Visited maps
          </h3>
          <button
            type="button"
            onClick={createZoneClearHandler(clearZoneHistory)}
            class="rounded-full border border-white/25 px-3 py-1 text-xs text-mist focus-visible:outline-2 focus-visible:outline-gold-bright"
          >
            Clear history
          </button>
        </div>
        <Show
          when={newestFirst().length > 0}
          fallback={
            <EmptyState
              title="No maps visited yet."
              hint="Change maps in the game while Albion Lens is open, and each one appears here."
            />
          }
        >
          {/* biome-ignore lint/a11y/noNoninteractiveTabindex: scrollable region must be focusable for keyboard scrolling */}
          <ul tabindex="0" aria-labelledby="zone-history-heading" class="scroll-list">
            <For each={newestFirst()}>
              {(entry) => (
                <li class="flex items-baseline gap-3 rounded-lg border border-white/5 bg-panel px-3 py-2 text-sm">
                  <span class="shrink-0 text-mist">{formatClock(entry.timestamp)}</span>
                  <span class="min-w-0 flex-1 break-words">{entry.display}</span>
                </li>
              )}
            </For>
          </ul>
        </Show>
      </section>
    </div>
  );
}
