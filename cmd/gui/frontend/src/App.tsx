import { ErrorBoundary, onCleanup, onMount, Show } from "solid-js";
import { getSnapshot, onEvents, onLog, onSnapshot, setDebug } from "./api";
import { loadDebugPreference } from "./settingsStorage";
import type { ViewName } from "./store";
import { activeView, loadError, setActiveView, startSnapshotSync, viewKeyAction } from "./store";
import Dashboard from "./views/Dashboard";
import DebugFilter from "./views/DebugFilter";
import Dungeons from "./views/Dungeons";
import EventLog from "./views/EventLog";
import Settings from "./views/Settings";
import Zone from "./views/Zone";

const NAV_ITEMS: { view: ViewName; label: string; shortcut: string }[] = [
  { view: "dashboard", label: "Dashboard", shortcut: "1" },
  { view: "eventlog", label: "Event Log", shortcut: "2" },
  { view: "settings", label: "Settings", shortcut: "3" },
  { view: "zone", label: "Zone", shortcut: "4" },
  { view: "dungeons", label: "Dungeons", shortcut: "5" },
  { view: "debugfilter", label: "Debug Filter", shortcut: "6" },
];

export default function App() {
  // Subscribe first so no early emit is missed, then load the snapshot
  // (its logs field carries diagnostics buffered before mount). The
  // snapshot gate inside startSnapshotSync holds live snapshots until
  // the initial pull settles. Subscribing at creation (rather than
  // onMount) also covers emits between App creation and mount. The
  // persisted debug preference is re-applied on settle (see store.ts).
  const cleanup = startSnapshotSync({
    onSnapshot,
    onEvents,
    onLog,
    getSnapshot,
    setDebug,
    loadDebugPreference,
  });

  // Keyboard view switching (TUI tab parity). Registered in onMount so
  // SSR rendering never touches window; removed on cleanup. Focus moves
  // to the new view's nav button so keyboard users land somewhere named.
  onMount(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      const view = viewKeyAction(event);
      if (view) {
        setActiveView(view);
        document.querySelector<HTMLButtonElement>(`button[data-view="${view}"]`)?.focus();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    onCleanup(() => window.removeEventListener("keydown", onKeyDown));
  });

  onCleanup(() => {
    cleanup();
  });

  const viewFallback = (err: unknown) => (
    <div class="flex items-center justify-center p-6">
      <p role="alert">Something went wrong: {String(err)}</p>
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
          <ErrorBoundary fallback={viewFallback}>
            <Dashboard />
          </ErrorBoundary>
        </Show>
        <Show when={activeView() === "eventlog"}>
          <ErrorBoundary fallback={viewFallback}>
            <EventLog />
          </ErrorBoundary>
        </Show>
        <Show when={activeView() === "settings"}>
          <ErrorBoundary fallback={viewFallback}>
            <Settings />
          </ErrorBoundary>
        </Show>
        <Show when={activeView() === "zone"}>
          <ErrorBoundary fallback={viewFallback}>
            <Zone />
          </ErrorBoundary>
        </Show>
        <Show when={activeView() === "dungeons"}>
          <ErrorBoundary fallback={viewFallback}>
            <Dungeons />
          </ErrorBoundary>
        </Show>
        <Show when={activeView() === "debugfilter"}>
          <ErrorBoundary fallback={viewFallback}>
            <DebugFilter />
          </ErrorBoundary>
        </Show>
      </main>
    </div>
  );
}
