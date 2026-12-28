import { createMemo, createSignal, For, Show } from "solid-js";
import { getLoot, type LootPeriods, type LootRecordDTO, type LootTotalsDTO } from "../api";
import CharacterSelect, { characterKey } from "../components/CharacterSelect";
import EmptyState from "../components/EmptyState";
import ItemIcon from "../components/ItemIcon";
import PageHeader from "../components/PageHeader";
import SummaryCard from "../components/SummaryCard";
import Toggle from "../components/Toggle";
import { formatDateTime, formatElapsedMs, formatInt } from "../format";
import { createHistory } from "../history";

const PERIODS: { id: keyof LootPeriods; label: string }[] = [
  { id: "session", label: "Last session" },
  { id: "today", label: "Today" },
  { id: "week", label: "7 days" },
  { id: "month", label: "30 days" },
  { id: "all", label: "All" },
];

// The names that the game gives them, from 1 on.
const QUALITIES = ["Normal", "Good", "Outstanding", "Excellent", "Masterpiece"];

const noValue = (t: LootTotalsDTO) => t.unvalued === t.amount;

/** A rate of less than a minute would only tell how good the first chest was. */
function valuePerHour(t: LootTotalsDTO) {
  if (t.active_ms < 60_000 || noValue(t)) {
    return "–";
  }
  return formatInt((t.value * 3_600_000) / t.active_ms);
}

const recordKey = (r: LootRecordDTO) => [r.first, r.item, r.quality, r.from, r.map].join("\n");

const TIERS = [1, 2, 3, 4, 5, 6, 7, 8];

const fold = (text: string) => text.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();

// The texts of the columns, which are also what the search looks at.
const qualityOf = (r: LootRecordDTO) => QUALITIES[r.quality - 1] ?? "–";
const sourceOf = (r: LootRecordDTO) => r.from_name || "Unknown";
const mapOf = (r: LootRecordDTO) => r.map_name || "Unknown";

/** Every word must be in the item, its quality, the source or the map. */
function matches(r: LootRecordDTO, words: string[], tier: string) {
  const text = fold([r.item_name, qualityOf(r), sourceOf(r), mapOf(r)].join("\n"));
  return (!tier || r.item.startsWith(`T${tier}_`)) && words.every((word) => text.includes(word));
}

function LootTable(props: { records: LootRecordDTO[]; total: number }) {
  const [search, setSearch] = createSignal("");
  const [tier, setTier] = createSignal("");
  const words = createMemo(() => fold(search()).split(/\s+/).filter(Boolean));
  const filtering = () => words().length > 0 || tier() !== "";
  const shown = createMemo(() => props.records.filter((r) => matches(r, words(), tier())));
  const found = () => {
    let amount = 0;
    let value = 0;
    let unvalued = 0;
    for (const r of shown()) {
      amount += r.amount;
      value += r.value;
      unvalued += r.valued ? 0 : r.amount;
    }
    if (amount === 0) {
      return "Nothing found";
    }
    const items = `Found ${formatInt(amount)} ${amount === 1 ? "item" : "items"}`;
    if (unvalued === amount) {
      return `${items}, unknown value`;
    }
    const rest = unvalued ? `, without ${formatInt(unvalued)} of unknown value` : "";
    return `${items}, ${formatInt(value)} silver${rest}`;
  };
  return (
    <section aria-labelledby="loot-items" class="mt-6">
      <h3 id="loot-items" class="section-title">
        What you took
      </h3>
      <Show when={props.records.length < props.total}>
        <p class="mt-1 text-xs text-mist">
          The last {formatInt(props.records.length)} of {formatInt(props.total)}. The totals above
          have all of them.
        </p>
      </Show>
      <div class="mt-3 flex flex-wrap items-center gap-3 text-xs text-mist">
        <input
          type="search"
          aria-label="Search the loot"
          placeholder="Item, source or map"
          class="w-64 rounded-lg border border-white/15 bg-panel-2 px-2 py-1 text-sm text-fg focus-visible:outline-2 focus-visible:outline-gold-bright"
          onInput={(e) => setSearch(e.currentTarget.value)}
        />
        <label class="flex items-center gap-2">
          Tier
          <select
            class="rounded-lg border border-white/15 bg-panel-2 px-2 py-1 text-sm text-fg focus-visible:outline-2 focus-visible:outline-gold-bright"
            onChange={(e) => setTier(e.currentTarget.value)}
          >
            <option value="">All</option>
            <For each={TIERS}>{(t) => <option value={String(t)}>T{t}</option>}</For>
          </select>
        </label>
        <p role="status">
          <Show when={filtering()}>{found()}</Show>
        </p>
      </div>
      {/* biome-ignore lint/a11y/noNoninteractiveTabindex: scrollable region must be focusable for keyboard scrolling */}
      <section tabindex="0" aria-labelledby="loot-items" class="scroll-list max-h-[60vh]">
        <table class="data-table">
          <thead>
            <tr>
              <th scope="col">Item</th>
              <th scope="col">Quality</th>
              <th scope="col" class="num">
                Amount
              </th>
              <th scope="col" class="num">
                Est. value
              </th>
              <th scope="col">From</th>
              <th scope="col">Map</th>
              <th scope="col">When</th>
            </tr>
          </thead>
          <tbody>
            <For each={shown()} keyed={recordKey}>
              {(r) => (
                <tr>
                  <td>
                    <span class="flex items-center gap-2">
                      <ItemIcon name={r().item.startsWith("#") ? "" : r().item} />
                      {r().item_name}
                    </span>
                  </td>
                  <td>{qualityOf(r())}</td>
                  <td class="num">{formatInt(r().amount)}</td>
                  <td class="num">{r().valued ? formatInt(r().value) : "–"}</td>
                  <td>{sourceOf(r())}</td>
                  <td>{mapOf(r())}</td>
                  <td class="whitespace-nowrap">{formatDateTime(r().last)}</td>
                </tr>
              )}
            </For>
          </tbody>
        </table>
      </section>
    </section>
  );
}

export default function Loot() {
  const { data, error } = createHistory(getLoot);
  const [picked, setPicked] = createSignal("");
  const [period, setPeriod] = createSignal<keyof LootPeriods>("today");

  const characters = () => data()?.characters ?? [];
  // Without a pick, the first one: who is playing, or who took something last.
  const character = createMemo(
    () => characters().find((c) => characterKey(c) === picked()) ?? characters()[0],
  );

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <PageHeader
        title="Loot"
        description="What you took from bags and chests with Albion Lens open. The value is the game's estimate at the time, not what a sale gives."
      >
        <CharacterSelect characters={characters()} selected={character()} onPick={setPicked} />
      </PageHeader>
      <Show when={error()}>
        <p
          role="alert"
          class="mb-4 rounded-xl border border-red-400/40 bg-panel-2 p-4 text-sm text-red-200"
        >
          {error()}
        </p>
      </Show>
      <Show
        when={character()}
        fallback={
          <Show when={data()}>
            <EmptyState
              title="No loot yet."
              hint="Take something from a mob or a chest with Albion Lens open. If it does not show up, change maps once."
            />
          </Show>
        }
      >
        {(c) => {
          const now = () => c().periods[period()];
          return (
            <>
              <fieldset class="flex flex-wrap gap-2">
                <legend class="sr-only">Period</legend>
                <For each={PERIODS}>
                  {(p) => (
                    <Toggle
                      on={period() === p.id}
                      label={p.label}
                      onClick={() => setPeriod(p.id)}
                    />
                  )}
                </For>
              </fieldset>
              <Show
                when={now().records > 0}
                fallback={
                  <EmptyState
                    title="No loot in this period."
                    hint={`${c().name} has a history since ${formatDateTime(c().since)}.`}
                  />
                }
              >
                <div class="mt-4 grid grid-cols-2 gap-4 lg:grid-cols-4">
                  <SummaryCard
                    label="Estimated value"
                    value={noValue(now()) ? "–" : formatInt(now().value)}
                    note={
                      now().unvalued
                        ? `Without ${formatInt(now().unvalued)} of unknown value`
                        : "Silver"
                    }
                  />
                  <SummaryCard
                    label="Value per hour"
                    value={valuePerHour(now())}
                    note={`Silver, in ${formatElapsedMs(now().active_ms)} without long pauses`}
                  />
                  <SummaryCard
                    label="Most valuable item"
                    value={now().best?.name ?? "–"}
                    note={
                      now().best
                        ? `${formatInt(now().best?.value ?? 0)} silver each`
                        : "No known value"
                    }
                  />
                  <SummaryCard
                    label="Items"
                    value={formatInt(now().amount)}
                    note="From mobs, chests and players"
                  />
                </div>
                <LootTable records={c().records.slice(0, now().records)} total={now().records} />
              </Show>
            </>
          );
        }}
      </Show>
    </div>
  );
}
