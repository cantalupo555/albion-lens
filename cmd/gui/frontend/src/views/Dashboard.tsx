import { createMemo, createSignal, For, Show } from "solid-js";
import { getLoot, type StatValues } from "../api";
import DollarsCard from "../components/DollarsCard";
import EmptyState from "../components/EmptyState";
import GameIcon from "../components/GameIcon";
import ItemCard from "../components/ItemCard";
import RunRow from "../components/RunRow";
import WeekChart from "../components/WeekChart";
import { DOLLARS_HINT, dollarsOn, dollarsShown } from "../dollars";
import { formatDateTime, formatElapsedMs, formatInt } from "../format";
import { createHistory } from "../history";
import { byDay, perHour, sessionMs } from "../playSession";
import { formatDay } from "../progress";
import { setActiveView, setShownRun, snapshot } from "../store";

interface Stat {
  label: string;
  key: keyof StatValues;
}

const MAIN = [
  {
    label: "Fame",
    key: "fame",
    icon: "HEADLINE_FAME_PVE",
    block: "bg-fame-block",
    bar: "bg-fame-bar",
  },
  {
    label: "ReSpec",
    key: "respec",
    icon: "HEADLINE_FAMEPOINTS",
    block: "bg-respec-block",
    bar: "bg-respec-bar",
  },
  {
    label: "Silver",
    key: "silver",
    icon: "icon_silver",
    block: "bg-silver-block",
    bar: "bg-silver-bar",
  },
] as const;

const OTHERS: Stat[] = [
  { label: "Kills", key: "kills" },
  { label: "Deaths", key: "deaths" },
  { label: "Loot", key: "loot" },
  { label: "Silver spent on ReSpec", key: "respec_silver" },
];

const DAYS = 7;
const RUNS = 4;
const ITEMS = 5;

export default function Dashboard() {
  const [charted, setCharted] = createSignal<(typeof MAIN)[number]>(MAIN[0]);
  const recentRuns = createMemo(() => {
    const { active_dungeon: active, recent_runs: done } = snapshot();
    return [...(active ? [active] : []), ...done.slice(-RUNS).reverse()].slice(0, RUNS);
  });
  // The same session as the first one of the Sessions page, so that a number
  // and its hourly rate are about the same time.
  const session = createMemo(
    () => snapshot().play_sessions.find((s) => s.active) ?? snapshot().play_sessions[0],
  );
  const days = createMemo(() => byDay(snapshot().play_sessions, charted().key, DAYS, new Date()));
  const { data: loot, error: lootError } = createHistory(getLoot);
  const latest = createMemo(
    () =>
      loot()
        ?.characters.find((c) => c.current)
        ?.records.slice(0, ITEMS) ?? [],
  );

  const dollars = createMemo(() => {
    const { balance, dollars: prices } = snapshot();
    return dollarsShown() && balance && prices ? { silver: balance.silver, prices } : null;
  });

  // The total is what Albion Lens saw, not what the character has.
  const since = (key: keyof StatValues) => {
    const day = snapshot().totals_since;
    const year = day.slice(0, 4);
    const thisYear = year === String(new Date().getFullYear());
    const from = day ? `Since ${formatDay(day)}${thisYear ? "" : `, ${year}`}` : "Total";
    return `${from}: ${formatInt(snapshot().totals[key])}`;
  };

  return (
    <div class="mx-auto w-full max-w-6xl px-6 pt-2 pb-6">
      <section aria-labelledby="session-heading">
        <div class="flex flex-wrap items-baseline gap-x-3">
          <h2 id="session-heading" class="text-lg font-semibold">
            {session() && !session()?.active ? "Last session" : "This session"}
          </h2>
          <Show when={session()}>
            {(s) => (
              <p class="text-xs text-mist">
                {`${s().server} · ${formatDateTime(s().started_at)} · ${formatElapsedMs(sessionMs(s()))}`}
              </p>
            )}
          </Show>
        </div>
        <div class="mt-3 grid gap-4 md:grid-cols-3">
          <For each={MAIN}>
            {(stat) => {
              const amount = () => session()?.[stat.key] ?? 0;
              const worth = () =>
                stat.key === "silver" ? dollarsOn(session()?.server ?? "", amount()) : undefined;
              return (
                <button
                  type="button"
                  aria-pressed={charted() === stat ? "true" : "false"}
                  title={since(stat.key)}
                  onClick={() => setCharted(stat)}
                  class={`relative flex flex-col rounded-2xl px-5 py-4 text-left text-sm text-white focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-gold-bright ${stat.block} ${
                    charted() === stat ? "ring-2 ring-white ring-offset-3 ring-offset-ink" : ""
                  }`}
                >
                  <GameIcon name={stat.icon} class="absolute top-4 right-4 size-13" />
                  <span class="block">{stat.label}</span>
                  <span class="block text-4xl leading-tight font-bold tracking-tight">
                    {formatInt(amount())}
                  </span>
                  <span class="block">{`${perHour(amount(), session())} per hour`}</span>
                  <Show when={worth()}>
                    <span class="block" title={DOLLARS_HINT}>
                      {worth()}
                    </span>
                  </Show>
                </button>
              );
            }}
          </For>
        </div>
        <dl class="mt-4 flex flex-wrap gap-x-8 gap-y-1 text-sm">
          <For each={OTHERS}>
            {(stat) => (
              <div class="flex gap-2" title={since(stat.key)}>
                <dt class="text-mist">{stat.label}</dt>
                <dd class="font-semibold">{formatInt(session()?.[stat.key] ?? 0)}</dd>
              </div>
            )}
          </For>
        </dl>
      </section>

      <div class="mt-5 grid gap-7 lg:grid-cols-[1.25fr_1fr]">
        <section aria-labelledby="week-heading">
          <h3
            id="week-heading"
            class="section-title"
            title="Each session counts on the day it began"
          >
            {`${charted().label}, last ${DAYS} days`}
          </h3>
          <Show
            when={days().some((day) => day.value > 0)}
            fallback={<p class="mt-2 text-sm text-mist">What you gain each day appears here.</p>}
          >
            <WeekChart days={days()} color={charted().bar} />
          </Show>
        </section>

        <section aria-labelledby="recent-runs-heading">
          <h3 id="recent-runs-heading" class="section-title">
            Recent runs
          </h3>
          <Show
            when={recentRuns().length > 0}
            fallback={
              <EmptyState
                title="No dungeon runs yet."
                hint="Enter a dungeon while Albion Lens is open, and the run appears here."
              />
            }
          >
            <ul class="-mx-3 mt-2">
              <For each={recentRuns()} keyed={false}>
                {(run) => (
                  <li>
                    <RunRow
                      run={run()}
                      onOpen={() => {
                        setShownRun(run().entered_at);
                        setActiveView("dungeons");
                      }}
                    />
                  </li>
                )}
              </For>
            </ul>
          </Show>
        </section>
      </div>

      <section class="mt-5" aria-labelledby="latest-loot-heading">
        <h3 id="latest-loot-heading" class="section-title">
          Latest loot
        </h3>
        <Show when={lootError()}>
          <p
            role="alert"
            class="mt-3 rounded-xl border border-red-400/40 bg-panel-2 p-4 text-sm text-red-200"
          >
            {lootError()}
          </p>
        </Show>
        <Show
          when={latest().length > 0}
          fallback={
            <Show when={!lootError()}>
              <p class="mt-2 text-sm text-mist">What you take appears here.</p>
            </Show>
          }
        >
          <ul class="mt-3 grid grid-cols-2 gap-3 md:grid-cols-3 lg:grid-cols-5">
            <For
              each={latest()}
              keyed={(r) => `${r.item} ${r.quality} ${r.from} ${r.map} ${r.first}`}
            >
              {(record) => (
                <ItemCard
                  item={record().item}
                  name={record().item_name}
                  amount={record().amount}
                  quality={record().quality}
                  value={record().value}
                  valued={record().valued}
                  blackMarket={record().black_market}
                />
              )}
            </For>
          </ul>
        </Show>
      </section>

      <Show when={dollars()}>{(d) => <DollarsCard silver={d().silver} prices={d().prices} />}</Show>
    </div>
  );
}
