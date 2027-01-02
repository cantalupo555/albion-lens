import { createMemo, createSignal, For, Show, untrack } from "solid-js";
import { type ChestKindDTO, type DungeonRunDTO, getRunChests, type RunLootDTO } from "../api";
import EmptyState from "../components/EmptyState";
import ItemIcon from "../components/ItemIcon";
import PageHeader from "../components/PageHeader";
import { DOLLARS_HINT, dollarsHere } from "../dollars";
import {
  dungeonName,
  formatAmount,
  formatDateTime,
  formatElapsedMs,
  formatInt,
  QUALITIES,
} from "../format";
import { createHistory } from "../history";
import { shownRun, snapshot } from "../store";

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
function perHour(value: number, ms: number, silver = false): string {
  if (ms < 60_000) {
    return "";
  }
  const rate = (value * 3_600_000) / ms;
  const dollars = silver && dollarsHere(rate);
  return `${formatInt(rate)} per hour${dollars ? ` (${dollars})` : ""}`;
}

const ownLoot = (run: DungeonRunDTO): RunLootDTO => ({
  items: run.loot,
  value: run.loot_value,
  unvalued: run.loot_unvalued,
});

const noValue = (loot: RunLootDTO) => loot.items > 0 && loot.unvalued === loot.items;

function LootStat(props: {
  label: string;
  loot: RunLootDTO;
  dollars?: boolean;
  blackMarketGain?: number;
}) {
  const note = () =>
    [
      plural(props.loot.items, "item", "items"),
      props.loot.unvalued > 0 &&
        !noValue(props.loot) &&
        `${formatInt(props.loot.unvalued)} without a value`,
      props.blackMarketGain && `+${formatInt(props.blackMarketGain)} on the Black Market`,
    ]
      .filter(Boolean)
      .join(", ");
  return (
    <Stat
      label={props.label}
      value={noValue(props.loot) ? "Unknown" : formatInt(props.loot.value)}
      dollars={props.dollars ? dollarsHere(props.loot.value) : undefined}
      note={note()}
    />
  );
}

// Only these have an entrance that is known to close, or to stay open.
const RANDOM = ["Unknown", "Solo", "Group", "Avalon"];

function entranceLabel(mode: string, closeAt: string, now: number): string {
  if (closeAt.startsWith("0001-01-01")) {
    // For the others, the app was opened inside and did not see when the player came in.
    return mode === "Avalon" ? "The entrance stays open" : "";
  }
  const left = Date.parse(closeAt) - now;
  return left > 0 ? `Entrance closes in ${formatElapsedMs(left)}` : "Entrance closed";
}

const LAST_MINUTES = 120_000;

/** The time that a map which closes with the players in it has left. */
function MapClosing(props: { closeAt: string; now: number }) {
  const left = () => Date.parse(props.closeAt) - props.now;
  return (
    <Show when={!props.closeAt.startsWith("0001-01-01")}>
      <p class={`mt-1 text-xs ${left() > LAST_MINUTES ? "text-mist" : "text-warning"}`}>
        {left() > 0 ? `This map closes in ${formatElapsedMs(left())}` : "This map is closing"}
      </p>
    </Show>
  );
}

function Stat(props: {
  label: string;
  value: string;
  dollars?: string;
  note?: string;
  main?: boolean;
}) {
  return (
    <div>
      <dt class="text-xs text-mist">{props.label}</dt>
      <dd class={`font-semibold tabular-nums ${props.main ? "text-xl text-gold-bright" : ""}`}>
        {props.value}
      </dd>
      <Show when={props.dollars}>
        <dd title={DOLLARS_HINT} class="text-xs tabular-nums text-gold-bright">
          {props.dollars}
        </dd>
      </Show>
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

// As the game colors them.
const RARITIES: Record<string, string> = {
  Common: "text-fg",
  Uncommon: "text-loot",
  Rare: "text-zone",
  Epic: "text-respec",
  Legendary: "text-gold-bright",
};

/** The name has the rarity for most chests, but not for all. */
function chestLabel(chest: ChestKindDTO): string {
  const more = [
    !chest.name.includes(chest.rarity) && chest.rarity.toLowerCase(),
    chest.boss && "boss",
  ].filter(Boolean);
  return more.length > 0 ? `${chest.name} (${more.join(", ")})` : chest.name;
}

/** What the player took from each chest of a run. */
function ChestList(props: { entered: string; active: boolean }) {
  const { data, error } = createHistory(async () => ({
    chests: await getRunChests(props.entered),
    error: "",
  }));
  return (
    <div class="mt-3 space-y-3">
      <Show when={error()}>
        <p class="text-xs text-warning">{error()}</p>
      </Show>
      <For each={data()?.chests} keyed={false}>
        {(chest) => {
          const value = () => chest().items.reduce((sum, item) => sum + item.value, 0);
          return (
            <section class="rounded-lg bg-panel-2 p-3">
              <header class="flex flex-wrap items-baseline gap-x-3">
                <h5 class={`font-semibold ${RARITIES[chest().rarity] ?? ""}`}>
                  {chestLabel(chest())}
                </h5>
                <span class="ml-auto font-semibold tabular-nums">
                  {chest().items.some((item) => item.valued) ? `${formatInt(value())} silver` : ""}
                  <Show when={dollarsHere(value())}>
                    {(dollars) => (
                      <span title={DOLLARS_HINT} class="ml-2 text-xs font-normal text-gold-bright">
                        {dollars()}
                      </span>
                    )}
                  </Show>
                </span>
              </header>
              <Show
                when={chest().items.length > 0}
                fallback={
                  <p class="mt-1 text-xs text-mist">
                    {props.active ? "Nothing taken yet." : "You took nothing from it."}
                  </p>
                }
              >
                <ul class="mt-2 grid grid-cols-[repeat(auto-fill,minmax(15rem,1fr))] gap-x-4 gap-y-1">
                  <For
                    each={chest().items}
                    keyed={(item) => `${item.item} ${item.quality} ${item.valued}`}
                  >
                    {(item) => (
                      <li class="flex items-center gap-2">
                        <ItemIcon name={item().item} />
                        <span class="min-w-0">
                          <span class="block truncate">
                            {formatInt(item().amount)} × {item().item_name}
                          </span>
                          <span class="block text-xs text-mist">
                            {[
                              QUALITIES[item().quality - 1],
                              item().valued ? `${formatInt(item().value)} silver` : "Unknown value",
                            ]
                              .filter(Boolean)
                              .join(" · ")}
                          </span>
                          <Show when={item().black_market > 0}>
                            <span
                              class={`block text-xs ${item().valued && item().black_market > item().value ? "text-gold-bright" : "text-mist"}`}
                            >
                              Black Market: {formatInt(item().black_market)} silver
                            </span>
                          </Show>
                        </span>
                      </li>
                    )}
                  </For>
                </ul>
              </Show>
            </section>
          );
        }}
      </For>
    </div>
  );
}

/** One run. What it did not give, such as faction points without a faction, is left out. */
function RunCard(props: { run: DungeonRunDTO; now: number; open: boolean; onToggle: () => void }) {
  const active = () => props.run.status === "Active";
  const ms = () => durationMs(props.run, props.now);
  // The end of an incomplete run was not seen, so its time says little.
  const rate = (value: number, silver?: boolean) =>
    props.run.status === "Incomplete" ? "" : perHour(value, ms(), silver);
  const details = () =>
    [
      props.run.dungeon && "Static Dungeon",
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
        <Show when={props.run.tier >= 0 || RANDOM.includes(props.run.mode)}>
          <span class="rounded-md bg-panel-2 px-2 py-0.5 font-semibold text-gold-bright">
            {tierLabel(props.run)}
          </span>
        </Show>
        <h4 class={`text-base font-semibold ${RARITIES[props.run.rarity] ?? ""}`}>
          {dungeonName(props.run, active() ? "Type not known yet" : "Not identified")}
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
      <Show when={active() && RANDOM.includes(props.run.mode)}>
        <p class="mt-1 text-xs text-mist">
          {props.run.mode === "Unknown" && "The first enemy in sight tells the type. "}
          {entranceLabel(props.run.mode, props.run.close_at, props.now)}
        </p>
      </Show>
      <Show when={active() && !RANDOM.includes(props.run.mode)}>
        <MapClosing closeAt={props.run.close_at} now={props.now} />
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
          dollars={dollarsHere(props.run.silver + props.run.loot_value)}
          note={
            noValue(ownLoot(props.run))
              ? "without the loot"
              : rate(props.run.silver + props.run.loot_value, true)
          }
        />
        <Stat label="Silver" value={formatInt(props.run.silver)} />
        <LootStat
          label="Loot value"
          loot={ownLoot(props.run)}
          blackMarketGain={props.run.black_market_gain}
        />
        <Show when={props.run.party > 1 && props.run.party_loot}>
          {(loot) => <LootStat dollars label="Party loot" loot={loot()} />}
        </Show>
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
      <Show when={props.run.chests.length > 0}>
        <div class="mt-3 flex flex-wrap items-center gap-2 border-t border-white/10 pt-3 text-xs">
          <span class="text-mist">Opened chests</span>
          <ul class="flex flex-wrap gap-2">
            <For each={props.run.chests} keyed={false}>
              {(chest) => (
                <li class={`rounded-md bg-panel-2 px-2 py-0.5 ${RARITIES[chest().rarity] ?? ""}`}>
                  {formatInt(chest().count)} × {chestLabel(chest())}
                </li>
              )}
            </For>
          </ul>
          <button
            type="button"
            aria-expanded={props.open ? "true" : "false"}
            onClick={() => props.onToggle()}
            class="ml-auto rounded-lg border border-white/15 px-2 py-1 hover:bg-panel-2 focus-visible:outline-2 focus-visible:outline-gold-bright"
          >
            {props.open ? "Hide items" : "Show items"}
          </button>
        </div>
        <Show when={props.open}>
          <ChestList entered={props.run.entered_at} active={active()} />
        </Show>
      </Show>
    </article>
  );
}

const PAGE = 20;

export default function Dungeons() {
  const newestFirst = createMemo(() => [...snapshot().recent_runs].reverse());
  const [limit, setLimit] = createSignal(PAGE);
  // By the time that the run began, since its place in the list changes.
  // A click on the overview can have chosen one already.
  const [opened, setOpened] = createSignal(untrack(shownRun));
  const toggle = (run: DungeonRunDTO) =>
    setOpened(opened() === run.entered_at ? "" : run.entered_at);
  // The time goes on with each snapshot.
  const now = createMemo(() => (snapshot() ? Date.now() : 0), { equals: false });

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <section aria-labelledby="dungeons-active-heading">
        <PageHeader title="Dungeons" id="dungeons-active-heading" />
        <Show
          when={snapshot().active_dungeon}
          fallback={<p class="text-sm text-mist">No active dungeon run.</p>}
        >
          {(run) => (
            <RunCard
              run={run()}
              now={now()}
              open={opened() === run().entered_at}
              onToggle={() => toggle(run())}
            />
          )}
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
              {(run) => (
                <RunCard
                  run={run()}
                  now={0}
                  open={opened() === run().entered_at}
                  onToggle={() => toggle(run())}
                />
              )}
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
