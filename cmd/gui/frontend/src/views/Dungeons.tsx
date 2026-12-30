import { createMemo, createSignal, For, Show } from "solid-js";
import type { DungeonRunDTO } from "../api";
import EmptyState from "../components/EmptyState";
import PageHeader from "../components/PageHeader";
import { dungeonName, formatAmount, formatDateTime, formatElapsedMs, formatInt } from "../format";
import { snapshot } from "../store";

/** As the game writes it for items: T4.2 is tier 4 and level 2. */
function tierLabel(run: DungeonRunDTO): string {
  if (run.tier < 0) {
    return "—";
  }
  return run.level < 0 ? `T${run.tier + 1}` : `T${run.tier + 1}.${run.level}`;
}

function durationMs(run: DungeonRunDTO, now: number): number {
  const entered = Date.parse(run.entered_at);
  // Mirror backend Duration(): a non-zero exited_at always wins (even
  // before entered_at; the formatter clamps negatives to 0s); only the
  // zero time falls back to now.
  const end = run.exited_at.startsWith("0001-01-01") ? now : Date.parse(run.exited_at);
  return end - entered;
}

const plural = (n: number, one: string, many: string) => `${formatInt(n)} ${n === 1 ? one : many}`;

/** A rate of less than a minute would only tell how good the first room was. */
function perHour(value: number, ms: number): string {
  return ms < 60_000 ? "" : `${formatInt((value * 3_600_000) / ms)} per hour`;
}

const noLootValue = (run: DungeonRunDTO) => run.loot > 0 && run.loot_unvalued === run.loot;

function lootNote(run: DungeonRunDTO): string {
  const items = plural(run.loot, "item", "items");
  return run.loot_unvalued > 0 && !noLootValue(run)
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

function Stat(props: { label: string; value: string; note?: string; main?: boolean }) {
  return (
    <div>
      <dt class="text-xs text-mist">{props.label}</dt>
      <dd class={`font-semibold tabular-nums ${props.main ? "text-xl text-gold-bright" : ""}`}>
        {props.value}
      </dd>
      <Show when={props.note}>
        <dd class="text-xs text-mist">{props.note}</dd>
      </Show>
    </div>
  );
}

const CHIPS: Record<string, string> = {
  Active: "border-gold/50 text-gold-bright",
  Done: "border-loot/40 text-loot",
};

/** One run. What it did not give, such as faction points without a faction, is left out. */
function RunCard(props: { run: DungeonRunDTO; now: number }) {
  const active = () => props.run.status === "Active";
  const ms = () => durationMs(props.run, props.now);
  // The end of an incomplete run was not seen, so its time says little.
  const rate = (value: number) => (props.run.status === "Incomplete" ? "" : perHour(value, ms()));
  const details = () =>
    [
      props.run.faction && `${props.run.faction} enemies`,
      props.run.map && `Entrance in ${props.run.map}`,
      props.run.floors > 1 && `${props.run.floors} floors`,
      props.run.party > 1 && `Party of ${props.run.party}`,
    ].filter(Boolean);
  return (
    <article
      class={`rounded-xl border bg-panel p-4 text-sm ${active() ? "border-gold/40" : "border-white/10"}`}
    >
      <header class="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span class="rounded-md bg-panel-2 px-2 py-0.5 font-semibold text-gold-bright">
          {tierLabel(props.run)}
        </span>
        <h4 class="text-base font-semibold">
          {dungeonName(props.run.mode, active() ? "Type not known yet" : "Not identified")}
        </h4>
        <span
          class={`rounded-full border px-2 text-xs ${CHIPS[props.run.status] ?? "border-white/20 text-mist"}`}
        >
          {props.run.status}
        </span>
        <span class="ml-auto text-xs text-mist">{formatDateTime(props.run.entered_at)}</span>
        <span class="font-semibold tabular-nums">{formatElapsedMs(ms())}</span>
      </header>
      <Show when={details().length > 0}>
        <p class="mt-1 text-xs text-mist">{details().join(" · ")}</p>
      </Show>
      <Show when={active()}>
        <p class="mt-1 text-xs text-mist">
          {props.run.mode === "Unknown" && "The first enemy in sight tells the type. "}
          {entranceLabel(props.run.close_at, props.now)}
        </p>
      </Show>
      <dl class="mt-3 grid grid-cols-[repeat(auto-fill,minmax(9rem,1fr))] gap-x-4 gap-y-3">
        <Stat main label="Fame" value={formatInt(props.run.fame)} note={rate(props.run.fame)} />
        <Stat
          main
          label="ReSpec"
          value={formatInt(props.run.respec)}
          note={rate(props.run.respec)}
        />
        <Stat
          main
          label="Total value"
          value={formatInt(props.run.silver + props.run.loot_value)}
          note={
            noLootValue(props.run)
              ? "without the loot"
              : rate(props.run.silver + props.run.loot_value)
          }
        />
        <Stat label="Silver" value={formatInt(props.run.silver)} />
        <Stat
          label="Loot value"
          value={noLootValue(props.run) ? "Unknown" : formatInt(props.run.loot_value)}
          note={lootNote(props.run)}
        />
        <For each={props.run.points}>
          {(points) => <Stat label={points.name} value={formatAmount(points.gained)} />}
        </For>
        <Show when={props.run.kills > 0}>
          <Stat label="Player kills" value={formatInt(props.run.kills)} />
        </Show>
        <Show when={props.run.deaths > 0}>
          <Stat label="Deaths" value={formatInt(props.run.deaths)} />
        </Show>
      </dl>
    </article>
  );
}

const PAGE = 20;

export default function Dungeons() {
  const newestFirst = createMemo(() => [...snapshot().recent_runs].reverse());
  const [limit, setLimit] = createSignal(PAGE);

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <section aria-labelledby="dungeons-active-heading">
        <PageHeader title="Dungeons" id="dungeons-active-heading" />
        <Show
          when={snapshot().active_dungeon}
          keyed
          fallback={<p class="text-sm text-mist">No active dungeon run.</p>}
        >
          {(run) => <RunCard run={run} now={Date.now()} />}
        </Show>
      </section>

      <section class="mt-6" aria-labelledby="dungeons-runs-heading">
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
          <div class="mt-3 space-y-3">
            <For each={newestFirst().slice(0, limit())} keyed={false}>
              {(run) => <RunCard run={run()} now={0} />}
            </For>
          </div>
          <Show when={newestFirst().length > limit()}>
            <button
              type="button"
              onClick={() => setLimit(limit() + PAGE)}
              class="mt-3 rounded-lg border border-white/15 px-3 py-1.5 text-sm hover:bg-panel-2 focus-visible:outline-2 focus-visible:outline-gold-bright"
            >
              Show more
            </button>
          </Show>
        </Show>
      </section>
    </div>
  );
}
