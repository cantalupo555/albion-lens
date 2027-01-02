import { createMemo, createSignal, For, Show } from "solid-js";
import {
  type ChestCountDTO,
  type ChestKindDTO,
  type DungeonRunDTO,
  getRunChests,
  type RunLootDTO,
} from "../api";
import EmptyState from "../components/EmptyState";
import GameIcon from "../components/GameIcon";
import ItemCard from "../components/ItemCard";
import RunRow from "../components/RunRow";
import { DOLLARS_HINT, dollarsHere } from "../dollars";
import { dungeonLook } from "../dungeonLook";
import {
  dungeonName,
  formatAmount,
  formatDateTime,
  formatElapsedMs,
  formatInt,
  tierLabel,
} from "../format";
import { createHistory } from "../history";
import { setShownRun, shownRun, snapshot } from "../store";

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
      <p class={`mt-1 ${left() > LAST_MINUTES ? "" : "font-semibold"}`}>
        {left() > 0 ? `This map closes in ${formatElapsedMs(left())}` : "This map is closing"}
      </p>
    </Show>
  );
}

function Stat(props: { label: string; value: string; dollars?: string; note?: string }) {
  return (
    <div>
      <dt class="text-xs text-mist">{props.label}</dt>
      <dd class="font-semibold tabular-nums">{props.value}</dd>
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

/** One of the three numbers in the colored part, where all text is white. */
function MainStat(props: { label: string; value: number; dollars?: string; note?: string }) {
  return (
    <div>
      <dt>{props.label}</dt>
      <dd class="text-2xl font-bold tabular-nums">{formatInt(props.value)}</dd>
      <Show when={props.dollars}>
        <dd title={DOLLARS_HINT} class="text-xs tabular-nums">
          {props.dollars}
        </dd>
      </Show>
      <Show when={props.note}>
        <dd class="text-xs">{props.note}</dd>
      </Show>
    </div>
  );
}

/** The chests of the game are one color ahead of its other things: a common one is green. */
const CHESTS: Record<string, { icon: string; color: string }> = {
  Common: { icon: "treasure_chest_castle_standard_unlocked", color: "text-loot" },
  Uncommon: { icon: "treasure_chest_castle_uncommon_unlocked", color: "text-zone" },
  Rare: { icon: "treasure_chest_castle_rare_unlocked", color: "text-respec" },
  Legendary: { icon: "treasure_chest_castle_legendary_unlocked", color: "text-gold-bright" },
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
function ChestList(props: { entered: string; active: boolean; counts: ChestCountDTO[] }) {
  const { data, error } = createHistory(async () => ({
    chests: await getRunChests(props.entered),
    error: "",
  }));
  return (
    <div class="mt-5 space-y-5">
      <Show when={error()}>
        <p class="text-xs text-warning">{error()}</p>
      </Show>
      {/* Until the items are read, and when they are no longer stored. */}
      <Show when={!data()?.chests.length}>
        <ul class="flex flex-wrap gap-2 text-xs">
          <For each={props.counts} keyed={false}>
            {(chest) => (
              <li class={`rounded-md bg-panel px-2 py-0.5 ${CHESTS[chest().rarity]?.color ?? ""}`}>
                {formatInt(chest().count)} × {chestLabel(chest())}
              </li>
            )}
          </For>
        </ul>
      </Show>
      <For each={data()?.chests} keyed={false}>
        {(chest) => {
          const value = () => chest().items.reduce((sum, item) => sum + item.value, 0);
          return (
            <section>
              <header class="flex flex-wrap items-center gap-x-3 text-lg">
                <GameIcon
                  name={CHESTS[chest().rarity]?.icon ?? "treasure_chest_solo"}
                  class="size-9"
                />
                <h4 class={`font-semibold ${CHESTS[chest().rarity]?.color ?? ""}`}>
                  {chestLabel(chest())}
                </h4>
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
                <ul class="mt-2 grid grid-cols-[repeat(auto-fill,minmax(11.5rem,1fr))] gap-3">
                  <For
                    each={chest().items}
                    keyed={(item) => `${item.item} ${item.quality} ${item.valued}`}
                  >
                    {(item) => (
                      <ItemCard
                        item={item().item}
                        name={item().item_name}
                        amount={item().amount}
                        quality={item().quality}
                        value={item().value}
                        valued={item().valued}
                        blackMarket={item().black_market}
                      />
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
function RunDetails(props: { run: DungeonRunDTO; now: number }) {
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
  const look = () => dungeonLook(props.run);
  const value = () => props.run.silver + props.run.loot_value;
  return (
    <article class="min-w-0 text-sm">
      <div
        class="rounded-2xl px-6 py-5 text-white"
        style={{
          background: `linear-gradient(105deg, ${look().color}, color-mix(in srgb, ${look().color} 45%, var(--color-ink)))`,
        }}
      >
        <header class="flex items-center gap-4">
          <GameIcon name={look().icon} class="size-19" />
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-baseline gap-x-3">
              <h3 class="text-2xl font-bold">
                {[
                  dungeonName(props.run, active() ? "Type not known yet" : "Not identified"),
                  tierLabel(props.run),
                ]
                  .filter(Boolean)
                  .join(" ")}
              </h3>
              <span class="ml-auto text-lg font-semibold tabular-nums">
                {formatElapsedMs(ms())}
              </span>
            </div>
            <p>{`${props.run.status} · ${formatDateTime(props.run.entered_at)}`}</p>
            <Show when={details().length > 0}>
              <p>{details().join(" · ")}</p>
            </Show>
            <Show when={active() && RANDOM.includes(props.run.mode)}>
              <p class="mt-1">
                {props.run.mode === "Unknown" && "The first enemy in sight tells the type. "}
                {entranceLabel(props.run.mode, props.run.close_at, props.now)}
              </p>
            </Show>
            <Show when={active() && !RANDOM.includes(props.run.mode)}>
              <MapClosing closeAt={props.run.close_at} now={props.now} />
            </Show>
          </div>
        </header>
        <dl class="mt-4 grid grid-cols-[1fr_1fr_1.5fr] gap-5">
          <MainStat label="Fame" value={props.run.fame} note={rate(props.run.fame)} />
          <MainStat label="ReSpec" value={props.run.respec} note={rate(props.run.respec)} />
          <MainStat
            label="Total value"
            value={value()}
            dollars={dollarsHere(value())}
            note={noValue(ownLoot(props.run)) ? "without the loot" : rate(value(), true)}
          />
        </dl>
      </div>
      <dl class="mt-4 grid grid-cols-[repeat(auto-fill,minmax(9rem,1fr))] gap-x-5 gap-y-3 px-1">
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
      <Show when={props.run.chests.length > 0 && props.run.entered_at} keyed>
        {(entered) => <ChestList entered={entered} active={active()} counts={props.run.chests} />}
      </Show>
    </article>
  );
}

const PAGE = 20;

export default function Dungeons() {
  // The one that is going on comes first, and then the newest.
  const runs = createMemo(() => {
    const { active_dungeon: active, recent_runs: done } = snapshot();
    return [...(active ? [active] : []), ...[...done].reverse()];
  });
  const [limit, setLimit] = createSignal(PAGE);
  // By the time that the run began, since its place in the list changes.
  const shown = createMemo(() => runs().find((run) => run.entered_at === shownRun()) ?? runs()[0]);
  // The time goes on with each snapshot.
  const now = createMemo(() => (snapshot() ? Date.now() : 0), { equals: false });

  return (
    <div class="mx-auto w-full max-w-6xl px-6 pt-2 pb-6">
      <h2 class="text-xl font-semibold">Dungeons</h2>
      <Show
        when={shown()}
        fallback={
          <EmptyState
            title="No dungeon runs yet."
            hint="Enter a dungeon while Albion Lens is open, and the run appears here."
          />
        }
      >
        {(run) => (
          <div class="mt-4 grid items-start gap-6 lg:grid-cols-[22rem_minmax(0,1fr)]">
            <section
              aria-label="Runs"
              class="max-h-72 overflow-y-auto lg:sticky lg:top-20 lg:max-h-[calc(100vh-6rem)]"
            >
              <ul class="space-y-1">
                <For each={runs().slice(0, limit())} keyed={false}>
                  {(row) => (
                    <li>
                      <RunRow
                        run={row()}
                        selected={row().entered_at === run().entered_at}
                        onOpen={() => setShownRun(row().entered_at)}
                      />
                    </li>
                  )}
                </For>
              </ul>
              <Show when={runs().length > limit()}>
                <button
                  type="button"
                  onClick={() => setLimit(limit() + PAGE)}
                  class="mt-3 ml-3 rounded-lg border border-white/15 px-3 py-1.5 text-sm hover:bg-panel-2 focus-visible:outline-2 focus-visible:outline-gold-bright"
                >
                  Show more
                </button>
              </Show>
            </section>
            <RunDetails run={run()} now={now()} />
          </div>
        )}
      </Show>
    </div>
  );
}
