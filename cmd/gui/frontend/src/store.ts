import { createSignal } from "solid-js";
import type { EventDTO, LogDTO, Snapshot, StatValues } from "./api";

const MAX_EVENTS = 200;
const MAX_LOGS = 200;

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

const [snapshot, setSnapshot] = createSignal<Snapshot>(emptySnapshot());
const [events, setEvents] = createSignal<EventDTO[]>([]);
const [logs, setLogs] = createSignal<LogDTO[]>([]);
const [loadError, setLoadError] = createSignal("");

export { events, loadError, logs, setLoadError, snapshot };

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

// startSnapshotSync wires the live subscriptions and the initial pull
// together behind the snapshot gate and returns the unsubscribe function.
// Extracted from App so the bootstrap ordering (subscribe first, initial
// settles, then live applies) and cleanup are unit-testable without a DOM.
export function startSnapshotSync(deps: {
  onSnapshot: (handler: (snap: Snapshot) => void) => () => void;
  onEvents: (handler: (batch: EventDTO[]) => void) => () => void;
  onLog: (handler: (log: LogDTO) => void) => () => void;
  getSnapshot: () => Promise<Snapshot>;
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
        if (!cancelled) gate.settle(() => applySnapshot(snap));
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
