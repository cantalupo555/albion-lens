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
      totals: { fame: 0, silver: 0, respec: 0, respec_silver: 0, kills: 0, deaths: 0, loot: 0 },
      today: { fame: 0, silver: 0, respec: 0, respec_silver: 0, kills: 0, deaths: 0, loot: 0 },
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

  it("applySnapshot caps seeded-plus-live logs at 200 keeping newest in order", () => {
    for (let i = 0; i < 150; i++) {
      store.applyLog({ level: "info", message: `live${i}`, timestamp: TS });
    }
    const bufferedLogs: LogDTO[] = Array.from({ length: 150 }, (_, i) => ({
      level: "warning",
      message: `buf${i}`,
      timestamp: TS,
    }));
    store.applySnapshot(snap({ logs: bufferedLogs }));
    const all = store.logs();
    expect(all.length).toBe(200);
    expect(all[0]?.message).toBe("buf100");
    expect(all[49]?.message).toBe("buf149");
    expect(all[50]?.message).toBe("live0");
    expect(all[all.length - 1]?.message).toBe("live149");
  });

  it("applySnapshot caps seeded logs at 200 keeping newest", () => {
    const seedLogs: LogDTO[] = Array.from({ length: 250 }, (_, i) => ({
      level: "info",
      message: `log${i}`,
      timestamp: TS,
    }));
    store.applySnapshot(snap({ logs: seedLogs }));
    const seeded = store.logs();
    expect(seeded.length).toBe(200);
    expect(seeded[0]?.message).toBe("log50");
    expect(seeded[seeded.length - 1]?.message).toBe("log249");
  });

  it("applySnapshot normalizes missing arrays", () => {
    const malformed = {
      ...store.emptySnapshot(),
      recent_runs: undefined,
      logs: undefined,
    } as unknown as Snapshot;
    store.applySnapshot(malformed);
    expect(store.snapshot().recent_runs).toEqual([]);
    expect(store.logs()).toEqual([]);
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
        loot: { item_name: "Bag", quantity: 2, looted_by: "T", looted_from: "M" },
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

  it("applyBatch caps events at 200 keeping newest", () => {
    const batch: EventDTO[] = Array.from({ length: 250 }, (_, i) => fameEvent(i, `m${i}`));
    store.applyBatch(batch);
    const evs = store.events();
    expect(evs.length).toBe(200);
    expect(evs[evs.length - 1]?.message).toBe("m249");
    expect(evs[0]?.message).toBe("m50");
  });

  it("applyBatch trims across successive small batches keeping order", () => {
    const first: EventDTO[] = Array.from({ length: 75 }, (_, i) => fameEvent(i, `a${i}`));
    const second: EventDTO[] = Array.from({ length: 75 }, (_, i) => fameEvent(i, `b${i}`));
    const third: EventDTO[] = Array.from({ length: 75 }, (_, i) => fameEvent(i, `c${i}`));
    store.applyBatch(first);
    store.applyBatch(second);
    store.applyBatch(third);
    const evs = store.events();
    expect(evs.length).toBe(200);
    // Retained window is the newest 200: a25..a74, b0..b74, c0..c74.
    expect(evs[0]?.message).toBe("a25");
    expect(evs[49]?.message).toBe("a74");
    expect(evs[50]?.message).toBe("b0");
    expect(evs[124]?.message).toBe("b74");
    expect(evs[125]?.message).toBe("c0");
    expect(evs[evs.length - 1]?.message).toBe("c74");
  });

  it("applyBatch at exactly 200 after existing events keeps only the new batch", () => {
    store.applyBatch(Array.from({ length: 10 }, (_, i) => fameEvent(i, `p${i}`)));
    store.applyBatch(Array.from({ length: 200 }, (_, i) => fameEvent(i, `q${i}`)));
    const evs = store.events();
    expect(evs.length).toBe(200);
    expect(evs[0]?.message).toBe("q0");
    expect(evs[evs.length - 1]?.message).toBe("q199");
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

  it("applyBatch at 199 after existing events keeps the previous tail", () => {
    store.applyBatch(Array.from({ length: 10 }, (_, i) => fameEvent(i, `p${i}`)));
    store.applyBatch(Array.from({ length: 199 }, (_, i) => fameEvent(i, `q${i}`)));
    const evs = store.events();
    expect(evs.length).toBe(200);
    expect(evs[0]?.message).toBe("p9");
    expect(evs[1]?.message).toBe("q0");
    expect(evs[evs.length - 1]?.message).toBe("q198");
  });

  it("applyLog appends and caps at 200 keeping newest", () => {
    for (let i = 0; i < 250; i++) {
      store.applyLog({ level: "info", message: `log${i}`, timestamp: TS });
    }
    const all = store.logs();
    expect(all.length).toBe(200);
    expect(all[0]?.message).toBe("log50");
    expect(all[all.length - 1]?.message).toBe("log249");
    const before = store.logs();
    store.applyLog(null as unknown as LogDTO);
    store.applyLog(undefined as unknown as LogDTO);
    expect(store.logs()).toEqual(before);
  });
});
