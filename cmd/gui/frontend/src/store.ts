import { createSignal } from "solid-js";
import type { EventDTO, LogDTO, Snapshot, StatValues } from "./api";

export const MAX_EVENTS = 1000;
export const MAX_LOGS = 1000;

function zeroStats(): StatValues {
  return { fame: 0, silver: 0, respec: 0, respec_silver: 0, kills: 0, deaths: 0, loot: 0 };
}

export function emptySnapshot(): Snapshot {
  return {
    player: "",
    online: false,
    debug: false,
    discovery: false,
    server: { name: "Unknown", known: false },
    zone: {
      display: "",
      map_type: "Unknown",
      cluster_index: "",
      island_name: "",
      has_dungeon_info: false,
    },
    totals: zeroStats(),
    today: zeroStats(),
    parser: {
      packets_received: 0,
      packets_processed: 0,
      packets_malformed: 0,
      events_decoded: 0,
      events_dropped: 0,
      packets_per_second: 0,
      uptime_seconds: 0,
    },
    recent_runs: [],
    logs: [],
  };
}

export type ViewName = "dashboard" | "eventlog" | "settings";

const [snapshot, setSnapshot] = createSignal<Snapshot>(emptySnapshot());
const [events, setEvents] = createSignal<EventDTO[]>([]);
const [logs, setLogs] = createSignal<LogDTO[]>([]);
const [loadError, setLoadError] = createSignal("");
const [activeView, setActiveView] = createSignal<ViewName>("dashboard");

export { activeView, events, loadError, logs, setActiveView, setLoadError, snapshot };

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
    logs: Array.isArray(next.logs) ? next.logs : [],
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

// viewKeyAction maps a keydown event to a navigation action: "1"/"2"/"3"
// switch views (TUI tab parity), while modifier chords and keystrokes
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
    default:
      return undefined;
  }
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

// toggleRevertValue decides the checkbox restore after a toggle: when
// the attempt left an error, the control reverts to the snapshot value;
// otherwise the browser's own flip stands (the next snapshot confirms).
export function toggleRevertValue(
  errorMessage: string,
  snapshotDebug: boolean,
): boolean | undefined {
  return errorMessage !== "" ? snapshotDebug : undefined;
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
