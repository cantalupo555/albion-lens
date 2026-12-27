import type { JSX } from "@solidjs/web";
import { For } from "solid-js";
import { formatInt, formatUptime } from "../format";
import { activeView, setActiveView, snapshot, type ViewName } from "../store";

const PAGES: { view: ViewName; label: string; shortcut: string }[] = [
  { view: "eventlog", label: "Event Log", shortcut: "2" },
  { view: "debugfilter", label: "Debug Filter", shortcut: "6" },
];

const FOCUS = "focus-visible:outline-2 focus-visible:outline-gold-bright";

/** The label of a page that is opened from here, if it is one. */
export function diagnosticsLabel(view: ViewName): string | undefined {
  return PAGES.find((page) => page.view === view)?.label;
}

/** What helps to find out why something is not working, around one of its pages. */
export default function Diagnostics(props: { children: JSX.Element }) {
  const facts: { label: string; value: () => string }[] = [
    { label: "Uptime", value: () => formatUptime(snapshot().parser.uptime_seconds) },
    {
      label: "Packets/sec",
      value: () => formatInt(Math.round(snapshot().parser.packets_per_second)),
    },
    { label: "Received", value: () => formatInt(snapshot().parser.packets_received) },
    { label: "Dropped", value: () => formatInt(snapshot().parser.events_dropped) },
    { label: "Discovery", value: () => (snapshot().discovery ? "Enabled" : "Disabled") },
  ];
  return (
    <>
      <div class="mx-auto w-full max-w-6xl px-6 pt-6">
        <button
          type="button"
          onClick={() => setActiveView("settings")}
          class={`rounded text-xs text-mist hover:text-fg ${FOCUS}`}
        >
          ← Settings
        </button>
        <h2 class="mt-2 text-lg font-semibold">Diagnostics</h2>
        <dl class="mt-3 flex flex-wrap gap-x-8 gap-y-2 rounded-xl border border-white/10 bg-panel px-4 py-3">
          <For each={facts}>
            {(fact) => (
              <div>
                <dt class="text-xs text-mist">{fact.label}</dt>
                <dd class="text-sm">{fact.value()}</dd>
              </div>
            )}
          </For>
        </dl>
        <nav aria-label="Diagnostics" class="mt-6 flex gap-2 border-b border-white/10">
          <For each={PAGES}>
            {(page) => (
              <button
                type="button"
                data-view={page.view}
                aria-current={activeView() === page.view ? "page" : undefined}
                aria-keyshortcuts={page.shortcut}
                onClick={() => setActiveView(page.view)}
                class={`-mb-px border-b-2 px-3 py-2 text-sm ${FOCUS} ${
                  activeView() === page.view
                    ? "border-gold font-medium text-gold-bright"
                    : "border-transparent text-mist hover:text-fg"
                }`}
              >
                {page.label} <kbd class="ml-1 text-xs opacity-60">{page.shortcut}</kbd>
              </button>
            )}
          </For>
        </nav>
      </div>
      {props.children}
    </>
  );
}
