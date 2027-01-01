import { createMemo, For, Show } from "solid-js";
import type { StatValues } from "../api";
import DollarsCard from "../components/DollarsCard";
import EmptyState from "../components/EmptyState";
import EventLine from "../components/EventLine";
import PageHeader from "../components/PageHeader";
import StatCard from "../components/StatCard";
import { dollarsOn, dollarsShown } from "../dollars";
import { dungeonName, formatClock, formatDateTime, formatElapsedMs, formatInt } from "../format";
import { perHour, sessionMs } from "../playSession";
import { events, snapshot } from "../store";

type Stat = { label: string; key: keyof StatValues };

const MAIN: Stat[] = [
  { label: "Fame", key: "fame" },
  { label: "ReSpec", key: "respec" },
  { label: "Silver", key: "silver" },
];

const OTHERS: Stat[] = [
  { label: "Kills", key: "kills" },
  { label: "Deaths", key: "deaths" },
  { label: "Loot", key: "loot" },
  { label: "Silver spent on ReSpec", key: "respec_silver" },
];

export default function Dashboard() {
  const recentEvents = createMemo(() => events().slice(-8).reverse());
  const recentRuns = createMemo(() => (snapshot().recent_runs ?? []).slice(-3).reverse());
  // The same session as the first one of the Sessions page, so that a number
  // and its hourly rate are about the same time.
  const session = createMemo(
    () => snapshot().play_sessions.find((s) => s.active) ?? snapshot().play_sessions[0],
  );

  const dollars = createMemo(() => {
    const { balance, dollars: prices } = snapshot();
    return dollarsShown() && balance && prices ? { silver: balance.silver, prices } : null;
  });

  const card = (stat: Stat, rate?: () => string) => (
    <StatCard
      label={stat.label}
      session={session()?.[stat.key] ?? 0}
      today={snapshot().today[stat.key]}
      total={snapshot().totals[stat.key]}
      since={snapshot().totals_since}
      rate={rate?.()}
      dollars={
        stat.key === "silver"
          ? dollarsOn(session()?.server ?? "", session()?.silver ?? 0)
          : undefined
      }
    />
  );

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <PageHeader title="Overview" />
      <div>
        <Show when={snapshot().active_dungeon}>
          {(run) => (
            <div class="mb-6 rounded-xl border border-gold/40 bg-panel-2 p-4 text-sm">
              <span class="font-semibold text-gold-bright">Active dungeon</span>
              <span class="ml-2 text-mist">
                {dungeonName(run(), "Type not known yet")} · entered {formatClock(run().entered_at)}
              </span>
            </div>
          )}
        </Show>

        <section aria-labelledby="session-heading">
          <div class="flex flex-wrap items-baseline gap-x-3">
            <h3 id="session-heading" class="section-title">
              {session() && !session()?.active ? "Last session" : "This session"}
            </h3>
            <Show when={session()}>
              {(s) => (
                <p class="text-xs text-mist">
                  {`${s().server} · ${formatDateTime(s().started_at)} · ${formatElapsedMs(sessionMs(s()))}`}
                </p>
              )}
            </Show>
          </div>
          <div class="mt-2 grid gap-4 md:grid-cols-3">
            <For each={MAIN}>
              {(stat) => card(stat, () => perHour(session()?.[stat.key] ?? 0, session()))}
            </For>
          </div>
          <div class="mt-4 grid grid-cols-2 gap-4 md:grid-cols-4">
            <For each={OTHERS}>{(stat) => card(stat)}</For>
          </div>
        </section>

        <Show when={dollars()}>
          {(d) => <DollarsCard silver={d().silver} prices={d().prices} />}
        </Show>

        <div class="mt-6 grid gap-6 lg:grid-cols-2">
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
              <ul class="mt-2 space-y-1">
                <For each={recentRuns()}>
                  {(run) => (
                    <li class="flex items-baseline gap-3 rounded-lg border border-white/5 bg-panel px-3 py-2 text-sm">
                      <span class="shrink-0 text-mist">{formatClock(run.entered_at)}</span>
                      <span>{dungeonName(run, "Not identified")}</span>
                      <span class="text-mist">
                        {[
                          run.fame > 0 ? `${formatInt(run.fame)} fame` : null,
                          run.silver > 0 ? `${formatInt(run.silver)} silver` : null,
                        ]
                          .filter(Boolean)
                          .join(" · ")}
                      </span>
                      <span class="ml-auto text-xs text-mist">{run.status}</span>
                    </li>
                  )}
                </For>
              </ul>
            </Show>
          </section>

          <section aria-labelledby="recent-events-heading">
            <h3 id="recent-events-heading" class="section-title">
              Recent events
            </h3>
            <Show
              when={events().length > 0}
              fallback={
                <EmptyState
                  title="No events yet."
                  hint="Play Albion Online with Albion Lens open: fame, silver and loot appear here."
                />
              }
            >
              <ul class="mt-2 space-y-1">
                <For each={recentEvents()}>{(ev) => <EventLine event={ev} />}</For>
              </ul>
            </Show>
          </section>
        </div>
      </div>
    </div>
  );
}
