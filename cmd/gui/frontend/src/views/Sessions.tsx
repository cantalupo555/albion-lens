import { createSignal, For, Show } from "solid-js";
import type { PlaySessionDTO } from "../api";
import { startPlaySession } from "../api";
import { formatDateTime, formatElapsedMs, formatInt } from "../format";
import { createPendingToggle, snapshot } from "../store";

const HOUR_MS = 3_600_000;
const MINUTE_MS = 60_000;

function durationMs(s: PlaySessionDTO): number {
  return Date.parse(s.ended_at) - Date.parse(s.started_at);
}

// Under a minute the rate says nothing: one kill would read as millions.
function famePerHour(s: PlaySessionDTO): string {
  const ms = durationMs(s);
  return ms >= MINUTE_MS ? formatInt((s.fame * HOUR_MS) / ms) : "—";
}

export default function Sessions() {
  const [error, setError] = createSignal("");
  const start = createPendingToggle();

  const onStart = async () => {
    if (!start.begin()) {
      return;
    }
    setError("");
    try {
      await startPlaySession();
    } catch (err) {
      setError(`Could not start a new session: ${String(err)}`);
    } finally {
      start.finish();
    }
  };

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <section>
        <div class="flex items-center justify-between gap-3">
          <h2
            id="sessions-heading"
            class="text-sm font-semibold uppercase tracking-wider text-mist"
          >
            Sessions
          </h2>
          <button
            type="button"
            onClick={onStart}
            aria-disabled={start.pending() ? "true" : undefined}
            class="rounded-full border border-gold px-3 py-1 text-xs text-gold-bright focus-visible:outline-2 focus-visible:outline-gold-bright"
          >
            Start new session
          </button>
        </div>
        <p class="mt-1 text-xs text-mist">
          A session starts with game traffic and ends after 15 minutes without it, when you change
          server or when you close the app. Starting a new one ends the current one.
        </p>
        <Show when={error()}>
          <p
            role="alert"
            class="mt-3 rounded-xl border border-red-400/40 bg-panel-2 p-4 text-sm text-red-200"
          >
            {error()}
          </p>
        </Show>
        <Show
          when={snapshot().play_sessions.length > 0}
          fallback={<p class="mt-2 text-sm text-mist">No sessions yet.</p>}
        >
          {/* biome-ignore lint/a11y/noNoninteractiveTabindex: scrollable region must be focusable for keyboard scrolling */}
          <section tabindex="0" aria-labelledby="sessions-heading" class="scroll-list">
            <table class="w-full text-sm">
              <thead>
                <tr class="text-left text-xs uppercase text-mist">
                  <th scope="col">Date</th>
                  <th scope="col">Duration</th>
                  <th scope="col">Server</th>
                  <th scope="col" class="text-right">
                    Fame
                  </th>
                  <th scope="col" class="text-right">
                    Fame/h
                  </th>
                  <th scope="col" class="text-right">
                    Silver
                  </th>
                  <th scope="col" class="text-right">
                    Loot
                  </th>
                  <th scope="col" class="text-right">
                    Kills
                  </th>
                  <th scope="col" class="text-right">
                    Deaths
                  </th>
                </tr>
              </thead>
              <tbody>
                <For each={snapshot().play_sessions} keyed={false}>
                  {(s) => (
                    <tr>
                      <td>
                        {formatDateTime(s().started_at)}
                        <Show when={s().active}>
                          <span class="ml-2 text-xs font-semibold text-gold-bright">Active</span>
                        </Show>
                      </td>
                      <td>{formatElapsedMs(durationMs(s()))}</td>
                      <td>{s().server}</td>
                      <td class="text-right">{formatInt(s().fame)}</td>
                      <td class="text-right">{famePerHour(s())}</td>
                      <td class="text-right">{formatInt(s().silver)}</td>
                      <td class="text-right">{formatInt(s().loot)}</td>
                      <td class="text-right">{formatInt(s().kills)}</td>
                      <td class="text-right">{formatInt(s().deaths)}</td>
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
