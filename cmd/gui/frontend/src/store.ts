import { createMemo, createSignal } from "solid-js";
import type { EventDTO, LogDTO, Snapshot, StatValues } from "./api";
import { formatElapsedMs } from "./format";

export const MAX_EVENTS = 1000;
export const MAX_LOGS = 1000;

function zeroStats(): StatValues {
  return { fame: 0, silver: 0, respec: 0, respec_silver: 0, kills: 0, deaths: 0, loot: 0 };
}

export function emptySnapshot(): Snapshot {
  return {
    version: "",
    player: "",
    online: false,
    debug: false,
    server: { name: "Unknown", known: false },
    zone: {
      display: "",
      map_type: "Unknown",
      cluster_index: "",
      island_name: "",
      has_dungeon_info: false,
    },
    game_data: { folder: "", items: 0 },
    session: zeroStats(),
    totals: zeroStats(),
    totals_since: "",
    today: zeroStats(),
    balance: null,
    dollars: null,
    party: [],
    parser: {
      packets_received: 0,
      packets_processed: 0,
      packets_malformed: 0,
      events_decoded: 0,
      events_used: 0,
      events_dropped: 0,
      packets_per_second: 0,
      uptime_seconds: 0,
    },
    recent_runs: [],
    play_sessions: [],
    logs: [],
    debug_filter: [],
  };
}

export type ViewName =
  | "dashboard"
  | "eventlog"
  | "settings"
  | "zone"
  | "dungeons"
  | "debugfilter"
  | "sessions"
  | "progress"
  | "gathering"
  | "loot"
  | "damage"
  | "party"
  | "market";

const [snapshot, setSnapshot] = createSignal<Snapshot>(emptySnapshot());
const [events, setEvents] = createSignal<EventDTO[]>([]);
const [logs, setLogs] = createSignal<LogDTO[]>([]);
const [loadError, setLoadError] = createSignal("");
const [activeView, setActiveView] = createSignal<ViewName>("dashboard");
// The run that the Dungeons page shows, by the time it began. Empty for the newest.
const [shownRun, setShownRun] = createSignal("");

export interface ZoneHistoryEntry {
  display: string;
  timestamp: string;
}

const MAX_ZONE_HISTORY = 500;
const [zoneHistory, setZoneHistory] = createSignal<ZoneHistoryEntry[]>([]);
const [zoneEnteredAt, setZoneEnteredAt] = createSignal<string | undefined>(undefined);

export {
  activeView,
  events,
  loadError,
  logs,
  setActiveView,
  setLoadError,
  setShownRun,
  shownRun,
  snapshot,
  zoneEnteredAt,
  zoneHistory,
};

let snapshotSeeded = false;

// applySnapshot replaces the snapshot state. Logs buffered by the service
// before the frontend was ready ride the first snapshot and are seeded
// exactly once, prepended ahead of any live logs that arrived meanwhile
// (they are older); later snapshots add no buffered logs. Malformed
// payloads (missing arrays) are normalized to empty arrays at this
// boundary so views can read them unconditionally.
export function applySnapshot(next: Snapshot): void {
  if (!next) {
    return;
  }
  const normalized: Snapshot = {
    ...next,
    recent_runs: Array.isArray(next.recent_runs) ? next.recent_runs : [],
    play_sessions: Array.isArray(next.play_sessions) ? next.play_sessions : [],
    logs: Array.isArray(next.logs) ? next.logs : [],
    debug_filter: Array.isArray(next.debug_filter) ? next.debug_filter : [],
  };
  setSnapshot(normalized);
  setLoadError("");
  if (!snapshotSeeded && normalized.logs.length > 0) {
    snapshotSeeded = true;
    setLogs((prev) => [...normalized.logs, ...prev].slice(-MAX_LOGS));
  }
}

// createSnapshotGate drops live snapshots that arrive before the initial
// GetSnapshot pull settles: the initial reply is the authoritative first
// state (its snapshot was built before the ready flip and carries the
// buffered logs), so a live snapshot landing mid-pull must not overwrite
// it — the next stats tick (~1s) refreshes state anyway. settle()
// applies the initial snapshot, whose buffered logs seed the store
// exactly once.
export function createSnapshotGate(): {
  applyLive: (snap: Snapshot) => void;
  settle: (applyInitial: () => void) => void;
} {
  let settled = false;
  return {
    applyLive: (snap: Snapshot) => {
      if (!settled) {
        return;
      }
      applySnapshot(snap);
    },
    settle: (applyInitial: () => void) => {
      applyInitial();
      settled = true;
    },
  };
}

// applyBatch appends one albion:events batch. Totals are snapshot-only:
// batches never patch counters (payload totals are absolute and a stale
// batch could overwrite a fresher snapshot).
export function applyBatch(batch: EventDTO[]): void {
  if (!Array.isArray(batch) || batch.length === 0) {
    return;
  }
  setEvents((prev) =>
    batch.length >= MAX_EVENTS
      ? batch.slice(-MAX_EVENTS)
      : [...prev.slice(-(MAX_EVENTS - batch.length)), ...batch],
  );
  for (const event of batch) {
    const zone = event.type === "zone" ? event.data?.zone : undefined;
    if (zone) {
      const display = zone.display || zone.map_type || zone.cluster_index || "Unknown";
      setZoneHistory((prev) =>
        [...prev, { display, timestamp: event.timestamp }].slice(-MAX_ZONE_HISTORY),
      );
      setZoneEnteredAt(event.timestamp);
    }
  }
}

// createZoneElapsed derives the time-in-zone label. It subscribes to
// the snapshot tick as well as the entered-at stamp, so the label
// refreshes with backend snapshots while the view stays open (zone
// events alone would freeze it). Extracted so the subscription is
// unit-testable in a persistent memo without a DOM mount.
export function createZoneElapsed() {
  return createMemo(() => {
    const entered = zoneEnteredAt();
    void snapshot();
    return entered ? formatElapsedMs(Date.now() - Date.parse(entered)) : "—";
  });
}

export function clearZoneHistory(): void {
  setZoneHistory([]);
}

// createZoneClearHandler adapts the clear-history click to the store
// action so the wiring decision is unit-testable without a DOM.
export function createZoneClearHandler(clear: () => void) {
  return () => {
    clear();
  };
}

export function applyLog(log: LogDTO): void {
  if (!log) {
    return;
  }
  setLogs((prev) => [...prev, log].slice(-MAX_LOGS));
}

export function clearEvents(): void {
  setEvents([]);
}

export function clearLogs(): void {
  setLogs([]);
  // Clearing before the first settle must also cancel the one-time
  // buffered-log seed, or diagnostics the user just cleared would
  // reappear when the initial snapshot arrives.
  snapshotSeeded = true;
}

export interface ViewKeyEvent {
  key: string;
  target?: unknown;
  ctrlKey?: boolean;
  metaKey?: boolean;
  altKey?: boolean;
}

// viewKeyAction maps a keydown event to a navigation action: the digits
// "d" and "p" switch views, while modifier chords and keystrokes
// aimed at form fields are ignored. Structural shape so it stays
// testable without a DOM.
export function viewKeyAction(event: ViewKeyEvent): ViewName | undefined {
  if (event.ctrlKey || event.metaKey || event.altKey) {
    return undefined;
  }
  const target = event.target as
    | { tagName?: string; isContentEditable?: boolean }
    | null
    | undefined;
  if (
    target &&
    (target.tagName === "INPUT" ||
      target.tagName === "TEXTAREA" ||
      target.tagName === "SELECT" ||
      target.isContentEditable)
  ) {
    return undefined;
  }
  switch (event.key) {
    case "1":
      return "dashboard";
    case "2":
      return "eventlog";
    case "3":
      return "settings";
    case "4":
      return "zone";
    case "5":
      return "dungeons";
    case "6":
      return "debugfilter";
    case "7":
      return "sessions";
    case "8":
      return "progress";
    case "9":
      return "gathering";
    case "0":
      return "loot";
    case "d":
    case "D":
      return "damage";
    case "p":
    case "P":
      return "party";
    case "m":
    case "M":
      return "market";
    default:
      return undefined;
  }
}

// createViewShortcutHandler adapts a keydown event to view activation:
// mapped keys call activate, everything else is ignored. Extracted so
// the dispatch decision is unit-testable without a DOM; registerViewShortcuts
// (below) creates the handler internally and its activate callback performs
// setActiveView, the query, and the focus move.
export function createViewShortcutHandler(deps: { activate: (view: ViewName) => void }) {
  return (event: ViewKeyEvent) => {
    const view = viewKeyAction(event);
    if (view) {
      deps.activate(view);
    }
  };
}

// registerViewShortcuts wires the keyboard view switcher onto a target
// (window in production) and returns the removal cleanup. Extracted
// with injected target/query/setActiveView so the App glue — listener
// registration, activation, focus move, and removal on dispose — is
// unit-testable without a DOM; App only adapts window/document.
export function registerViewShortcuts(deps: {
  target: {
    addEventListener: (type: "keydown", handler: (event: ViewKeyEvent) => void) => void;
    removeEventListener: (type: "keydown", handler: (event: ViewKeyEvent) => void) => void;
  };
  querySelector: (selector: string) => unknown;
  setActiveView: (view: ViewName) => void;
}) {
  const onKeyDown = createViewShortcutHandler({
    activate: (view) => {
      deps.setActiveView(view);
      (
        deps.querySelector(`button[data-view="${view}"]`) as { focus?: () => void } | null
      )?.focus?.();
    },
  });
  deps.target.addEventListener("keydown", onKeyDown);
  return () => deps.target.removeEventListener("keydown", onKeyDown);
}

// applyDebugToggle runs the Settings debug toggle end to end: the
// preference is saved only after the backend call resolves, and the
// error line is cleared on success / set on rejection.
export async function applyDebugToggle(
  enabled: boolean,
  deps: {
    setDebug: (enabled: boolean) => Promise<void>;
    saveDebugPreference: (enabled: boolean) => void;
    onError: (message: string) => void;
  },
): Promise<void> {
  try {
    await deps.setDebug(enabled);
    deps.saveDebugPreference(enabled);
    deps.onError("");
  } catch (err: unknown) {
    const message = `Failed to update debug setting: ${String(err)}`;
    deps.onError(message);
    applyLog({ level: "error", message, timestamp: new Date().toISOString() });
  }
}

// createPendingToggle guards a single in-flight async toggle: begin()
// returns false while a previous toggle is still running (callers then
// revert the control to the snapshot value instead of racing), and
// finish() re-enables. Signal-backed so views can bind aria state.
const [pendingToggle, setPendingToggle] = createSignal(false);

export function createPendingToggle() {
  return {
    pending: pendingToggle,
    begin(): boolean {
      if (pendingToggle()) {
        return false;
      }
      setPendingToggle(true);
      return true;
    },
    finish(): void {
      setPendingToggle(false);
    },
  };
}

// createStartSessionHandler runs the manual session start: a click while
// one is pending is ignored, and a rejection goes to the error line and
// the diagnostics log.
// Extracted from the view so it is unit-testable without a DOM.
export function createStartSessionHandler(deps: {
  begin: () => boolean;
  finish: () => void;
  startPlaySession: () => Promise<void>;
  onError: (message: string) => void;
}): () => Promise<void> {
  return async () => {
    if (!deps.begin()) {
      return;
    }
    deps.onError("");
    try {
      await deps.startPlaySession();
    } catch (err: unknown) {
      const message = `Could not start a new session: ${String(err)}`;
      deps.onError(message);
      applyLog({ level: "error", message, timestamp: new Date().toISOString() });
    } finally {
      deps.finish();
    }
  };
}

// toggleRevertValue decides the checkbox restore after a toggle: when
// the attempt left an error, the control reverts to the snapshot value;
// otherwise the browser's own flip stands (the next snapshot confirms).
export function toggleRevertValue(
  errorMessage: string,
  snapshotDebug: boolean,
): boolean | undefined {
  return errorMessage !== "" ? snapshotDebug : undefined;
}

// applyDebugHiddenToggle runs one Debug Filter row toggle: forwards
// (code, hidden) to the backend and mirrors rejections to the error
// line plus the diagnostics log, like applyDebugToggle.
export async function applyDebugHiddenToggle(
  code: number,
  hidden: boolean,
  deps: {
    setDebugHidden: (code: number, hidden: boolean) => Promise<void>;
    onError: (message: string) => void;
  },
): Promise<void> {
  try {
    await deps.setDebugHidden(code, hidden);
    deps.onError("");
  } catch (err: unknown) {
    const message = `Failed to update debug filter for code ${code}: ${String(err)}`;
    deps.onError(message);
    applyLog({ level: "error", message, timestamp: new Date().toISOString() });
  }
}

// debugCodeRevertValue decides the checkbox restore after a failed
// filter toggle: the row reverts to the snapshot hidden flag only
// when the attempt left an error.
export function debugCodeRevertValue(
  errorMessage: string,
  snapshotHidden: boolean,
): boolean | undefined {
  return errorMessage !== "" ? snapshotHidden : undefined;
}

// runDebugFilterToggle runs one Debug Filter row toggle end to end:
// the pending guard reverts the checkbox without publishing, a
// published toggle forwards hidden=!checked, failures attribute the
// error to the row and revert the checkbox to the snapshot state.
// Extracted from the view so every decision is unit-testable without
// a DOM; the view only adapts signals and the input element.
export async function runDebugFilterToggle(
  args: { code: number; checked: boolean; hidden: boolean },
  deps: {
    begin: () => boolean;
    finish: () => void;
    setDebugHidden: (code: number, hidden: boolean) => Promise<void>;
    onError: (message: string) => void;
    getError: () => string;
    setFailedCode: (code: number | undefined) => void;
    setChecked: (checked: boolean) => void;
  },
): Promise<void> {
  if (!deps.begin()) {
    deps.setChecked(!args.hidden);
    return;
  }
  deps.onError("");
  deps.setFailedCode(undefined);
  await applyDebugHiddenToggle(args.code, !args.checked, {
    setDebugHidden: deps.setDebugHidden,
    onError: deps.onError,
  });
  deps.finish();
  if (deps.getError() !== "") {
    deps.setFailedCode(args.code);
  }
  const revert = debugCodeRevertValue(deps.getError(), args.hidden);
  if (revert !== undefined) {
    deps.setChecked(!revert);
  }
}

// debugFilterRowFailed decides whether a row carries the failed-toggle
// error association (aria-describedby/aria-invalid): only the row whose
// code failed the last publish.
export function debugFilterRowFailed(failedCode: number | undefined, code: number): boolean {
  return failedCode === code;
}

// createDebugFilterChangeHandler adapts one checkbox change event to
// runDebugFilterToggle: it reads the entry and the target's checked
// state at event time and writes reverts back to the same target.
// Extracted so the forwarding, guard and failure-revert wiring is
// unit-testable with a fake target; the view only binds signals and
// the real input element.
export function createDebugFilterChangeHandler(deps: {
  begin: () => boolean;
  finish: () => void;
  setDebugHidden: (code: number, hidden: boolean) => Promise<void>;
  onError: (message: string) => void;
  getError: () => string;
  setFailedCode: (code: number | undefined) => void;
}) {
  return (entry: () => { code: number; hidden: boolean }) =>
    async (event: { currentTarget: { checked: boolean } }) => {
      const target = event.currentTarget;
      const current = entry();
      await runDebugFilterToggle(
        { code: current.code, checked: target.checked, hidden: current.hidden },
        {
          ...deps,
          setChecked: (checked) => {
            target.checked = checked;
          },
        },
      );
    };
}

function applyPersistedDebug(
  snap: Snapshot,
  deps: {
    setDebug?: (enabled: boolean) => Promise<void>;
    loadDebugPreference?: () => boolean | undefined;
  },
): void {
  if (!deps.setDebug || !deps.loadDebugPreference || pendingToggle()) {
    return;
  }
  try {
    const persisted = deps.loadDebugPreference();
    if (persisted !== undefined && persisted !== snap.debug) {
      void deps.setDebug(persisted).catch(() => {});
    }
  } catch {
    // Storage unavailable: the preference simply does not persist.
  }
}

// startSnapshotSync wires the live subscriptions and the initial pull
// together behind the snapshot gate and returns the unsubscribe function.
// Extracted from App so the bootstrap ordering (subscribe first, initial
// settles, then live applies) and cleanup are unit-testable without a DOM.
export function startSnapshotSync(deps: {
  onSnapshot: (handler: (snap: Snapshot) => void) => () => void;
  onEvents: (handler: (batch: EventDTO[]) => void) => () => void;
  onLog: (handler: (log: LogDTO) => void) => () => void;
  getSnapshot: () => Promise<Snapshot>;
  setDebug?: (enabled: boolean) => Promise<void>;
  loadDebugPreference?: () => boolean | undefined;
}): () => void {
  const gate = createSnapshotGate();
  const offs = [deps.onSnapshot(gate.applyLive), deps.onEvents(applyBatch), deps.onLog(applyLog)];
  let cancelled = false;
  // Retry the initial pull until it succeeds (or teardown): a failure
  // before the backend flips ready leaves live channels suppressed, so a
  // single attempt would freeze the dashboard on the empty snapshot. The
  // first failure settles the gate with the error banner; retries stay
  // quiet until success clears it.
  const pullInitial = async (): Promise<void> => {
    let failureSettled = false;
    while (!cancelled) {
      try {
        const snap = await deps.getSnapshot();
        if (!cancelled) {
          gate.settle(() => applySnapshot(snap));
          applyPersistedDebug(snap, deps);
        }
        return;
      } catch (err: unknown) {
        if (cancelled) return;
        if (!failureSettled) {
          failureSettled = true;
          const message = `Failed to load initial snapshot: ${String(err)}`;
          gate.settle(() => {
            setLoadError(message);
            applyLog({ level: "error", message, timestamp: new Date().toISOString() });
          });
        }
        await new Promise((resolve) => setTimeout(resolve, 1000));
      }
    }
  };
  void pullInitial();
  return () => {
    cancelled = true;
    offs.forEach((off) => {
      off();
    });
  };
}
