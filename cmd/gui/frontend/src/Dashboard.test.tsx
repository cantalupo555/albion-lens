import { beforeEach, describe, expect, it, vi } from "vitest";
import type { DungeonRunDTO, PlaySessionDTO, Snapshot } from "./api";

type Store = typeof import("./store");

let store: Store;
let Dashboard: typeof import("./views/Dashboard").default;
let createComponent: typeof import("@solidjs/web").createComponent;
let renderToString: typeof import("@solidjs/web").renderToString;

beforeEach(async () => {
  vi.resetModules();
  ({ createComponent } = await import("@solidjs/web"));
  ({ renderToString } = await import("@solidjs/web"));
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
    ...partial,
  };
}

function played(partial: Partial<PlaySessionDTO>): PlaySessionDTO {
  return {
    started_at: "2026-12-06T14:00:00Z",
    ended_at: "2026-12-06T15:30:00Z",
    active: true,
    server: "Europe",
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
  it("tells which Mists they were", () => {
    const mists = (partial: Partial<DungeonRunDTO>) => run({ mode: "Mists", ...partial });
    store.applySnapshot(
      snap({
        player: "Tester",
        active_dungeon: mists({ status: "Active", greater: true, rarity: "Rare" }),
        recent_runs: [mists({ rarity: "Epic" })],
      }),
    );
    const html = renderToString(() => createComponent(Dashboard, {}));
    expect(html).toContain("Greater Mists · Rare");
    expect(html).toContain("Mists · Epic");
  });

  it("shows the numbers of the session, with the totals on hover", () => {
    const numbers = (from: number) => ({
      fame: from + 1,
      silver: from + 2,
      respec: from + 3,
      respec_silver: from + 4,
      kills: from + 5,
      deaths: from + 6,
      loot: from + 7,
    });
    vi.useFakeTimers({ now: new Date(2026, 11, 28) });
    for (const [since, label] of [
      ["2026-12-27", "Since Dec 27"],
      ["2025-12-27", "Since Dec 27, 2025"],
      ["", "Total"],
    ] as const) {
      store.applySnapshot(
        snap({
          play_sessions: [played(numbers(1200))],
          totals: numbers(3300),
          totals_since: since,
        }),
      );
      const html = renderToString(() => createComponent(Dashboard, {}));
      for (const [name, last] of [
        ["Fame", 1],
        ["ReSpec", 3],
        ["Silver", 2],
        ["Kills", 5],
        ["Deaths", 6],
        ["Loot", 7],
        ["Silver spent on ReSpec", 4],
      ] as const) {
        const at = html.indexOf(`>${name}<`);
        expect(at, name).toBeGreaterThan(-1);
        expect(html.slice(at, at + 300), name).toContain(`>1,20${last}<`);
        const title = html.slice(html.lastIndexOf('title="', at), at);
        expect(title, name).toContain(`title="${label}: 3,30${last}"`);
      }
    }
    vi.useRealTimers();
  });

  it("renders empty states", () => {
    store.applySnapshot(snap({ player: "Tester" }));
    const html = renderToString(() => createComponent(Dashboard, {}));
    expect(html).toContain("No dungeon runs yet.");
    expect(html).toContain("What you take appears here.");
    expect(html).toContain("What you gain each day appears here.");
    expect(html).toContain("This session");
    expect(html.match(/— per hour/g)).toHaveLength(3);
  });

  it("tells the hourly gain of fame, ReSpec and silver only", () => {
    store.applySnapshot(
      snap({ play_sessions: [played({ fame: 3000, respec: 600, silver: 1500, loot: 9 })] }),
    );
    const html = renderToString(() => createComponent(Dashboard, {}));
    expect(html).toContain(">3,000<");
    expect(html).toContain("2,000 per hour"); // in one hour and a half
    expect(html).toContain("400 per hour");
    expect(html).toContain("1,000 per hour");
    expect(html.match(/per hour/g)).toHaveLength(3);
    expect(html).toMatch(/Europe · 2026-12-0\d \d\d:\d\d · 1h 30m 0s/);
  });

  it("prefers the active session, and calls an ended one the last", () => {
    const ended = played({ active: false, fame: 111 });
    store.applySnapshot(snap({ play_sessions: [ended, played({ fame: 222 })] }));
    const active = renderToString(() => createComponent(Dashboard, {}));
    expect(active).toContain(">222<");
    expect(active).toContain("This session");
    store.applySnapshot(snap({ play_sessions: [ended, played({ active: false, fame: 333 })] }));
    const last = renderToString(() => createComponent(Dashboard, {}));
    expect(last).toContain(">111<");
    expect(last).toContain("Last session");
    expect(last).not.toContain("This session");
  });
});
