import { Errored, flush, onCleanup, onSettled, Show } from "solid-js";
import { getSnapshot, onEvents, onLog, onSnapshot, setDamageResetOnMap, setDebug } from "./api";
import CharacterNotice from "./components/CharacterNotice";
import Sidebar, { viewLabel } from "./components/Sidebar";
import TopBar from "./components/TopBar";
import UpdateNotice from "./components/UpdateNotice";
import { startDollars } from "./dollars";
import { loadDamageResetPreference, loadDebugPreference } from "./settingsStorage";
import {
  activeView,
  loadError,
  registerViewShortcuts,
  setActiveView,
  startSnapshotSync,
} from "./store";
import { lookForUpdate } from "./updates";
import Damage from "./views/Damage";
import Dashboard from "./views/Dashboard";
import DebugFilter from "./views/DebugFilter";
import Diagnostics, { diagnosticsLabel } from "./views/Diagnostics";
import Dungeons from "./views/Dungeons";
import EventLog from "./views/EventLog";
import Gathering from "./views/Gathering";
import Loot from "./views/Loot";
import Market from "./views/Market";
import Party from "./views/Party";
import Progress from "./views/Progress";
import Sessions from "./views/Sessions";
import Settings from "./views/Settings";
import Zone from "./views/Zone";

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
  void lookForUpdate();
  startDollars();
  // The backend forgets it between runs.
  if (loadDamageResetPreference()) {
    void setDamageResetOnMap(true).catch(() => {});
  }

  // Keyboard view switching (TUI tab parity). Registered in onSettled so
  // SSR rendering never touches window; removed on cleanup. Focus moves
  // to the new view's nav button so keyboard users land somewhere named.
  onSettled(() =>
    registerViewShortcuts({
      target: window,
      querySelector: (sel) => document.querySelector(sel),
      setActiveView: (view) => {
        setActiveView(view);
        flush(); // the button to focus may be on the page being opened
      },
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
    <div class="flex">
      <Sidebar />
      <div class="min-w-0 flex-1">
        <p role="status" class="sr-only">
          {viewLabel(activeView()) ?? diagnosticsLabel(activeView())}
        </p>
        <TopBar />
        <UpdateNotice />
        <CharacterNotice />
        <Show when={loadError()}>
          <p
            role="alert"
            class="mx-6 mt-4 rounded-xl border border-red-400/40 bg-panel-2 p-4 text-sm text-red-200"
          >
            {loadError()}
          </p>
        </Show>
        <main>
          <Show when={activeView() === "dashboard"}>
            <Errored fallback={viewFallback}>
              <Dashboard />
            </Errored>
          </Show>
          <Show when={activeView() === "progress"}>
            <Errored fallback={viewFallback}>
              <Progress />
            </Errored>
          </Show>
          <Show when={activeView() === "gathering"}>
            <Errored fallback={viewFallback}>
              <Gathering />
            </Errored>
          </Show>
          <Show when={activeView() === "loot"}>
            <Errored fallback={viewFallback}>
              <Loot />
            </Errored>
          </Show>
          <Show when={activeView() === "damage"}>
            <Errored fallback={viewFallback}>
              <Damage />
            </Errored>
          </Show>
          <Show when={activeView() === "party"}>
            <Errored fallback={viewFallback}>
              <Party />
            </Errored>
          </Show>
          <Show when={activeView() === "market"}>
            <Errored fallback={viewFallback}>
              <Market />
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
          <Show when={activeView() === "sessions"}>
            <Errored fallback={viewFallback}>
              <Sessions />
            </Errored>
          </Show>
          <Show when={diagnosticsLabel(activeView())}>
            <Diagnostics>
              <Show when={activeView() === "eventlog"}>
                <Errored fallback={viewFallback}>
                  <EventLog />
                </Errored>
              </Show>
              <Show when={activeView() === "debugfilter"}>
                <Errored fallback={viewFallback}>
                  <DebugFilter />
                </Errored>
              </Show>
            </Diagnostics>
          </Show>
        </main>
      </div>
    </div>
  );
}
