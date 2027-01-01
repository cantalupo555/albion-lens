import { beforeEach, describe, expect, it, vi } from "vitest";
import type { EventDTO, LogDTO, Snapshot } from "./api";

type Store = typeof import("./store");

let store: Store;

beforeEach(async () => {
  vi.resetModules();
  store = await import("./store");
});

function snap(partial: Partial<Snapshot>): Snapshot {
  return { ...store.emptySnapshot(), ...partial };
}

function ev(type: string, message: string, data?: EventDTO["data"]): EventDTO {
  return { type, message, timestamp: "2026-12-06T15:04:05Z", data };
}

function fameEvent(gained: number, message = ""): EventDTO {
  return ev("fame", message, {
    fame: { gained, total: gained, all_time: gained, daily: gained },
  });
}

const TS = "2026-12-06T15:04:05Z";

describe("store", () => {
  it("emptySnapshot is the all-zero golden", () => {
    expect(store.emptySnapshot()).toEqual({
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
      session: { fame: 0, silver: 0, respec: 0, respec_silver: 0, kills: 0, deaths: 0, loot: 0 },
      totals: { fame: 0, silver: 0, respec: 0, respec_silver: 0, kills: 0, deaths: 0, loot: 0 },
      totals_since: "",
      today: { fame: 0, silver: 0, respec: 0, respec_silver: 0, kills: 0, deaths: 0, loot: 0 },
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
    });
  });

  it("applySnapshot replaces state and seeds logs exactly once", () => {
    const log: LogDTO = { level: "warning", message: "early", timestamp: TS };
    store.applySnapshot(snap({ player: "Tester", logs: [log] }));
    expect(store.snapshot().player).toBe("Tester");
    expect(store.logs()).toEqual([log]);

    // A second snapshot carrying different logs must not re-seed: the
    // seed-once flag, not content dedupe, guards the buffered logs.
    const later: LogDTO = { level: "info", message: "later", timestamp: TS };
    store.applySnapshot(snap({ player: "Other", logs: [later] }));
    expect(store.snapshot().player).toBe("Other");
    expect(store.logs()).toEqual([log]);
  });

  it("seeds buffered logs ahead of live logs received meanwhile", () => {
    const buffered: LogDTO = { level: "warning", message: "buffered", timestamp: TS };
    const live: LogDTO = { level: "info", message: "live", timestamp: TS };
    store.applyLog(live);
    store.applySnapshot(snap({ logs: [buffered] }));
    expect(store.logs()).toEqual([buffered, live]);
  });

  it("applySnapshot preserves a supplied recent_runs list", () => {
    const run = {
      entered_at: TS,
      exited_at: TS,
      mode: "Solo",
      faction: "",
      tier: -1,
      level: -1,
      status: "Done",
      close_at: TS,
      fame: 1,
      silver: 2,
      respec: 0,
      respec_silver: 0,
      kills: 0,
      deaths: 0,
      loot: 0,
      loot_value: 0,
      loot_unvalued: 0,
      black_market_gain: 0,
      party_loot: null,
      greater: false,
      rarity: "",
      difficulty: "",
      dungeon: "",
      map: "",
      floors: 0,
      party: 0,
      points: [],
      chests: [],
    };
    store.applySnapshot(snap({ recent_runs: [run] }));
    expect(store.snapshot().recent_runs).toEqual([run]);
  });

  it("applySnapshot clears a stale load error on success", () => {
    expect(store.loadError()).toBe("");
    store.setLoadError("boom");
    store.applySnapshot(snap({ player: "Recovered" }));
    expect(store.loadError()).toBe("");
  });

  it("seeds logs from a later nonempty snapshot after an empty one", () => {
    const log: LogDTO = { level: "warning", message: "late-seed", timestamp: TS };
    store.applySnapshot(snap({ player: "First" }));
    expect(store.logs()).toEqual([]);
    store.applySnapshot(snap({ player: "Second", logs: [log] }));
    expect(store.logs()).toEqual([log]);
  });

  it("snapshot gate buffers live snapshots until the initial settles", () => {
    const gate = store.createSnapshotGate();
    const buffered: LogDTO = { level: "warning", message: "buffered", timestamp: TS };
    gate.applyLive(snap({ player: "Live" }));
    gate.applyLive(snap({ player: "LiveLatest" }));
    expect(store.snapshot().player).toBe("");
    gate.settle(() => store.applySnapshot(snap({ player: "Initial", logs: [buffered] })));
    // Buffered live snapshot is dropped on settle: the initial reply was
    // built after it, so the initial state is at least as fresh.
    expect(store.snapshot().player).toBe("Initial");
    expect(store.logs()).toEqual([buffered]);
  });

  it("snapshot gate settle on the reject path keeps the error until the next live snapshot", () => {
    const gate = store.createSnapshotGate();
    gate.applyLive(snap({ player: "Live" }));
    gate.settle(() => store.setLoadError("boom"));
    expect(store.snapshot().player).toBe("");
    expect(store.loadError()).toBe("boom");
    gate.applyLive(snap({ player: "Live" }));
    expect(store.snapshot().player).toBe("Live");
    expect(store.loadError()).toBe("");
  });

  it("startSnapshotSync applies the initial snapshot and unsubscribes on cleanup", async () => {
    let resolveSnap: (snap: Snapshot) => void = () => {};
    const promise = new Promise<Snapshot>((res) => {
      resolveSnap = res;
    });
    const handlers = new Map<string, (arg: never) => void>();
    const offs: string[] = [];
    const cleanup = store.startSnapshotSync({
      onSnapshot: (h) => {
        handlers.set("snapshot", h as never);
        return () => {
          offs.push("snapshot");
        };
      },
      onEvents: (h) => {
        handlers.set("events", h as never);
        return () => {
          offs.push("events");
        };
      },
      onLog: (h) => {
        handlers.set("log", h as never);
        return () => {
          offs.push("log");
        };
      },
      getSnapshot: () => promise,
    });
    const live = handlers.get("snapshot") as unknown as (snap: Snapshot) => void;
    live(snap({ player: "Live" }));
    expect(store.snapshot().player).toBe("");
    resolveSnap(
      snap({
        player: "Initial",
        logs: [{ level: "warning", message: "seeded", timestamp: TS }],
      }),
    );
    await Promise.resolve();
    await Promise.resolve();
    expect(store.snapshot().player).toBe("Initial");
    expect(store.logs().map((l) => l.message)).toEqual(["seeded"]);
    live(snap({ player: "After" }));
    expect(store.snapshot().player).toBe("After");
    const emitEvents = handlers.get("events") as unknown as (batch: EventDTO[]) => void;
    emitEvents([ev("fame", "via-events")]);
    expect(store.events().map((e) => e.message)).toContain("via-events");
    const emitLog = handlers.get("log") as unknown as (log: LogDTO) => void;
    emitLog({ level: "info", message: "via-log", timestamp: TS });
    expect(store.logs().map((l) => l.message)).toContain("via-log");
    cleanup();
    expect(offs).toEqual(["snapshot", "events", "log"]);
  });

  it("startSnapshotSync does not settle after cleanup", async () => {
    let resolveSnap: (snap: Snapshot) => void = () => {};
    const promise = new Promise<Snapshot>((res) => {
      resolveSnap = res;
    });
    const cleanup = store.startSnapshotSync({
      onSnapshot: () => () => {},
      onEvents: () => () => {},
      onLog: () => () => {},
      getSnapshot: () => promise,
    });
    cleanup();
    resolveSnap(snap({ player: "Late" }));
    await Promise.resolve();
    await Promise.resolve();
    expect(store.snapshot().player).toBe("");
    expect(store.loadError()).toBe("");
  });

  it("startSnapshotSync applies live events and logs before settle", async () => {
    const handlers = new Map<string, (arg: never) => void>();
    const cleanup = store.startSnapshotSync({
      onSnapshot: (h) => {
        handlers.set("snapshot", h as never);
        return () => {};
      },
      onEvents: (h) => {
        handlers.set("events", h as never);
        return () => {};
      },
      onLog: (h) => {
        handlers.set("log", h as never);
        return () => {};
      },
      getSnapshot: () => new Promise<Snapshot>(() => {}),
    });
    const emitEvents = handlers.get("events") as unknown as (batch: EventDTO[]) => void;
    const emitLog = handlers.get("log") as unknown as (log: LogDTO) => void;
    emitEvents([ev("fame", "pre-settle-event")]);
    emitLog({ level: "info", message: "pre-settle-log", timestamp: TS });
    expect(store.events().map((e) => e.message)).toEqual(["pre-settle-event"]);
    expect(store.logs().map((l) => l.message)).toEqual(["pre-settle-log"]);
    cleanup();
  });

  it("startSnapshotSync does not settle on rejection after cleanup", async () => {
    let rejectSnap: (err: unknown) => void = () => {};
    const promise = new Promise<Snapshot>((_res, rej) => {
      rejectSnap = rej;
    });
    const cleanup = store.startSnapshotSync({
      onSnapshot: () => () => {},
      onEvents: () => () => {},
      onLog: () => () => {},
      getSnapshot: () => promise,
    });
    cleanup();
    rejectSnap(new Error("late failure"));
    await Promise.resolve();
    await Promise.resolve();
    expect(store.snapshot().player).toBe("");
    expect(store.loadError()).toBe("");
    expect(store.logs()).toEqual([]);
  });

  it("startSnapshotSync retries the initial pull until success", async () => {
    vi.useFakeTimers();
    try {
      let calls = 0;
      const cleanup = store.startSnapshotSync({
        onSnapshot: () => () => {},
        onEvents: () => () => {},
        onLog: () => () => {},
        getSnapshot: async () => {
          calls++;
          if (calls < 3) throw new Error("boom");
          return snap({ player: "Recovered" });
        },
      });
      await vi.advanceTimersByTimeAsync(2000);
      expect(calls).toBe(3);
      expect(store.snapshot().player).toBe("Recovered");
      expect(store.loadError()).toBe("");
      const errorLogs = store
        .logs()
        .filter((l) => l.message.includes("Failed to load initial snapshot"));
      expect(errorLogs).toHaveLength(1);
      expect(errorLogs[0]?.level).toBe("error");
      cleanup();
    } finally {
      vi.useRealTimers();
    }
  });

  it("startSnapshotSync does not pull again after cleanup during retry backoff", async () => {
    vi.useFakeTimers();
    try {
      let calls = 0;
      const cleanup = store.startSnapshotSync({
        onSnapshot: () => () => {},
        onEvents: () => () => {},
        onLog: () => () => {},
        getSnapshot: async () => {
          calls++;
          throw new Error("boom");
        },
      });
      await vi.advanceTimersByTimeAsync(0);
      expect(calls).toBe(1);
      cleanup();
      await vi.advanceTimersByTimeAsync(5000);
      expect(calls).toBe(1);
    } finally {
      vi.useRealTimers();
    }
  });

  it("startSnapshotSync settles on initial rejection and recovers on the next live snapshot", async () => {
    let rejectSnap: (err: unknown) => void = () => {};
    const promise = new Promise<Snapshot>((_res, rej) => {
      rejectSnap = rej;
    });
    const handlers = new Map<string, (arg: never) => void>();
    const cleanup = store.startSnapshotSync({
      onSnapshot: (h) => {
        handlers.set("snapshot", h as never);
        return () => {};
      },
      onEvents: () => () => {},
      onLog: () => () => {},
      getSnapshot: () => promise,
    });
    const live = handlers.get("snapshot") as unknown as (snap: Snapshot) => void;
    live(snap({ player: "Live" }));
    rejectSnap(new Error("boom"));
    await Promise.resolve();
    await Promise.resolve();
    await Promise.resolve();
    expect(store.loadError()).toBe("Failed to load initial snapshot: Error: boom");
    expect(store.snapshot().player).toBe("");
    const errLog = store.logs()[0];
    expect(errLog?.level).toBe("error");
    expect(errLog?.message).toContain("Failed to load initial snapshot");
    expect(Number.isNaN(Date.parse(errLog?.timestamp ?? ""))).toBe(false);
    live(snap({ player: "Recovered" }));
    expect(store.snapshot().player).toBe("Recovered");
    expect(store.loadError()).toBe("");
    cleanup();
  });

  it("snapshot gate applies live snapshots immediately after settle", () => {
    const gate = store.createSnapshotGate();
    gate.settle(() => store.applySnapshot(snap({ player: "Initial" })));
    gate.applyLive(snap({ player: "After" }));
    expect(store.snapshot().player).toBe("After");
  });

  it("snapshot gate settle with nothing buffered applies only the initial", () => {
    const gate = store.createSnapshotGate();
    gate.settle(() => store.applySnapshot(snap({ player: "Initial" })));
    expect(store.snapshot().player).toBe("Initial");
    expect(store.logs()).toEqual([]);
  });

  it("applySnapshot caps seeded-plus-live logs at 1000 keeping newest in order", () => {
    for (let i = 0; i < 750; i++) {
      store.applyLog({ level: "info", message: `live${i}`, timestamp: TS });
    }
    const bufferedLogs: LogDTO[] = Array.from({ length: 750 }, (_, i) => ({
      level: "warning",
      message: `buf${i}`,
      timestamp: TS,
    }));
    store.applySnapshot(snap({ logs: bufferedLogs }));
    const all = store.logs();
    expect(all.length).toBe(1000);
    expect(all[0]?.message).toBe("buf500");
    expect(all[249]?.message).toBe("buf749");
    expect(all[250]?.message).toBe("live0");
    expect(all[all.length - 1]?.message).toBe("live749");
  });

  it("applySnapshot caps seeded logs at 1000 keeping newest", () => {
    const seedLogs: LogDTO[] = Array.from({ length: 1250 }, (_, i) => ({
      level: "info",
      message: `log${i}`,
      timestamp: TS,
    }));
    store.applySnapshot(snap({ logs: seedLogs }));
    const seeded = store.logs();
    expect(seeded.length).toBe(1000);
    expect(seeded[0]?.message).toBe("log250");
    expect(seeded[seeded.length - 1]?.message).toBe("log1249");
  });

  it("applySnapshot normalizes missing arrays", () => {
    const malformed = {
      ...store.emptySnapshot(),
      recent_runs: undefined,
      play_sessions: undefined,
      logs: undefined,
      debug_filter: undefined,
    } as unknown as Snapshot;
    store.applySnapshot(malformed);
    expect(store.snapshot().recent_runs).toEqual([]);
    expect(store.snapshot().play_sessions).toEqual([]);
    expect(store.logs()).toEqual([]);
    expect(store.snapshot().debug_filter).toEqual([]);
    store.applySnapshot({
      ...store.emptySnapshot(),
      play_sessions: null,
      debug_filter: null,
    } as unknown as Snapshot);
    expect(store.snapshot().play_sessions).toEqual([]);
    expect(store.snapshot().debug_filter).toEqual([]);
    store.applySnapshot({
      ...store.emptySnapshot(),
      play_sessions: {},
      debug_filter: {},
    } as unknown as Snapshot);
    expect(store.snapshot().play_sessions).toEqual([]);
    expect(store.snapshot().debug_filter).toEqual([]);
  });

  it("applySnapshot ignores null payloads and non-array fields", () => {
    store.applySnapshot(snap({ player: "Kept" }));
    expect(() => store.applySnapshot(null as unknown as Snapshot)).not.toThrow();
    expect(store.snapshot().player).toBe("Kept");
    expect(() => store.applySnapshot(undefined as unknown as Snapshot)).not.toThrow();
    expect(store.snapshot().player).toBe("Kept");
    const malformed = {
      ...store.emptySnapshot(),
      recent_runs: {},
      logs: null,
    } as unknown as Snapshot;
    store.applySnapshot(malformed);
    expect(store.snapshot().recent_runs).toEqual([]);
    expect(store.logs()).toEqual([]);
  });

  it("applyBatch appends without patching totals for any kind", () => {
    const before = structuredClone(store.snapshot());
    store.applyBatch([
      fameEvent(10),
      ev("silver", "s", {
        silver: { amount: 5, total: 5, daily: 5, counted: true, looted_by: "T", looted_from: "M" },
      }),
      ev("loot", "l", {
        loot: {
          item_name: "Bag",
          unique_name: "T4_BAG",
          quantity: 2,
          looted_by: "T",
          looted_from: "M",
        },
      }),
      ev("kill", "k", { kill: { total_kills: 7 } }),
      ev("death", "d", { death: { victim: "T", killer: "G", total_deaths: 3 } }),
      ev("respec", "r", {
        respec: { gained: 100, paid_silver: 250, total: 100, total_silver: 750, daily: 100 },
      }),
      ev("zone", "z", {
        zone: {
          map_type: "Random Dungeon",
          display: "RD",
          island_name: "",
          cluster_index: "4000",
          previous: "Unknown",
        },
      }),
      ev("debug", "dbg", { debug_name: "Tester" }),
    ]);
    expect(store.events().length).toBe(8);
    expect(store.snapshot()).toEqual(before);
    expect(store.snapshot().totals).toEqual({
      fame: 0,
      silver: 0,
      respec: 0,
      respec_silver: 0,
      kills: 0,
      deaths: 0,
      loot: 0,
    });
    expect(store.snapshot().today).toEqual({
      fame: 0,
      silver: 0,
      respec: 0,
      respec_silver: 0,
      kills: 0,
      deaths: 0,
      loot: 0,
    });
  });

  it("applyBatch caps events at 1000 keeping newest", () => {
    const batch: EventDTO[] = Array.from({ length: 1250 }, (_, i) => fameEvent(i, `m${i}`));
    store.applyBatch(batch);
    const evs = store.events();
    expect(evs.length).toBe(1000);
    expect(evs[evs.length - 1]?.message).toBe("m1249");
    expect(evs[0]?.message).toBe("m250");
  });

  it("applyBatch trims across successive small batches keeping order", () => {
    const first: EventDTO[] = Array.from({ length: 375 }, (_, i) => fameEvent(i, `a${i}`));
    const second: EventDTO[] = Array.from({ length: 375 }, (_, i) => fameEvent(i, `b${i}`));
    const third: EventDTO[] = Array.from({ length: 375 }, (_, i) => fameEvent(i, `c${i}`));
    store.applyBatch(first);
    store.applyBatch(second);
    store.applyBatch(third);
    const evs = store.events();
    expect(evs.length).toBe(1000);
    // Retained window is the newest 1000: a125..a374, b0..b374, c0..c374.
    expect(evs[0]?.message).toBe("a125");
    expect(evs[249]?.message).toBe("a374");
    expect(evs[250]?.message).toBe("b0");
    expect(evs[624]?.message).toBe("b374");
    expect(evs[625]?.message).toBe("c0");
    expect(evs[evs.length - 1]?.message).toBe("c374");
  });

  it("applyBatch at exactly 1000 after existing events keeps only the new batch", () => {
    store.applyBatch(Array.from({ length: 10 }, (_, i) => fameEvent(i, `p${i}`)));
    store.applyBatch(Array.from({ length: 1000 }, (_, i) => fameEvent(i, `q${i}`)));
    const evs = store.events();
    expect(evs.length).toBe(1000);
    expect(evs[0]?.message).toBe("q0");
    expect(evs[evs.length - 1]?.message).toBe("q999");
  });

  it("applyBatch ignores empty and non-array batches", () => {
    store.applyBatch([ev("info", "kept")]);
    expect(() => store.applyBatch([])).not.toThrow();
    expect(() => store.applyBatch(null as unknown as EventDTO[])).not.toThrow();
    expect(() => store.applyBatch(undefined as unknown as EventDTO[])).not.toThrow();
    expect(() => store.applyBatch("x" as unknown as EventDTO[])).not.toThrow();
    expect(() => store.applyBatch({ length: 1 } as unknown as EventDTO[])).not.toThrow();
    expect(store.events().map((e) => e.message)).toEqual(["kept"]);
  });

  it("applyBatch at 999 after existing events keeps the previous tail", () => {
    store.applyBatch(Array.from({ length: 10 }, (_, i) => fameEvent(i, `p${i}`)));
    store.applyBatch(Array.from({ length: 999 }, (_, i) => fameEvent(i, `q${i}`)));
    const evs = store.events();
    expect(evs.length).toBe(1000);
    expect(evs[0]?.message).toBe("p9");
    expect(evs[1]?.message).toBe("q0");
    expect(evs[evs.length - 1]?.message).toBe("q998");
  });

  it("applyLog appends and caps at 1000 keeping newest", () => {
    for (let i = 0; i < 1250; i++) {
      store.applyLog({ level: "info", message: `log${i}`, timestamp: TS });
    }
    const all = store.logs();
    expect(all.length).toBe(1000);
    expect(all[0]?.message).toBe("log250");
    expect(all[all.length - 1]?.message).toBe("log1249");
    const before = store.logs();
    store.applyLog(null as unknown as LogDTO);
    store.applyLog(undefined as unknown as LogDTO);
    expect(store.logs()).toEqual(before);
  });

  it("activeView defaults to dashboard and switches views", () => {
    expect(store.activeView()).toBe("dashboard");
    store.setActiveView("eventlog");
    expect(store.activeView()).toBe("eventlog");
    store.setActiveView("settings");
    expect(store.activeView()).toBe("settings");
    store.setActiveView("dashboard");
    expect(store.activeView()).toBe("dashboard");
  });

  it("clearEvents empties events and keeps logs", () => {
    store.applyBatch([ev("info", "evt-kept-check")]);
    store.applyLog({ level: "info", message: "log-kept", timestamp: TS });
    store.clearEvents();
    expect(store.events()).toEqual([]);
    expect(store.logs().map((l) => l.message)).toEqual(["log-kept"]);
  });

  it("clearLogs before settle cancels the buffered-log seed", () => {
    store.clearLogs();
    store.applySnapshot(
      snap({
        logs: [{ level: "warning", message: "buffered", timestamp: TS }],
      }),
    );
    expect(store.logs()).toEqual([]);
  });

  it("createPendingToggle shares one pending flag across instances", () => {
    const first = store.createPendingToggle();
    const second = store.createPendingToggle();
    expect(first.begin()).toBe(true);
    expect(second.begin()).toBe(false);
    expect(second.pending()).toBe(true);
    first.finish();
    expect(second.pending()).toBe(false);
    expect(second.begin()).toBe(true);
    second.finish();
  });

  it("startSnapshotSync skips persisted apply while a toggle is pending", async () => {
    const toggle = store.createPendingToggle();
    expect(toggle.begin()).toBe(true);
    const setDebugCalls: boolean[] = [];
    const cleanup = store.startSnapshotSync({
      onSnapshot: () => () => {},
      onEvents: () => () => {},
      onLog: () => () => {},
      getSnapshot: async () => snap({ player: "Tester", debug: false }),
      setDebug: async (b: boolean) => {
        setDebugCalls.push(b);
      },
      loadDebugPreference: () => true,
    });
    for (let i = 0; i < 20; i++) {
      await Promise.resolve();
    }
    expect(setDebugCalls).toEqual([]);
    toggle.finish();
    cleanup();
  });

  it("clearLogs empties logs and keeps events", () => {
    store.applyBatch([ev("info", "evt-kept")]);
    store.applyLog({ level: "info", message: "log-gone", timestamp: TS });
    store.clearLogs();
    expect(store.logs()).toEqual([]);
    expect(store.events().map((e) => e.message)).toEqual(["evt-kept"]);
  });

  it("createViewShortcutHandler activates only mapped unmodified keys", () => {
    const activated: string[] = [];
    const handler = store.createViewShortcutHandler({
      activate: (view) => activated.push(view),
    });
    handler({ key: "4" });
    handler({ key: "6" });
    handler({ key: "2", ctrlKey: true });
    handler({ key: "x" });
    handler({ key: "2", target: { tagName: "INPUT" } });
    expect(activated).toEqual(["zone", "debugfilter"]);
  });

  it("registerViewShortcuts registers keydown, activates and focuses, removes on cleanup", () => {
    const activated: string[] = [];
    const focused: string[] = [];
    const removed: string[] = [];
    let captured:
      | ((event: {
          key: string;
          ctrlKey?: boolean;
          metaKey?: boolean;
          altKey?: boolean;
          target?: unknown;
        }) => void)
      | undefined;
    const cleanup = store.registerViewShortcuts({
      target: {
        addEventListener: (type, handler) => {
          expect(type).toBe("keydown");
          captured = handler;
        },
        removeEventListener: (type, handler) => {
          removed.push(type);
          expect(handler).toBe(captured);
        },
      },
      querySelector: (sel) => ({
        focus: () => {
          focused.push(sel);
        },
      }),
      setActiveView: (view) => activated.push(view),
    });
    expect(captured).toBeTypeOf("function");
    captured?.({ key: "2" });
    expect(activated).toEqual(["eventlog"]);
    expect(focused).toEqual(['button[data-view="eventlog"]']);
    captured?.({ key: "3", ctrlKey: true });
    expect(activated).toEqual(["eventlog"]);
    captured?.({ key: "4" });
    expect(activated).toEqual(["eventlog", "zone"]);
    expect(focused).toEqual(['button[data-view="eventlog"]', 'button[data-view="zone"]']);
    cleanup();
    expect(removed).toEqual(["keydown"]);
  });

  it("registerViewShortcuts tolerates null and focus-less query results", () => {
    const activated: string[] = [];
    let captured:
      | ((event: {
          key: string;
          ctrlKey?: boolean;
          metaKey?: boolean;
          altKey?: boolean;
          target?: unknown;
        }) => void)
      | undefined;
    for (const querySelector of [() => null, () => ({})]) {
      const cleanup = store.registerViewShortcuts({
        target: {
          addEventListener: (_type, handler) => {
            captured = handler;
          },
          removeEventListener: () => {},
        },
        querySelector,
        setActiveView: (view) => activated.push(view),
      });
      expect(captured).toBeTypeOf("function");
      captured?.({ key: "5" });
      cleanup();
    }
    expect(activated).toEqual(["dungeons", "dungeons"]);
  });

  it("viewKeyAction maps the digits and ignores modifiers and form fields", () => {
    expect(store.viewKeyAction({ key: "1" })).toBe("dashboard");
    expect(store.viewKeyAction({ key: "2" })).toBe("eventlog");
    expect(store.viewKeyAction({ key: "3" })).toBe("settings");
    expect(store.viewKeyAction({ key: "4" })).toBe("zone");
    expect(store.viewKeyAction({ key: "5" })).toBe("dungeons");
    expect(store.viewKeyAction({ key: "6" })).toBe("debugfilter");
    expect(store.viewKeyAction({ key: "7" })).toBe("sessions");
    expect(store.viewKeyAction({ key: "8" })).toBe("progress");
    expect(store.viewKeyAction({ key: "9" })).toBe("gathering");
    expect(store.viewKeyAction({ key: "0" })).toBe("loot");
    expect(store.viewKeyAction({ key: "d" })).toBe("damage");
    expect(store.viewKeyAction({ key: "D" })).toBe("damage"); // with Caps Lock
    expect(store.viewKeyAction({ key: "p" })).toBe("party");
    expect(store.viewKeyAction({ key: "P" })).toBe("party");
    expect(store.viewKeyAction({ key: "m" })).toBe("market");
    expect(store.viewKeyAction({ key: "M" })).toBe("market");
    expect(store.viewKeyAction({ key: "d", ctrlKey: true })).toBeUndefined();
    expect(store.viewKeyAction({ key: "d", target: { tagName: "INPUT" } })).toBeUndefined();
    expect(store.viewKeyAction({ key: "a" })).toBeUndefined();
    expect(store.viewKeyAction({ key: "2", ctrlKey: true })).toBeUndefined();
    expect(store.viewKeyAction({ key: "2", metaKey: true })).toBeUndefined();
    expect(store.viewKeyAction({ key: "2", altKey: true })).toBeUndefined();
    expect(store.viewKeyAction({ key: "2", target: { tagName: "INPUT" } })).toBeUndefined();
    expect(store.viewKeyAction({ key: "2", target: { tagName: "TEXTAREA" } })).toBeUndefined();
    expect(store.viewKeyAction({ key: "2", target: { tagName: "SELECT" } })).toBeUndefined();
    expect(store.viewKeyAction({ key: "2", target: { isContentEditable: true } })).toBeUndefined();
    expect(store.viewKeyAction({ key: "2", target: { tagName: "DIV" } })).toBe("eventlog");
    expect(store.viewKeyAction({ key: "2", target: null })).toBe("eventlog");
  });

  it("createStartSessionHandler ignores clicks while pending and recovers", async () => {
    const errors: string[] = [];
    const pending = store.createPendingToggle();
    let calls = 0;
    let settle: { resolve: () => void; reject: (err: Error) => void } | undefined;
    const start = store.createStartSessionHandler({
      begin: () => pending.begin(),
      finish: () => pending.finish(),
      startPlaySession: () => {
        calls++;
        return new Promise<void>((resolve, reject) => {
          settle = { resolve, reject };
        });
      },
      onError: (message) => errors.push(message),
    });
    const first = start();
    await start();
    await start(); // the ignored click must not clear the pending state
    expect(calls).toBe(1);
    settle?.reject(new Error("boom"));
    await first;
    expect(errors).toEqual(["", "Could not start a new session: Error: boom"]);
    expect(store.logs().map((l) => [l.level, l.message])).toEqual([
      ["error", "Could not start a new session: Error: boom"],
    ]);
    expect(Number.isNaN(Date.parse(store.logs()[0].timestamp))).toBe(false);
    const second = start();
    expect(calls).toBe(2);
    settle?.resolve();
    await second;
    expect(errors.slice(2)).toEqual([""]);
    expect(pending.begin()).toBe(true);
    pending.finish();
  });

  it("applyDebugToggle saves only after setDebug resolves and routes errors", async () => {
    const forwarded: boolean[] = [];
    const saved: boolean[] = [];
    const errors: string[] = [];
    await store.applyDebugToggle(true, {
      setDebug: async (b) => {
        forwarded.push(b);
      },
      saveDebugPreference: (b) => saved.push(b),
      onError: (m) => errors.push(m),
    });
    expect(forwarded).toEqual([true]);
    expect(saved).toEqual([true]);
    expect(errors).toEqual([""]);
    const forwardedFalse: boolean[] = [];
    const savedFalse: boolean[] = [];
    const errorsFalse: string[] = [];
    await store.applyDebugToggle(false, {
      setDebug: async (b) => {
        forwardedFalse.push(b);
      },
      saveDebugPreference: (b) => savedFalse.push(b),
      onError: (m) => errorsFalse.push(m),
    });
    expect(forwardedFalse).toEqual([false]);
    expect(savedFalse).toEqual([false]);
    expect(errorsFalse).toEqual([""]);
    const saved2: boolean[] = [];
    const errors2: string[] = [];
    await store.applyDebugToggle(false, {
      setDebug: async () => {
        throw new Error("boom");
      },
      saveDebugPreference: (b) => saved2.push(b),
      onError: (m) => errors2.push(m),
    });
    expect(saved2).toEqual([]);
    expect(errors2).toEqual(["Failed to update debug setting: Error: boom"]);
    expect(store.logs().map((l) => [l.level, l.message])).toEqual([
      ["error", "Failed to update debug setting: Error: boom"],
    ]);
    const errTs = store.logs()[0]?.timestamp ?? "";
    expect(errTs).not.toBe("");
    expect(Number.isNaN(Date.parse(errTs))).toBe(false);
  });

  it("startSnapshotSync re-applies a differing persisted debug preference on settle", async () => {
    const setDebugCalls: boolean[] = [];
    const cleanup = store.startSnapshotSync({
      onSnapshot: () => () => {},
      onEvents: () => () => {},
      onLog: () => () => {},
      getSnapshot: async () => snap({ player: "Tester", debug: false }),
      setDebug: async (b: boolean) => {
        setDebugCalls.push(b);
      },
      loadDebugPreference: () => true,
    });
    for (let i = 0; i < 20 && setDebugCalls.length === 0; i++) {
      await Promise.resolve();
    }
    expect(setDebugCalls).toEqual([true]);
    cleanup();
  });

  it("startSnapshotSync does not re-apply when persisted matches or is absent", async () => {
    const flushUntil = async (calls: boolean[]) => {
      for (let i = 0; i < 20; i++) {
        await Promise.resolve();
      }
      return calls;
    };
    const callsMatch: boolean[] = [];
    const cleanupMatch = store.startSnapshotSync({
      onSnapshot: () => () => {},
      onEvents: () => () => {},
      onLog: () => () => {},
      getSnapshot: async () => snap({ player: "Tester", debug: true }),
      setDebug: async (b: boolean) => {
        callsMatch.push(b);
      },
      loadDebugPreference: () => true,
    });
    await flushUntil(callsMatch);
    expect(callsMatch).toEqual([]);
    cleanupMatch();
    const callsAbsent: boolean[] = [];
    const cleanupAbsent = store.startSnapshotSync({
      onSnapshot: () => () => {},
      onEvents: () => () => {},
      onLog: () => () => {},
      getSnapshot: async () => snap({ player: "Tester", debug: false }),
      setDebug: async (b: boolean) => {
        callsAbsent.push(b);
      },
      loadDebugPreference: () => undefined,
    });
    await flushUntil(callsAbsent);
    expect(callsAbsent).toEqual([]);
    cleanupAbsent();
  });

  it("startSnapshotSync applies persisted debug only on success settle, never on failure or throwing loader", async () => {
    vi.useFakeTimers();
    try {
      const setDebugCalls: boolean[] = [];
      let calls = 0;
      const cleanup = store.startSnapshotSync({
        onSnapshot: () => () => {},
        onEvents: () => () => {},
        onLog: () => () => {},
        getSnapshot: async () => {
          calls++;
          if (calls < 2) throw new Error("boom");
          return snap({ player: "Tester", debug: false });
        },
        setDebug: async (b: boolean) => {
          setDebugCalls.push(b);
        },
        loadDebugPreference: () => true,
      });
      await vi.advanceTimersByTimeAsync(0);
      expect(setDebugCalls).toEqual([]);
      await vi.advanceTimersByTimeAsync(1000);
      expect(setDebugCalls).toEqual([true]);
      cleanup();
    } finally {
      vi.useRealTimers();
    }
    const setDebugCalls2: boolean[] = [];
    let snapCalls2 = 0;
    const cleanup2 = store.startSnapshotSync({
      onSnapshot: () => () => {},
      onEvents: () => () => {},
      onLog: () => () => {},
      getSnapshot: async () => {
        snapCalls2++;
        return snap({ player: "Recovered2", debug: false });
      },
      setDebug: async (b: boolean) => {
        setDebugCalls2.push(b);
      },
      loadDebugPreference: () => {
        throw new Error("storage down");
      },
    });
    for (let i = 0; i < 20; i++) {
      await Promise.resolve();
    }
    expect(setDebugCalls2).toEqual([]);
    expect(store.snapshot().player).toBe("Recovered2");
    expect(store.loadError()).toBe("");
    expect(snapCalls2).toBe(1);
    cleanup2();
  });

  it("startSnapshotSync settled apply survives a rejecting setDebug", async () => {
    let attempts = 0;
    const cleanup = store.startSnapshotSync({
      onSnapshot: () => () => {},
      onEvents: () => () => {},
      onLog: () => () => {},
      getSnapshot: async () => snap({ player: "Tester", debug: false }),
      setDebug: async () => {
        attempts++;
        throw new Error("bridge down");
      },
      loadDebugPreference: () => true,
    });
    for (let i = 0; i < 20; i++) {
      await Promise.resolve();
    }
    expect(attempts).toBe(1);
    expect(store.snapshot().player).toBe("Tester");
    expect(store.loadError()).toBe("");
    cleanup();
  });

  it("startSnapshotSync does not apply persisted debug after cleanup before settle", async () => {
    const slot: { resolve: ((s: Snapshot) => void) | null } = { resolve: null };
    const pending = new Promise<Snapshot>((res) => {
      slot.resolve = res;
    });
    const setDebugCalls: boolean[] = [];
    const cleanup = store.startSnapshotSync({
      onSnapshot: () => () => {},
      onEvents: () => () => {},
      onLog: () => () => {},
      getSnapshot: () => pending,
      setDebug: async (b: boolean) => {
        setDebugCalls.push(b);
      },
      loadDebugPreference: () => true,
    });
    cleanup();
    slot.resolve?.(snap({ player: "Tester", debug: false }));
    for (let i = 0; i < 20; i++) {
      await Promise.resolve();
    }
    expect(setDebugCalls).toEqual([]);
  });

  it("createPendingToggle admits one toggle at a time and re-admits after finish", () => {
    const toggle = store.createPendingToggle();
    expect(toggle.pending()).toBe(false);
    expect(toggle.begin()).toBe(true);
    expect(toggle.pending()).toBe(true);
    expect(toggle.begin()).toBe(false);
    toggle.finish();
    expect(toggle.pending()).toBe(false);
    expect(toggle.begin()).toBe(true);
    toggle.finish();
  });

  it("toggleRevertValue reverts only when an error was left", () => {
    expect(store.toggleRevertValue("", true)).toBeUndefined();
    expect(store.toggleRevertValue("", false)).toBeUndefined();
    expect(store.toggleRevertValue("boom", true)).toBe(true);
    expect(store.toggleRevertValue("boom", false)).toBe(false);
  });

  it("applyDebugHiddenToggle forwards code+hidden and mirrors rejections to diagnostics", async () => {
    const forwarded: [number, boolean][] = [];
    const errors: string[] = [];
    const deps = {
      setDebugHidden: async (code: number, hidden: boolean) => {
        forwarded.push([code, hidden]);
      },
      onError: (m: string) => errors.push(m),
    };
    await store.applyDebugHiddenToggle(3, true, deps);
    await store.applyDebugHiddenToggle(231, false, deps);
    expect(forwarded).toEqual([
      [3, true],
      [231, false],
    ]);
    expect(errors).toEqual(["", ""]);
    await store.applyDebugHiddenToggle(1, false, {
      setDebugHidden: async () => {
        throw new Error("bridge down");
      },
      onError: (m) => errors.push(m),
    });
    expect(errors).toEqual([
      "",
      "",
      "Failed to update debug filter for code 1: Error: bridge down",
    ]);
    expect(store.logs().map((l) => [l.level, l.message])).toEqual([
      ["error", "Failed to update debug filter for code 1: Error: bridge down"],
    ]);
    await store.applyDebugHiddenToggle(231, true, {
      setDebugHidden: async () => {
        throw new Error("bridge down");
      },
      onError: (m) => errors.push(m),
    });
    expect(errors[errors.length - 1]).toContain("for code 231");
    const hiddenErrTs = store.logs()[0]?.timestamp ?? "";
    expect(hiddenErrTs).not.toBe("");
    expect(Number.isNaN(Date.parse(hiddenErrTs))).toBe(false);
  });

  it("debugCodeRevertValue restores the snapshot hidden flag only on error", () => {
    expect(store.debugCodeRevertValue("", true)).toBeUndefined();
    expect(store.debugCodeRevertValue("boom", true)).toBe(true);
    expect(store.debugCodeRevertValue("boom", false)).toBe(false);
    expect(store.debugCodeRevertValue("", false)).toBeUndefined();
  });

  it("runDebugFilterToggle forwards, guards, reverts and attributes failures", async () => {
    const makeDeps = (opts: { beginOk: boolean; fail: boolean }) => {
      const calls = {
        forwarded: [] as [number, boolean][],
        finished: 0,
        failed: [] as (number | undefined)[],
        checked: [] as boolean[],
        error: "stale",
      };
      return {
        calls,
        deps: {
          begin: () => opts.beginOk,
          finish: () => {
            calls.finished += 1;
          },
          setDebugHidden: async (code: number, hidden: boolean) => {
            calls.forwarded.push([code, hidden]);
            if (opts.fail) {
              throw new Error("bridge down");
            }
          },
          onError: (m: string) => {
            calls.error = m;
          },
          getError: () => calls.error,
          setFailedCode: (code: number | undefined) => {
            calls.failed.push(code);
          },
          setChecked: (checked: boolean) => {
            calls.checked.push(checked);
          },
        },
      };
    };

    // Success: checked=false forwards hidden=true, no revert, pending finished
    // only after the publish resolves (finish ordering pinned with a gate).
    const ok = makeDeps({ beginOk: true, fail: false });
    let release: () => void = () => {};
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    ok.deps.setDebugHidden = async (code: number, hidden: boolean) => {
      ok.calls.forwarded.push([code, hidden]);
      await gate;
    };
    const pendingOk = store.runDebugFilterToggle(
      { code: 1, checked: false, hidden: false },
      ok.deps,
    );
    expect(ok.calls.forwarded).toEqual([[1, true]]);
    expect(ok.calls.error).toBe("");
    expect(ok.calls.failed).toEqual([undefined]);
    expect(ok.calls.finished).toBe(0);
    release();
    await pendingOk;
    expect(ok.calls.error).toBe("");
    expect(ok.calls.failed).toEqual([undefined]);
    expect(ok.calls.finished).toBe(1);
    expect(ok.calls.checked).toEqual([]);

    // Guard: begin() refuses -> revert to snapshot checked state, no publish.
    const guard = makeDeps({ beginOk: false, fail: false });
    await store.runDebugFilterToggle({ code: 1, checked: true, hidden: true }, guard.deps);
    expect(guard.calls.forwarded).toEqual([]);
    expect(guard.calls.finished).toBe(0);
    expect(guard.calls.checked).toEqual([false]);
    // Guard path leaves error/failed attribution untouched.
    expect(guard.calls.error).toBe("stale");
    expect(guard.calls.failed).toEqual([]);

    // Failure: checked=false (user hid the code) but snapshot hidden=false,
    // so the revert must restore checked=true — distinct from args.checked.
    const bad = makeDeps({ beginOk: true, fail: true });
    await store.runDebugFilterToggle({ code: 231, checked: false, hidden: false }, bad.deps);
    expect(bad.calls.forwarded).toEqual([[231, true]]);
    expect(bad.calls.error).toContain("for code 231");
    expect(bad.calls.failed).toEqual([undefined, 231]);
    expect(bad.calls.finished).toBe(1);
    expect(bad.calls.checked).toEqual([true]);

    // Divergent checked!=hidden (rapid re-toggle on a stale snapshot):
    // forwarding must use !checked, guard/failure reverts must use !hidden.
    const divOk = makeDeps({ beginOk: true, fail: false });
    await store.runDebugFilterToggle({ code: 7, checked: true, hidden: false }, divOk.deps);
    expect(divOk.calls.forwarded).toEqual([[7, false]]);
    expect(divOk.calls.checked).toEqual([]);

    const divGuard = makeDeps({ beginOk: false, fail: false });
    await store.runDebugFilterToggle({ code: 7, checked: false, hidden: true }, divGuard.deps);
    expect(divGuard.calls.forwarded).toEqual([]);
    expect(divGuard.calls.checked).toEqual([false]);

    const divBad = makeDeps({ beginOk: true, fail: true });
    await store.runDebugFilterToggle({ code: 7, checked: true, hidden: false }, divBad.deps);
    expect(divBad.calls.forwarded).toEqual([[7, false]]);
    expect(divBad.calls.failed).toEqual([undefined, 7]);
    expect(divBad.calls.checked).toEqual([true]);

    // Failure with snapshot hidden=true: revert writes checked=false.
    const hiddenBad = makeDeps({ beginOk: true, fail: true });
    await store.runDebugFilterToggle({ code: 5, checked: true, hidden: true }, hiddenBad.deps);
    expect(hiddenBad.calls.forwarded).toEqual([[5, false]]);
    expect(hiddenBad.calls.failed).toEqual([undefined, 5]);
    expect(hiddenBad.calls.checked).toEqual([false]);
  });

  it("debugFilterRowFailed attributes only the failed row", () => {
    expect(store.debugFilterRowFailed(231, 231)).toBe(true);
    expect(store.debugFilterRowFailed(231, 1)).toBe(false);
    expect(store.debugFilterRowFailed(undefined, 231)).toBe(false);
  });

  it("createDebugFilterChangeHandler drives the toggle through the event target", async () => {
    const makeHandler = (opts: { beginOk: boolean; fail: boolean }) => {
      const calls = {
        forwarded: [] as [number, boolean][],
        finished: 0,
        failed: [] as (number | undefined)[],
        error: "stale",
      };
      const handler = store.createDebugFilterChangeHandler({
        begin: () => opts.beginOk,
        finish: () => {
          calls.finished += 1;
        },
        setDebugHidden: async (code: number, hidden: boolean) => {
          calls.forwarded.push([code, hidden]);
          if (opts.fail) {
            throw new Error("bridge down");
          }
        },
        onError: (m: string) => {
          calls.error = m;
        },
        getError: () => calls.error,
        setFailedCode: (code: number | undefined) => {
          calls.failed.push(code);
        },
      });
      return { calls, handler };
    };

    // Success: target checked=false forwards hidden=true, no revert write.
    const ok = makeHandler({ beginOk: true, fail: false });
    const okTarget = { checked: false };
    await ok.handler(() => ({ code: 1, hidden: false }))({ currentTarget: okTarget });
    expect(ok.calls.forwarded).toEqual([[1, true]]);
    expect(okTarget.checked).toBe(false);
    expect(ok.calls.error).toBe("");
    expect(ok.calls.finished).toBe(1);

    // Guard: pending toggle refuses -> target restored to snapshot state.
    const guard = makeHandler({ beginOk: false, fail: false });
    const guardTarget = { checked: true };
    await guard.handler(() => ({ code: 1, hidden: true }))({ currentTarget: guardTarget });
    expect(guard.calls.forwarded).toEqual([]);
    expect(guardTarget.checked).toBe(false);

    // Failure: row attributed and the actual target object reverted.
    const bad = makeHandler({ beginOk: true, fail: true });
    const badTarget = { checked: false };
    await bad.handler(() => ({ code: 231, hidden: false }))({ currentTarget: badTarget });
    expect(bad.calls.forwarded).toEqual([[231, true]]);
    expect(bad.calls.error).toContain("for code 231");
    expect(bad.calls.failed).toEqual([undefined, 231]);
    expect(badTarget.checked).toBe(true);

    // Entry is read at event time, not captured at handler creation:
    // a snapshot update between binding and change must win.
    const late = makeHandler({ beginOk: true, fail: false });
    let current = { code: 1, hidden: false };
    const lateHandler = late.handler(() => current);
    current = { code: 231, hidden: true };
    await lateHandler({ currentTarget: { checked: false } });
    expect(late.calls.forwarded).toEqual([[231, true]]);

    // Divergent guard: checked=true, hidden=false; revert writes !hidden.
    const divGuard = makeHandler({ beginOk: false, fail: false });
    const divGuardTarget = { checked: true };
    await divGuard.handler(() => ({ code: 9, hidden: false }))({
      currentTarget: divGuardTarget,
    });
    expect(divGuard.calls.forwarded).toEqual([]);
    expect(divGuardTarget.checked).toBe(true);

    // Divergent failure: checked=true forwards !checked=false; revert
    // writes !hidden=true (mutant hidden=checked would write false).
    const divBad = makeHandler({ beginOk: true, fail: true });
    const divBadTarget = { checked: true };
    await divBad.handler(() => ({ code: 231, hidden: false }))({ currentTarget: divBadTarget });
    expect(divBad.calls.forwarded).toEqual([[231, false]]);
    expect(divBad.calls.failed).toEqual([undefined, 231]);
    expect(divBadTarget.checked).toBe(true);

    // currentTarget is captured synchronously at dispatch: nulling it
    // afterwards (as the DOM does) must not break the deferred revert.
    const capTarget = { checked: true };
    let releaseCap: () => void = () => {};
    const capGate = new Promise<void>((resolve) => {
      releaseCap = resolve;
    });
    let capError = "stale";
    const capFailed: (number | undefined)[] = [];
    const capHandler = store.createDebugFilterChangeHandler({
      begin: () => true,
      finish: () => {},
      setDebugHidden: async () => {
        await capGate;
        throw new Error("bridge down");
      },
      onError: (m: string) => {
        capError = m;
      },
      getError: () => capError,
      setFailedCode: (code: number | undefined) => {
        capFailed.push(code);
      },
    });
    const capEvent: { currentTarget: { checked: boolean } | null } = { currentTarget: capTarget };
    const capPromise = capHandler(() => ({ code: 42, hidden: true }))(capEvent as never);
    capEvent.currentTarget = null;
    releaseCap();
    await capPromise;
    expect(capTarget.checked).toBe(false);
    expect(capFailed).toEqual([undefined, 42]);
  });

  it("createZoneElapsed derives elapsed from the entered-at stamp", () => {
    const nowSpy = vi.spyOn(Date, "now").mockReturnValue(Date.parse("2026-12-06T15:11:05Z"));
    try {
      expect(store.createZoneElapsed()()).toBe("\u2014");
      store.applyBatch([
        ev("zone", "", {
          zone: {
            map_type: "Random Dungeon",
            display: "Sunken Catacombs",
            island_name: "",
            cluster_index: "4000",
            previous: "",
          },
          timestamp: TS,
        } as never),
        {
          type: "zone",
          message: "",
          timestamp: "2026-12-06T15:09:05Z",
          data: {
            zone: {
              map_type: "Random Dungeon",
              display: "Hell Gate",
              island_name: "",
              cluster_index: "4000",
              previous: "",
            },
          },
        },
      ]);
      expect(store.zoneEnteredAt()).toBe("2026-12-06T15:09:05Z");
      // From the newest entry (15:09:05), not the oldest history row.
      expect(store.createZoneElapsed()()).toBe("2m 0s");
      // Source is the entered-at stamp, not zoneHistory()[0]: clearing
      // the history must not freeze or reset the elapsed label.
      store.clearZoneHistory();
      expect(store.zoneHistory()).toEqual([]);
      expect(store.createZoneElapsed()()).toBe("2m 0s");
    } finally {
      nowSpy.mockRestore();
    }
  });

  it("createZoneClearHandler empties the zone history on click", () => {
    store.applyBatch([
      {
        type: "zone",
        message: "",
        timestamp: TS,
        data: {
          zone: {
            map_type: "Random Dungeon",
            display: "Hell Gate",
            island_name: "",
            cluster_index: "4000",
            previous: "",
          },
        },
      },
    ]);
    expect(store.zoneHistory()).toHaveLength(1);
    store.createZoneClearHandler(store.clearZoneHistory)();
    expect(store.zoneHistory()).toEqual([]);
  });

  it("zone derivation appends from zone events only and stamps enteredAt", () => {
    store.applyBatch([ev("fame", "not-zone")]);
    expect(store.zoneHistory()).toEqual([]);
    expect(store.zoneEnteredAt()).toBeUndefined();
    store.applySnapshot(
      snap({
        zone: {
          display: "Elms",
          map_type: "Unknown",
          cluster_index: "0000",
          island_name: "",
          has_dungeon_info: false,
        },
      }),
    );
    expect(store.zoneHistory()).toEqual([]);
    expect(store.zoneEnteredAt()).toBeUndefined();
    store.applyBatch([
      ev("zone", "", {
        zone: {
          map_type: "Random Dungeon",
          display: "Sunken Catacombs",
          island_name: "",
          cluster_index: "4000",
          previous: "Unknown",
        },
      }),
    ]);
    expect(store.zoneHistory()).toEqual([{ display: "Sunken Catacombs", timestamp: TS }]);
    expect(store.zoneEnteredAt()).toBe(TS);
    store.applyBatch([
      ev("zone", "", {
        zone: {
          map_type: "Hell Gate",
          display: "",
          island_name: "",
          cluster_index: "",
          previous: "Random Dungeon",
        },
      }),
    ]);
    expect(store.zoneHistory()).toEqual([
      { display: "Sunken Catacombs", timestamp: TS },
      { display: "Hell Gate", timestamp: TS },
    ]);
    store.clearZoneHistory();
    expect(store.zoneHistory()).toEqual([]);
    expect(store.zoneEnteredAt()).toBe(TS);
  });

  it("zone derivation gates on type+data and falls back display tiers", () => {
    // Non-zone type carrying zone data must not seed history.
    store.applyBatch([
      ev("info", "sneaky", {
        zone: {
          map_type: "Hell Gate",
          display: "Sneaky",
          island_name: "",
          cluster_index: "",
          previous: "",
        },
      }),
    ]);
    // Zone type without data.zone must not seed either.
    store.applyBatch([ev("zone", "no-data")]);
    expect(store.zoneHistory()).toEqual([]);
    expect(store.zoneEnteredAt()).toBeUndefined();
    // Cluster-only fallback, then all-empty fallback.
    store.applyBatch([
      ev("zone", "", {
        zone: { map_type: "", display: "", island_name: "", cluster_index: "4000", previous: "" },
      }),
    ]);
    store.applyBatch([
      ev("zone", "", {
        zone: { map_type: "", display: "", island_name: "", cluster_index: "", previous: "" },
      }),
    ]);
    // Precedence: map_type beats cluster_index when display is empty.
    store.applyBatch([
      ev("zone", "", {
        zone: {
          map_type: "Hell Gate",
          display: "",
          island_name: "",
          cluster_index: "4000",
          previous: "",
        },
      }),
    ]);
    expect(store.zoneHistory()).toEqual([
      { display: "4000", timestamp: TS },
      { display: "Unknown", timestamp: TS },
      { display: "Hell Gate", timestamp: TS },
    ]);
  });

  it("zone derivation stamps enteredAt from each event timestamp", () => {
    const zoneAt = (display: string, timestamp: string) => ({
      type: "zone",
      message: "",
      timestamp,
      data: {
        zone: { map_type: "Unknown", display, island_name: "", cluster_index: "", previous: "" },
      },
    });
    store.applyBatch([zoneAt("First", "2026-12-06T15:00:00Z")]);
    expect(store.zoneEnteredAt()).toBe("2026-12-06T15:00:00Z");
    store.applyBatch([zoneAt("Second", "2026-12-06T16:30:00Z")]);
    expect(store.zoneEnteredAt()).toBe("2026-12-06T16:30:00Z");
    expect(store.zoneHistory()).toEqual([
      { display: "First", timestamp: "2026-12-06T15:00:00Z" },
      { display: "Second", timestamp: "2026-12-06T16:30:00Z" },
    ]);
  });

  it("zone derivation processes every zone event in a mixed batch", () => {
    store.applyBatch([
      ev("zone", "", {
        zone: {
          map_type: "Unknown",
          display: "BatchOne",
          island_name: "",
          cluster_index: "",
          previous: "",
        },
      }),
      ev("info", "noise"),
      {
        type: "zone",
        message: "",
        timestamp: "2026-12-06T16:00:00Z",
        data: {
          zone: {
            map_type: "Unknown",
            display: "BatchTwo",
            island_name: "",
            cluster_index: "",
            previous: "",
          },
        },
      },
    ]);
    expect(store.zoneHistory()).toEqual([
      { display: "BatchOne", timestamp: TS },
      { display: "BatchTwo", timestamp: "2026-12-06T16:00:00Z" },
    ]);
    expect(store.zoneEnteredAt()).toBe("2026-12-06T16:00:00Z");
  });

  it("zone history caps at the newest 500 transitions", () => {
    for (let i = 0; i < 501; i++) {
      store.applyBatch([
        ev("zone", "", {
          zone: {
            map_type: "Unknown",
            display: `Zone ${i}`,
            island_name: "",
            cluster_index: "",
            previous: "",
          },
        }),
      ]);
    }
    const history = store.zoneHistory();
    expect(history).toHaveLength(500);
    expect(history[0]?.display).toBe("Zone 1");
    expect(history[history.length - 1]?.display).toBe("Zone 500");
  });

  it("startSnapshotSync re-applies a persisted false preference when snapshot debug is on", async () => {
    const setDebugCalls: boolean[] = [];
    const cleanup = store.startSnapshotSync({
      onSnapshot: () => () => {},
      onEvents: () => () => {},
      onLog: () => () => {},
      getSnapshot: async () => snap({ player: "Tester", debug: true }),
      setDebug: async (b: boolean) => {
        setDebugCalls.push(b);
      },
      loadDebugPreference: () => false,
    });
    for (let i = 0; i < 20 && setDebugCalls.length === 0; i++) {
      await Promise.resolve();
    }
    expect(setDebugCalls).toEqual([false]);
    cleanup();
  });
});
