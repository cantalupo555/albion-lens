import { Errored, onCleanup, onSettled, Show } from "solid-js";
import { getSnapshot, onEvents, onLog, onSnapshot, setDebug } from "./api";
import { loadDebugPreference } from "./settingsStorage";
import type { ViewName } from "./store";
import {
  activeView,
  loadError,
  registerViewShortcuts,
  setActiveView,
  startSnapshotSync,
} from "./store";
import Dashboard from "./views/Dashboard";
import DebugFilter from "./views/DebugFilter";
import Dungeons from "./views/Dungeons";
import EventLog from "./views/EventLog";
import Sessions from "./views/Sessions";
import Settings from "./views/Settings";
import Zone from "./views/Zone";

const NAV_ITEMS: { view: ViewName; label: string; shortcut: string }[] = [
  { view: "dashboard", label: "Dashboard", shortcut: "1" },
  { view: "eventlog", label: "Event Log", shortcut: "2" },
  { view: "settings", label: "Settings", shortcut: "3" },
  { view: "zone", label: "Zone", shortcut: "4" },
  { view: "dungeons", label: "Dungeons", shortcut: "5" },
  { view: "debugfilter", label: "Debug Filter", shortcut: "6" },
  { view: "sessions", label: "Sessions", shortcut: "7" },
];

export default function App() {
  // Subscribe first so no early emit is missed, then load the snapshot
  // (its logs field carries diagnostics buffered before mount). The
  // snapshot gate inside startSnapshotSync holds live snapshots until
  // the initial pull settles. Subscribing at creation (rather than
  // onSettled) also covers emits between App creation and the onSettled
  // callback firing. The
  // persisted debug preference is re-applied on settle (see store.ts).
  const cleanup = startSnapshotSync({
    onSnapshot,
    onEvents,
    onLog,
    getSnapshot,
    setDebug,
    loadDebugPreference,
  });

  // Keyboard view switching (TUI tab parity). Registered in onSettled so
  // SSR rendering never touches window; removed on cleanup. Focus moves
  // to the new view's nav button so keyboard users land somewhere named.
  onSettled(() =>
    registerViewShortcuts({
      target: window,
      querySelector: (sel) => document.querySelector(sel),
      setActiveView,
    }),
  );

  onCleanup(() => {
    cleanup();
  });

  const viewFallback = (err: () => unknown) => (
    <div class="flex items-center justify-center p-6">
      <p role="alert">Something went wrong: {String(err())}</p>
    </div>
  );

  return (
    <div>
      <header class="px-6 pt-6">
        <h1 class="text-xl font-semibold text-gold-bright">Albion Lens</h1>
        <nav aria-label="Views" class="mt-3 flex gap-2">
          {NAV_ITEMS.map((item) => (
            <button
              type="button"
              data-view={item.view}
              aria-current={activeView() === item.view ? "page" : undefined}
              aria-keyshortcuts={item.shortcut}
              onClick={() => setActiveView(item.view)}
              class={`rounded-full border px-3 py-1 text-xs focus-visible:outline-2 focus-visible:outline-gold-bright ${
                activeView() === item.view
                  ? "border-gold text-gold-bright"
                  : "border-white/25 text-mist"
              }`}
            >
              {item.label} <kbd>{item.shortcut}</kbd>
            </button>
          ))}
        </nav>
      </header>
      <Show when={loadError()}>
        <p
          role="alert"
          class="mx-6 mt-4 rounded-xl border border-red-400/40 bg-panel-2 p-4 text-sm text-red-200"
        >
          {loadError()}
        </p>
      </Show>
      <p role="status" class="sr-only">
        {NAV_ITEMS.find((item) => item.view === activeView())?.label}
      </p>
      <main>
        <Show when={activeView() === "dashboard"}>
          <Errored fallback={viewFallback}>
            <Dashboard />
          </Errored>
        </Show>
        <Show when={activeView() === "eventlog"}>
          <Errored fallback={viewFallback}>
            <EventLog />
          </Errored>
        </Show>
        <Show when={activeView() === "settings"}>
          <Errored fallback={viewFallback}>
            <Settings />
          </Errored>
        </Show>
        <Show when={activeView() === "zone"}>
          <Errored fallback={viewFallback}>
            <Zone />
          </Errored>
        </Show>
        <Show when={activeView() === "dungeons"}>
          <Errored fallback={viewFallback}>
            <Dungeons />
          </Errored>
        </Show>
        <Show when={activeView() === "debugfilter"}>
          <Errored fallback={viewFallback}>
            <DebugFilter />
          </Errored>
        </Show>
        <Show when={activeView() === "sessions"}>
          <Errored fallback={viewFallback}>
            <Sessions />
          </Errored>
        </Show>
      </main>
    </div>
  );
}
