import { createSignal, For, Show } from "solid-js";
import { startPlaySession } from "../api";
import EmptyState from "../components/EmptyState";
import PageHeader from "../components/PageHeader";
import { DOLLARS_HINT, dollarsOn } from "../dollars";
import { formatDateTime, formatElapsedMs, formatInt } from "../format";
import { perHour, sessionMs } from "../playSession";
import { createPendingToggle, createStartSessionHandler, snapshot } from "../store";

export default function Sessions() {
  const [error, setError] = createSignal("");
  const start = createPendingToggle();

  const onStart = createStartSessionHandler({
    begin: () => start.begin(),
    finish: () => start.finish(),
    startPlaySession,
    onError: setError,
  });

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <section>
        <PageHeader
          title="Sessions"
          id="sessions-heading"
          description="A session starts with game traffic and ends after 15 minutes without it, when you change server or when you close the app. Starting a new one ends the current one."
        >
          <button
            type="button"
            onClick={onStart}
            aria-disabled={start.pending() ? "true" : undefined}
            class="shrink-0 rounded-full border border-gold px-3 py-1 text-xs text-gold-bright focus-visible:outline-2 focus-visible:outline-gold-bright"
          >
            Start new session
          </button>
        </PageHeader>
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
          fallback={
            <EmptyState
              title="No sessions yet."
              hint="One starts by itself when you play with Albion Lens open."
            />
          }
        >
          {/* biome-ignore lint/a11y/noNoninteractiveTabindex: scrollable region must be focusable for keyboard scrolling */}
          <section tabindex="0" aria-labelledby="sessions-heading" class="scroll-list">
            <table class="data-table">
              <thead>
                <tr>
                  <th scope="col">Date</th>
                  <th scope="col">Duration</th>
                  <th scope="col">Server</th>
                  <th scope="col" class="num">
                    Fame
                  </th>
                  <th scope="col" class="num">
                    Fame/h
                  </th>
                  <th scope="col" class="num">
                    Silver
                  </th>
                  <th scope="col" class="num">
                    Loot
                  </th>
                  <th scope="col" class="num">
                    Kills
                  </th>
                  <th scope="col" class="num">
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
                      <td class="whitespace-nowrap">{formatElapsedMs(sessionMs(s()))}</td>
                      <td>{s().server}</td>
                      <td class="num">{formatInt(s().fame)}</td>
                      <td class="num">{perHour(s().fame, s())}</td>
                      <td class="num">
                        {formatInt(s().silver)}
                        <Show when={dollarsOn(s().server, s().silver)}>
                          {(dollars) => (
                            <span title={DOLLARS_HINT} class="block text-xs text-gold-bright">
                              {dollars()}
                            </span>
                          )}
                        </Show>
                      </td>
                      <td class="num">{formatInt(s().loot)}</td>
                      <td class="num">{formatInt(s().kills)}</td>
                      <td class="num">{formatInt(s().deaths)}</td>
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
