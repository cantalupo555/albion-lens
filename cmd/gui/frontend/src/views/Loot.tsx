import { createMemo, createSignal, For, Show } from "solid-js";
import {
  exportOthersLoot,
  getLoot,
  type LootListDTO,
  type LootPeriods,
  type LootRecordDTO,
  type LootTakerDTO,
  type LootTotalsDTO,
} from "../api";
import { createChoice } from "../choice";
import CharacterSelect, { characterKey } from "../components/CharacterSelect";
import EmptyState from "../components/EmptyState";
import ItemIcon from "../components/ItemIcon";
import PageHeader from "../components/PageHeader";
import SummaryCard from "../components/SummaryCard";
import Tabs from "../components/Tabs";
import Toggle from "../components/Toggle";
import { dollarsOn } from "../dollars";
import { formatDateTime, formatElapsedMs, formatInt, QUALITIES } from "../format";
import { createHistory } from "../history";

const PERIODS: { id: keyof LootPeriods; label: string }[] = [
  { id: "session", label: "Last session" },
  { id: "today", label: "Today" },
  { id: "week", label: "7 days" },
  { id: "month", label: "30 days" },
  { id: "all", label: "All" },
];

const noValue = (t: LootTotalsDTO | LootTakerDTO) => t.unvalued === t.amount;

/** A rate of less than a minute would only tell how good the first chest was. */
function valuePerHour(t: LootTotalsDTO): number | null {
  if (t.active_ms < 60_000 || noValue(t)) {
    return null;
  }
  return (t.value * 3_600_000) / t.active_ms;
}

const sellsBetter = (r: LootRecordDTO) => r.valued && r.black_market > r.value;

const recordKey = (r: LootRecordDTO) =>
  [r.first, r.by, r.item, r.quality, r.from, r.map].join("\n");

const TIERS = [1, 2, 3, 4, 5, 6, 7, 8];

const fold = (text: string) => text.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();

// The texts of the columns, which are also what the search looks at.
const qualityOf = (r: LootRecordDTO) => QUALITIES[r.quality - 1] ?? "–";
const sourceOf = (r: LootRecordDTO, me: string) =>
  r.from === me ? "You" : r.from_name || "Unknown";
const mapOf = (r: LootRecordDTO) => r.map_name || "Unknown";

/** The guild after the tag of its alliance, as the game shows them. */
const guildText = (guild: string, alliance: string) =>
  alliance ? `[${alliance}] ${guild}`.trim() : guild;

const PARTY = "Party";

/** Who took something. Without a name, it was someone of the party. */
function Taker(props: { name: string }) {
  return (
    <Show when={props.name} fallback={<span class="italic text-mist">{PARTY}</span>}>
      {props.name}
    </Show>
  );
}

/** Every word must be in one of the columns with text. */
function matches(
  r: LootRecordDTO,
  me: string,
  others: boolean | undefined,
  words: string[],
  tier: string,
) {
  const who = others ? [r.by || PARTY, guildText(r.by_guild, r.by_alliance)] : [qualityOf(r)];
  const text = fold([...who, r.item_name, sourceOf(r, me), mapOf(r)].join("\n"));
  return (!tier || r.item.startsWith(`T${tier}_`)) && words.every((word) => text.includes(word));
}

/** The records of a period, of the character `me` or of the others that they saw. */
function LootTable(props: {
  records: LootRecordDTO[];
  total: number;
  me: string;
  others?: boolean;
}) {
  const [search, setSearch] = createSignal("");
  const [tier, setTier] = createSignal("");
  const words = createMemo(() => fold(search()).split(/\s+/).filter(Boolean));
  const filtering = () => words().length > 0 || tier() !== "";
  const shown = createMemo(() =>
    props.records.filter((r) => matches(r, props.me, props.others, words(), tier())),
  );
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
        {props.others ? "What others took" : "What you took"}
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
          placeholder={props.others ? "Player, guild, item, source or map" : "Item, source or map"}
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
              <Show when={props.others}>
                <th scope="col">Looted by</th>
                <th scope="col">Guild</th>
              </Show>
              <th scope="col">Item</th>
              <Show when={!props.others}>
                <th scope="col">Quality</th>
              </Show>
              <th scope="col" class="num">
                Amount
              </th>
              <th scope="col" class="num">
                Est. value
              </th>
              <Show when={!props.others}>
                <th scope="col" class="num">
                  Black Market
                </th>
              </Show>
              <th scope="col">From</th>
              <th scope="col">Map</th>
              <th scope="col">When</th>
            </tr>
          </thead>
          <tbody>
            <For each={shown()} keyed={recordKey}>
              {(r) => (
                <tr>
                  <Show when={props.others}>
                    <td>
                      <Taker name={r().by} />
                    </td>
                    <td>{guildText(r().by_guild, r().by_alliance) || "–"}</td>
                  </Show>
                  <td>
                    <span class="flex items-center gap-2">
                      <ItemIcon name={r().item.startsWith("#") ? "" : r().item} />
                      {r().item_name}
                    </span>
                  </td>
                  <Show when={!props.others}>
                    <td>{qualityOf(r())}</td>
                  </Show>
                  <td class="num">{formatInt(r().amount)}</td>
                  <td class="num">{r().valued ? formatInt(r().value) : "–"}</td>
                  <Show when={!props.others}>
                    <td class={`num ${sellsBetter(r()) ? "font-medium text-gold-bright" : ""}`}>
                      {r().black_market ? formatInt(r().black_market) : "–"}
                    </td>
                  </Show>
                  <td class={r().from === props.me ? "font-medium text-gold-bright" : ""}>
                    {sourceOf(r(), props.me)}
                  </td>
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

function TakerTable(props: { takers: LootTakerDTO[] }) {
  return (
    <section aria-labelledby="loot-takers" class="mt-4">
      <h3 id="loot-takers" class="section-title">
        By player
      </h3>
      {/* biome-ignore lint/a11y/noNoninteractiveTabindex: scrollable region must be focusable for keyboard scrolling */}
      <section tabindex="0" aria-labelledby="loot-takers" class="scroll-list max-h-[30vh]">
        <table class="data-table">
          <thead>
            <tr>
              <th scope="col">Player</th>
              <th scope="col">Guild</th>
              <th scope="col" class="num">
                Items
              </th>
              <th scope="col" class="num">
                Est. value
              </th>
              <th scope="col">Last</th>
            </tr>
          </thead>
          <tbody>
            <For each={props.takers} keyed={(t) => t.name}>
              {(t) => (
                <tr>
                  <td>
                    <Taker name={t().name} />
                  </td>
                  <td>{guildText(t().guild, t().alliance) || "–"}</td>
                  <td class="num">{formatInt(t().amount)}</td>
                  <td class="num">
                    {noValue(t()) ? "–" : formatInt(t().value)}
                    <Show when={!noValue(t()) && t().unvalued > 0}>
                      <span class="block text-xs text-mist">
                        without {formatInt(t().unvalued)} of unknown value
                      </span>
                    </Show>
                  </td>
                  <td class="whitespace-nowrap">{formatDateTime(t().last)}</td>
                </tr>
              )}
            </For>
          </tbody>
        </table>
      </section>
    </section>
  );
}

// The dialog stays open while the user looks at other views, so its state and result
// outlive this one.
let exporting = false;
const [exportingShown, setExportingShown] = createSignal(false);
const [exported, setExported] = createSignal<{ of: string; path?: string; error?: string }>();

/** Saves what others took in the period to a file. */
function ExportButton(props: { name: string; server: string; period: keyof LootPeriods }) {
  // The result belongs to what was exported, not to what is chosen now.
  const chosen = () => JSON.stringify([props.server, props.name, props.period]);
  const result = () => (exported()?.of === chosen() ? exported() : undefined);
  const onClick = async () => {
    if (exporting) {
      return;
    }
    exporting = true;
    setExportingShown(true);
    setExported(undefined);
    const of = chosen();
    try {
      const path = await exportOthersLoot(props.name, props.server, props.period);
      setExported({ of, path });
    } catch (err: unknown) {
      setExported({ of, error: err instanceof Error ? err.message : String(err) });
    } finally {
      exporting = false;
      setExportingShown(false);
    }
  };
  return (
    <div class="mt-4 flex flex-wrap items-center gap-3">
      <button
        type="button"
        onClick={onClick}
        aria-disabled={exportingShown() ? "true" : undefined}
        aria-busy={exportingShown() ? "true" : undefined}
        aria-describedby="loot-export-help"
        class="rounded-full border border-gold px-3 py-1 text-xs text-gold-bright focus-visible:outline-2 focus-visible:outline-gold-bright"
      >
        Export to file…
      </button>
      <p id="loot-export-help" class="text-xs text-mist">
        All of this period, in the format of AO Loot Logger. The search does not change it.
      </p>
      <p
        id="loot-export-result"
        role="status"
        class="w-full break-all text-xs text-fg empty:hidden"
      >
        {result()?.path && `Saved to ${result()?.path}`}
      </p>
      <Show when={result()?.error}>
        <p
          id="loot-export-error"
          role="alert"
          class="w-full rounded-xl border border-red-400/40 bg-panel-2 p-4 text-sm text-red-200"
        >
          {result()?.error}
        </p>
      </Show>
    </div>
  );
}

function OwnCards(props: { totals: LootTotalsDTO; server: string }) {
  const value = () => (noValue(props.totals) ? null : props.totals.value);
  const rate = () => valuePerHour(props.totals);
  const silver = (n: number | null) => (n === null ? "–" : formatInt(n));
  const dollars = (n: number | null) => (n === null ? undefined : dollarsOn(props.server, n));
  const best = () => {
    const item = props.totals.best;
    if (!item) {
      return "No known value";
    }
    const inDollars = dollars(item.value);
    return `${formatInt(item.value)} silver each${inDollars ? ` (${inDollars})` : ""}`;
  };
  return (
    <div class="mt-4 grid grid-cols-2 gap-4 lg:grid-cols-4">
      <SummaryCard
        label="Estimated value"
        value={silver(value())}
        dollars={dollars(value())}
        note={
          props.totals.unvalued
            ? `Without ${formatInt(props.totals.unvalued)} of unknown value`
            : "Silver"
        }
      />
      <SummaryCard
        label="Value per hour"
        value={silver(rate())}
        dollars={dollars(rate())}
        note={`Silver, in ${formatElapsedMs(props.totals.active_ms)} without long pauses`}
      />
      <SummaryCard
        label="Most valuable item"
        value={props.totals.best?.name ?? "–"}
        note={best()}
      />
      <SummaryCard
        label="Items"
        value={formatInt(props.totals.amount)}
        note="From mobs, chests and players"
      />
    </div>
  );
}

function blackMarketText(t: LootTotalsDTO) {
  const items = `${formatInt(t.black_market_items)} ${t.black_market_items === 1 ? "item is" : "items are"}`;
  return `${items} worth about ${formatInt(t.black_market_gain)} silver more on the Black Market, before taxes.`;
}

type Whose = "mine" | "others";

const TABS: { id: Whose; label: string }[] = [
  { id: "mine", label: "My loot" },
  { id: "others", label: "Others' loot" },
];

/** One tab: the chosen period of the character's loot, or of what others took. */
function LootPanel(props: {
  list: LootListDTO;
  name: string;
  server: string;
  period: keyof LootPeriods;
  others?: boolean;
}) {
  const now = () => props.list.periods[props.period];
  const empty = () =>
    props.others
      ? {
          title: "No loot of others yet.",
          hint: "What people near you take shows up here, with who took it.",
        }
      : {
          title: "No loot yet.",
          hint: "Take something from a mob or a chest with Albion Lens open.",
        };
  return (
    <Show
      when={now().records > 0}
      fallback={
        <Show
          when={props.list.periods.all.records > 0}
          fallback={<EmptyState title={empty().title} hint={empty().hint} />}
        >
          <EmptyState
            title="No loot in this period."
            hint={`${props.others ? `The loot of others seen by ${props.name} is kept` : `${props.name} has a history`} since ${formatDateTime(props.list.since)}.`}
          />
        </Show>
      }
    >
      <Show
        when={props.others}
        fallback={
          <>
            <OwnCards totals={now()} server={props.server} />
            <Show when={now().black_market_gain > 0}>
              <p class="mt-4 text-sm">{blackMarketText(now())}</p>
            </Show>
          </>
        }
      >
        <p class="mt-4 text-xs text-mist">
          The game tells only what people near you take, so this may not be all of it. From a chest
          shared by your party, it shows what is taken after you open it. “Party” means that it was
          not possible to tell which member took the item. The value is missing when the game did
          not tell it, as for equipment taken from a bag or a body.
        </p>
        <ExportButton name={props.name} server={props.server} period={props.period} />
        <TakerTable takers={now().takers} />
      </Show>
      <LootTable
        records={props.list.records.slice(0, now().records)}
        total={now().records}
        me={props.name}
        others={props.others}
      />
    </Show>
  );
}

export default function Loot() {
  const { data, error } = createHistory(getLoot);
  const [picked, setPicked] = createSignal("");
  const [period, setPeriod] = createChoice("loot-period", PERIODS, "today");
  const [whose, setWhose] = createChoice("loot-tab", TABS, "mine");

  const characters = () => data()?.characters ?? [];
  // Without a pick, the first one: who is playing, or who took something last.
  const character = createMemo(
    () => characters().find((c) => characterKey(c) === picked()) ?? characters()[0],
  );

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <PageHeader
        title="Loot"
        description="What you and the people near you took from bags and chests with Albion Lens open. The values are the game's estimates at the time, or the closest one known for the same item, not what a sale gives. Only equipment has one for the Black Market."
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
              hint="Take something from a mob or a chest with Albion Lens open."
            />
          </Show>
        }
      >
        {(c) => (
          <>
            <Tabs id="loot" label="Whose loot" tabs={TABS} selected={whose()} onPick={setWhose} />
            <div role="tabpanel" id="loot-panel" aria-labelledby={`loot-${whose()}`}>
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
                when={whose() === "others"}
                fallback={
                  <LootPanel list={c()} name={c().name} server={c().server} period={period()} />
                }
              >
                <LootPanel
                  list={c().others}
                  name={c().name}
                  server={c().server}
                  period={period()}
                  others
                />
              </Show>
            </div>
          </>
        )}
      </Show>
    </div>
  );
}
