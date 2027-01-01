import { createMemo, createSignal, For, Show } from "solid-js";
import {
  type GatheringGroupDTO,
  type GatheringPeriods,
  type GatheringTotalsDTO,
  getGathering,
} from "../api";
import { createChoice } from "../choice";
import CharacterSelect, { characterKey } from "../components/CharacterSelect";
import EmptyState from "../components/EmptyState";
import ItemIcon from "../components/ItemIcon";
import PageHeader from "../components/PageHeader";
import SummaryCard from "../components/SummaryCard";
import Toggle from "../components/Toggle";
import { dollarsOn } from "../dollars";
import { formatDateTime, formatElapsedMs, formatInt } from "../format";
import { createHistory } from "../history";

const PERIODS: { id: keyof GatheringPeriods; label: string }[] = [
  { id: "session", label: "Last session" },
  { id: "today", label: "Today" },
  { id: "week", label: "7 days" },
  { id: "month", label: "30 days" },
  { id: "all", label: "All" },
];

const noValue = (t: GatheringTotalsDTO) => t.unvalued === t.amount;
const formatValue = (t: GatheringTotalsDTO) => (noValue(t) ? "–" : formatInt(t.value));

/** A rate of less than a minute would only tell how lucky the first hits were. */
function valuePerHour(t: GatheringTotalsDTO): number | null {
  if (t.active_ms < 60_000 || noValue(t)) {
    return null;
  }
  return (t.value * 3_600_000) / t.active_ms;
}

function formatRate(t: GatheringTotalsDTO) {
  const rate = valuePerHour(t);
  return rate === null ? "–" : formatInt(rate);
}

function GroupTable(props: {
  id: string;
  title: string;
  column: string;
  groups: GatheringGroupDTO[];
  premium: boolean;
  icons?: boolean;
  /** Resources take turns, so only a map has a time of its own. */
  rate?: boolean;
}) {
  return (
    <section aria-labelledby={props.id} class="mt-6">
      <h3 id={props.id} class="section-title">
        {props.title}
      </h3>
      {/* biome-ignore lint/a11y/noNoninteractiveTabindex: scrollable region must be focusable for keyboard scrolling */}
      <section tabindex="0" aria-labelledby={props.id} class="scroll-list">
        <table class="data-table">
          <thead>
            <tr>
              <th scope="col">{props.column}</th>
              <th scope="col" class="num">
                Amount
              </th>
              <th scope="col" class="num">
                Bonus
              </th>
              <Show when={props.premium}>
                <th scope="col" class="num">
                  Premium
                </th>
              </Show>
              <th scope="col" class="num">
                Est. value
              </th>
              <Show when={props.rate}>
                <th scope="col" class="num">
                  Value/h
                </th>
              </Show>
            </tr>
          </thead>
          <tbody>
            <For each={props.groups} keyed={(g) => g.id}>
              {(g) => (
                <tr>
                  <td>
                    <span class="flex items-center gap-2">
                      <Show when={props.icons}>
                        <ItemIcon name={g().id.startsWith("#") ? "" : g().id} />
                      </Show>
                      {g().name || "Unknown"}
                    </span>
                  </td>
                  <td class="num">{formatInt(g().amount)}</td>
                  <td class="num">{formatInt(g().bonus)}</td>
                  <Show when={props.premium}>
                    <td class="num">{formatInt(g().premium)}</td>
                  </Show>
                  <td class="num">{formatValue(g())}</td>
                  <Show when={props.rate}>
                    <td class="num">{formatRate(g())}</td>
                  </Show>
                </tr>
              )}
            </For>
          </tbody>
        </table>
      </section>
    </section>
  );
}

export default function Gathering() {
  const { data, error } = createHistory(getGathering);
  const [picked, setPicked] = createSignal("");
  const [period, setPeriod] = createChoice("gathering-period", PERIODS, "today");

  const characters = () => data()?.characters ?? [];
  // Without a pick, the first one: who is playing, or who gathered last.
  const character = createMemo(
    () => characters().find((c) => characterKey(c) === picked()) ?? characters()[0],
  );

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <PageHeader
        title="Gathering"
        description="What you gathered with Albion Lens open. The value is the game's estimate at the time, not what a sale gives."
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
              title="Nothing gathered yet."
              hint="Gather something with Albion Lens open."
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
                when={now().harvests > 0}
                fallback={
                  <EmptyState
                    title="Nothing gathered in this period."
                    hint={`${c().name} has a history since ${formatDateTime(c().since)}.`}
                  />
                }
              >
                <div class="mt-4 grid grid-cols-2 gap-4 lg:grid-cols-4">
                  <SummaryCard
                    label="Estimated value"
                    value={formatValue(now())}
                    dollars={dollarsOn(c().server, now().value)}
                    note={
                      now().unvalued
                        ? `Without ${formatInt(now().unvalued)} of unknown value`
                        : "Silver"
                    }
                  />
                  <SummaryCard
                    label="Value per hour"
                    value={formatRate(now())}
                    dollars={dollarsOn(c().server, valuePerHour(now()) ?? 0)}
                    note="Silver, while gathering"
                  />
                  <SummaryCard
                    label="Resources"
                    value={formatInt(now().amount)}
                    note={`${formatInt(now().bonus)} from bonus yield${
                      now().premium ? `, ${formatInt(now().premium)} from Premium` : ""
                    }`}
                  />
                  <SummaryCard
                    label="Time gathering"
                    value={formatElapsedMs(now().active_ms)}
                    note={`${formatInt(now().harvests)} harvests, without long pauses`}
                  />
                </div>
                <GroupTable
                  id="gathering-resources"
                  title="By resource"
                  column="Resource"
                  groups={now().resources}
                  premium={now().premium > 0}
                  icons
                />
                <GroupTable
                  id="gathering-maps"
                  title="By map"
                  column="Map"
                  groups={now().maps}
                  premium={now().premium > 0}
                  rate
                />
              </Show>
            </>
          );
        }}
      </Show>
    </div>
  );
}
