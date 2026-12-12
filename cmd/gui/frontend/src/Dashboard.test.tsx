import { beforeEach, describe, expect, it, vi } from "vitest";
import type { DungeonRunDTO, EventDTO, Snapshot } from "./api";

type Store = typeof import("./store");

let store: Store;
let Dashboard: typeof import("./views/Dashboard").default;
let createComponent: typeof import("solid-js").createComponent;
let renderToString: typeof import("solid-js/web").renderToString;

beforeEach(async () => {
  vi.resetModules();
  ({ createComponent } = await import("solid-js"));
  ({ renderToString } = await import("solid-js/web"));
  store = await import("./store");
  Dashboard = (await import("./views/Dashboard")).default;
});

function snap(partial: Partial<Snapshot>): Snapshot {
  return { ...store.emptySnapshot(), ...partial };
}

function run(partial: Partial<DungeonRunDTO>): DungeonRunDTO {
  return {
    entered_at: "2026-12-06T15:00:00Z",
    exited_at: "2026-12-06T15:10:00Z",
    mode: "Solo",
    faction: "",
    tier: -1,
    level: -1,
    status: "Done",
    close_at: "2026-12-06T15:01:30Z",
    fame: 0,
    silver: 0,
    respec: 0,
    respec_silver: 0,
    kills: 0,
    deaths: 0,
    loot: 0,
    ...partial,
  };
}

describe("Dashboard rendering", () => {
  it("renders newest events first with per-type classes and header fallbacks", () => {
    store.applySnapshot(
      snap({
        player: "Tester",
        server: { name: "Nowhere", known: false },
        recent_runs: [
          run({ fame: 0, silver: 500 }),
          run({ fame: 1234, silver: 0 }),
          run({ fame: 10, silver: 20 }),
        ],
      }),
    );
    const older: EventDTO = {
      type: "fame",
      message: "older-fame",
      timestamp: "2026-12-06T15:04:05Z",
    };
    const newer: EventDTO = {
      type: "silver",
      message: "newer-silver",
      timestamp: "2026-12-06T15:04:06Z",
    };
    store.applyBatch([older, newer]);

    const html = renderToString(() => createComponent(Dashboard, {}));
    expect(html.indexOf("newer-silver")).toBeLessThan(html.indexOf("older-fame"));
    expect(html).toContain("text-fame");
    expect(html).toContain("text-silver");
    expect(html).toContain("Unknown server");
    expect(html).toContain("500 silver");
    expect(html).not.toContain("· 500 silver");
    expect(html).toContain("1,234 fame");
    expect(html).not.toContain("· 1,234 fame");
    expect(html).not.toContain("· 0 silver");
    expect(html).toContain("10 fame · 20 silver");
    expect(html.indexOf("10 fame")).toBeLessThan(html.indexOf("1,234 fame"));
    expect(html.indexOf("1,234 fame")).toBeLessThan(html.indexOf("500 silver"));
  });

  it("caps recent events at the newest eight", () => {
    store.applySnapshot(snap({ player: "Tester" }));
    const nine: EventDTO[] = Array.from({ length: 9 }, (_, i) => ({
      type: "fame",
      message: `evt${i}`,
      timestamp: "2026-12-06T15:04:07Z",
    }));
    store.applyBatch(nine);

    const html = renderToString(() => createComponent(Dashboard, {}));
    expect(html.indexOf("evt8")).toBeGreaterThan(-1);
    expect(html.indexOf("evt8")).toBeLessThan(html.indexOf("evt1"));
    expect(html).not.toContain("evt0");
  });

  it("renders active dungeon, load error, distinct totals/today/parser and every event type class", () => {
    store.applySnapshot(
      snap({
        totals: {
          fame: 1111,
          silver: 2222,
          respec: 333,
          respec_silver: 444,
          kills: 55,
          deaths: 66,
          loot: 77,
        },
        today: {
          fame: 11,
          silver: 22,
          respec: 33,
          respec_silver: 44,
          kills: 5,
          deaths: 6,
          loot: 7,
        },
        parser: {
          packets_received: 12345,
          packets_processed: 11111,
          packets_malformed: 222,
          events_decoded: 3333,
          events_dropped: 9,
          packets_per_second: 12.6,
          uptime_seconds: 3661,
        },
        active_dungeon: run({
          mode: "Group",
          status: "Active",
          entered_at: "2026-12-06T15:04:05Z",
        }),
      }),
    );
    store.setLoadError("boom-error");
    const types = ["loot", "kill", "death", "respec", "zone", "warning", "debug"] as const;
    store.applyBatch(
      types.map((type) => ({
        type,
        message: `${type}-msg`,
        timestamp: "2026-12-06T15:04:05Z",
      })),
    );
    const html = renderToString(() => createComponent(Dashboard, {}));
    expect(html).toContain("boom-error");
    expect(html).toContain("Active dungeon");
    expect(html).toContain("Group");
    expect(html).toContain("1,111");
    expect(html).toContain("Today 11");
    expect(html).toContain("2,222");
    expect(html).toContain("Today 22");
    expect(html).toContain("444");
    expect(html).toContain("Today 44");
    expect(html).toContain("55");
    expect(html).toContain("66");
    expect(html).toContain("77");
    expect(html).toContain("1h 01m");
    expect(html).toContain("12,345");
    expect(html).toContain("loot-msg");
    expect(html).toContain("text-loot");
    expect(html).toContain("text-kill");
    expect(html).toContain("text-death");
    expect(html).toContain("text-respec");
    expect(html).toContain("text-zone");
    expect(html).toContain("text-warning");
    expect(html).toContain("text-debug");
  });
});
