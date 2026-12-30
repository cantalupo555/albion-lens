import { createMemo, For, Show } from "solid-js";
import type { DungeonRunDTO } from "../api";
import EmptyState from "../components/EmptyState";
import PageHeader from "../components/PageHeader";
import { dungeonName, formatElapsedMs, formatInt } from "../format";
import { snapshot } from "../store";

function tierLabel(tier: number): string {
  return tier >= 0 ? `T${tier + 1}` : "—";
}

function durationMs(run: DungeonRunDTO, now: number): number {
  const entered = Date.parse(run.entered_at);
  // Mirror backend Duration(): a non-zero exited_at always wins (even
  // before entered_at; the formatter clamps negatives to 0s); only the
  // zero time falls back to now.
  const end = run.exited_at.startsWith("0001-01-01") ? now : Date.parse(run.exited_at);
  return end - entered;
}

/** What the loot is worth, unless the value of every item is missing. */
function lootValue(run: DungeonRunDTO): string {
  return run.loot > 0 && run.loot_unvalued === run.loot
    ? "value unknown"
    : `${formatInt(run.loot_value)} silver`;
}

function lootItems(run: DungeonRunDTO): string {
  const items = `${formatInt(run.loot)} ${run.loot === 1 ? "item" : "items"}`;
  return run.loot_unvalued > 0 && run.loot_unvalued < run.loot
    ? `${items}, ${formatInt(run.loot_unvalued)} without a value`
    : items;
}

function entranceLabel(closeAt: string, now: number): string {
  if (closeAt.startsWith("0001-01-01")) {
    return "The entrance stays open"; // as in Avalonian dungeons
  }
  const left = Date.parse(closeAt) - now;
  return left > 0 ? `Entrance closes in ${formatElapsedMs(left)}` : "Entrance closed";
}

export default function Dungeons() {
  const newestFirst = createMemo(() => [...snapshot().recent_runs].reverse());

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <section aria-labelledby="dungeons-active-heading">
        <PageHeader title="Dungeons" id="dungeons-active-heading" />
        <Show
          when={snapshot().active_dungeon}
          keyed
          fallback={<p class="text-sm text-mist">No active dungeon run.</p>}
        >
          {(run) => (
            <div class="rounded-xl border border-gold/40 bg-panel-2 p-4 text-sm">
              <p>
                <span class="font-semibold text-gold-bright">Active:</span>{" "}
                {dungeonName(run.mode, "type not known yet")} (
                {run.faction ? `${run.faction} enemies` : "—"}, {tierLabel(run.tier)},{" "}
                {formatElapsedMs(durationMs(run, Date.now()))})
              </p>
              <p class="mt-1 text-mist">
                {run.mode === "Unknown" && "The first chest or shrine in sight tells the type. "}
                {entranceLabel(run.close_at, Date.now())}
              </p>
              <p class="mt-1 text-mist">
                So far: {formatInt(run.fame)} fame, {formatInt(run.respec)} ReSpec,{" "}
                {formatInt(run.silver)} silver, {formatInt(run.kills)} player kills
              </p>
              <p class="mt-1 text-mist">
                Loot: <span class="text-fg">{lootValue(run)}</span> ({lootItems(run)})
              </p>
            </div>
          )}
        </Show>
      </section>

      <section class="mt-6">
        <h3 id="dungeons-runs-heading" class="section-title">
          Runs
        </h3>
        <Show
          when={newestFirst().length > 0}
          fallback={
            <EmptyState
              title="No dungeon runs yet."
              hint="Enter a dungeon while Albion Lens is open, and the run appears here."
            />
          }
        >
          {/* biome-ignore lint/a11y/noNoninteractiveTabindex: scrollable region must be focusable for keyboard scrolling */}
          <section tabindex="0" aria-labelledby="dungeons-runs-heading" class="scroll-list">
            <table class="data-table">
              <thead>
                <tr>
                  <th scope="col">Mode</th>
                  <th scope="col">Enemies</th>
                  <th scope="col">Tier</th>
                  <th scope="col">Duration</th>
                  <th scope="col" class="num">
                    Fame
                  </th>
                  <th scope="col" class="num">
                    Player kills
                  </th>
                  <th scope="col" class="num">
                    Loot
                  </th>
                  <th scope="col">Status</th>
                </tr>
              </thead>
              <tbody>
                <For each={newestFirst()} keyed={false}>
                  {(run) => (
                    <tr class={run().status === "Incomplete" ? "opacity-60" : ""}>
                      <td>{dungeonName(run().mode, "Not identified")}</td>
                      <td>{run().faction || "—"}</td>
                      <td>{tierLabel(run().tier)}</td>
                      <td>{formatElapsedMs(durationMs(run(), Date.now()))}</td>
                      <td class="num">{formatInt(run().fame)}</td>
                      <td class="num">{run().kills}</td>
                      <td class="num">
                        {lootValue(run())}
                        <span class="block text-xs text-mist">{lootItems(run())}</span>
                      </td>
                      <td>{run().status}</td>
                    </tr>
                  )}
                </For>
              </tbody>
            </table>
          </section>
        </Show>
      </section>
    </div>
  );
}
