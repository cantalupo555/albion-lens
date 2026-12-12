import { createMemo, For, Show } from "solid-js";
import StatCard from "../components/StatCard";
import { formatClock, formatInt, formatUptime } from "../format";
import { events, loadError, snapshot } from "../store";

function typeClass(type: string): string {
  switch (type) {
    case "fame":
      return "text-fame";
    case "silver":
      return "text-silver";
    case "loot":
      return "text-loot";
    case "kill":
      return "text-kill";
    case "death":
      return "text-death";
    case "respec":
      return "text-respec";
    case "zone":
      return "text-zone";
    case "warning":
      return "text-warning";
    case "debug":
      return "text-debug";
    default:
      return "text-mist";
  }
}

export default function Dashboard() {
  const recentEvents = createMemo(() => events().slice(-8).reverse());
  const recentRuns = createMemo(() => (snapshot().recent_runs ?? []).slice(-3).reverse());

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <header class="flex flex-wrap items-center gap-3">
        <h1 class="text-xl font-semibold text-gold-bright">Albion Lens</h1>
        <Show when={snapshot().player}>
          <span class="text-sm text-mist">{snapshot().player}</span>
        </Show>
        <span
          role="status"
          class="flex items-center gap-2 rounded-full border border-white/10 bg-panel px-3 py-1 text-xs"
        >
          <span
            class={`h-2 w-2 rounded-full ${snapshot().online ? "bg-emerald-400" : "bg-mist"}`}
          />
          {snapshot().online ? "Online" : "Offline"}
        </span>
        <span class="rounded-full border border-white/10 bg-panel px-3 py-1 text-xs">
          {snapshot().server.known ? snapshot().server.name : "Unknown server"}
        </span>
        <span class="rounded-full border border-white/10 bg-panel px-3 py-1 text-xs">
          {snapshot().zone.display || "No zone yet"}
        </span>
      </header>

      <main>
        <Show when={loadError()}>
          <div
            role="alert"
            class="mt-4 rounded-xl border border-red-400/40 bg-panel-2 p-4 text-sm text-red-200"
          >
            {loadError()}
          </div>
        </Show>

        <Show when={snapshot().active_dungeon}>
          {(run) => (
            <div class="mt-4 rounded-xl border border-gold/40 bg-panel-2 p-4 text-sm">
              <span class="font-semibold text-gold-bright">Active dungeon</span>
              <span class="ml-2 text-mist">
                {run().mode} · entered {formatClock(run().entered_at)}
              </span>
            </div>
          )}
        </Show>

        <div class="mt-6 grid grid-cols-2 gap-4 md:grid-cols-3 xl:grid-cols-6">
          <StatCard
            label="Fame"
            value={formatInt(snapshot().totals.fame)}
            sub={`Today ${formatInt(snapshot().today.fame)}`}
          />
          <StatCard
            label="Silver"
            value={formatInt(snapshot().totals.silver)}
            sub={`Today ${formatInt(snapshot().today.silver)}`}
          />
          <StatCard label="Kills" value={formatInt(snapshot().totals.kills)} />
          <StatCard label="Deaths" value={formatInt(snapshot().totals.deaths)} />
          <StatCard label="Loot" value={formatInt(snapshot().totals.loot)} />
          <StatCard
            label="Respec Silver"
            value={formatInt(snapshot().totals.respec_silver)}
            sub={`Today ${formatInt(snapshot().today.respec_silver)}`}
          />
        </div>

        <div class="mt-4 flex flex-wrap gap-4 rounded-xl border border-white/10 bg-panel px-4 py-3 text-xs text-mist">
          <span>
            Uptime <span class="text-fg">{formatUptime(snapshot().parser.uptime_seconds)}</span>
          </span>
          <span>
            Packets/sec{" "}
            <span class="text-fg">
              {formatInt(Math.round(snapshot().parser.packets_per_second))}
            </span>
          </span>
          <span>
            Received <span class="text-fg">{formatInt(snapshot().parser.packets_received)}</span>
          </span>
          <span>
            Dropped <span class="text-fg">{formatInt(snapshot().parser.events_dropped)}</span>
          </span>
        </div>

        <div class="mt-6 grid gap-6 lg:grid-cols-2">
          <section aria-labelledby="recent-runs-heading">
            <h2
              id="recent-runs-heading"
              class="text-sm font-semibold uppercase tracking-wider text-mist"
            >
              Recent runs
            </h2>
            <Show
              when={recentRuns().length > 0}
              fallback={<p class="mt-2 text-sm text-mist">No dungeon runs yet.</p>}
            >
              <ul class="mt-2 space-y-1">
                <For each={recentRuns()}>
                  {(run) => (
                    <li class="flex items-baseline gap-3 rounded-lg border border-white/5 bg-panel px-3 py-2 text-sm">
                      <span class="shrink-0 text-mist">{formatClock(run.entered_at)}</span>
                      <span>{run.mode}</span>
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
            <h2
              id="recent-events-heading"
              class="text-sm font-semibold uppercase tracking-wider text-mist"
            >
              Recent events
            </h2>
            <Show
              when={events().length > 0}
              fallback={<p class="mt-2 text-sm text-mist">Waiting for Albion Online traffic...</p>}
            >
              <ul class="mt-2 space-y-1">
                <For each={recentEvents()}>
                  {(ev) => (
                    <li class="flex items-baseline gap-3 rounded-lg border border-white/5 bg-panel px-3 py-2 text-sm">
                      <span class="shrink-0 text-mist">{formatClock(ev.timestamp)}</span>
                      <span class={`text-xs uppercase ${typeClass(ev.type)}`}>{ev.type}</span>
                      <span class="min-w-0 flex-1 break-words">{ev.message}</span>
                    </li>
                  )}
                </For>
              </ul>
            </Show>
          </section>
        </div>
      </main>
    </div>
  );
}
