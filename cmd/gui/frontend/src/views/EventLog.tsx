import { createMemo, For, Show } from "solid-js";
import EmptyState from "../components/EmptyState";
import EventLine from "../components/EventLine";
import { formatClock } from "../format";
import { clearEvents, clearLogs, events, logs, MAX_EVENTS, MAX_LOGS } from "../store";

function levelClass(level: string): string {
  switch (level) {
    case "error":
      return "text-red-200";
    case "warning":
      return "text-warning";
    default:
      return "text-mist";
  }
}

export default function EventLog() {
  const newestEvents = createMemo(() => [...events()].reverse());
  const newestLogs = createMemo(() => [...logs()].reverse());

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <section aria-labelledby="eventlog-events-heading">
        <div class="flex items-center justify-between">
          <h3 id="eventlog-events-heading" class="section-title">
            Events
          </h3>
          <button
            type="button"
            onClick={() => clearEvents()}
            class="rounded-full border border-white/25 px-3 py-1 text-xs text-mist focus-visible:outline-2 focus-visible:outline-gold-bright"
          >
            Clear events
          </button>
        </div>
        <Show when={newestEvents().length >= MAX_EVENTS}>
          <p class="mt-1 text-xs text-mist">{`Showing newest ${MAX_EVENTS} entries.`}</p>
        </Show>
        <Show
          when={newestEvents().length > 0}
          fallback={
            <EmptyState
              title="No events yet."
              hint="Play Albion Online with Albion Lens open: fame, silver and loot appear here."
            />
          }
        >
          {/* biome-ignore lint/a11y/noNoninteractiveTabindex: scrollable region must be focusable for keyboard scrolling */}
          <ul tabindex="0" aria-labelledby="eventlog-events-heading" class="scroll-list">
            <For each={newestEvents()}>{(event) => <EventLine event={event} />}</For>
          </ul>
        </Show>
      </section>

      <section aria-labelledby="eventlog-logs-heading" class="mt-6">
        <div class="flex items-center justify-between">
          <h3 id="eventlog-logs-heading" class="section-title">
            App messages
          </h3>
          <button
            type="button"
            onClick={() => clearLogs()}
            class="rounded-full border border-white/25 px-3 py-1 text-xs text-mist focus-visible:outline-2 focus-visible:outline-gold-bright"
          >
            Clear messages
          </button>
        </div>
        <Show when={newestLogs().length >= MAX_LOGS}>
          <p class="mt-1 text-xs text-mist">{`Showing newest ${MAX_LOGS} entries.`}</p>
        </Show>
        <Show
          when={newestLogs().length > 0}
          fallback={
            <EmptyState
              title="No messages yet."
              hint="Notices and problems of Albion Lens itself appear here."
            />
          }
        >
          {/* biome-ignore lint/a11y/noNoninteractiveTabindex: scrollable region must be focusable for keyboard scrolling */}
          <ul tabindex="0" aria-labelledby="eventlog-logs-heading" class="scroll-list">
            <For each={newestLogs()}>
              {(log) => (
                <li class="flex items-baseline gap-3 rounded-lg border border-white/5 bg-panel px-3 py-2 text-sm">
                  <span class="shrink-0 text-mist">{formatClock(log.timestamp)}</span>
                  <span class={`shrink-0 text-xs uppercase ${levelClass(log.level)}`}>
                    {log.level}
                  </span>
                  <span class="min-w-0 flex-1 break-words">{log.message}</span>
                </li>
              )}
            </For>
          </ul>
        </Show>
      </section>
    </div>
  );
}
