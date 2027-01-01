import { beforeEach, describe, expect, it, vi } from "vitest";
import type { DungeonRunDTO, EventDTO, PlaySessionDTO, Snapshot } from "./api";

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
  it("renders newest events first with per-type classes", () => {
    store.applySnapshot(
      snap({
        player: "Tester",
        server: { name: "Nowhere", known: false },
        recent_runs: [
          run({ fame: 9999, silver: 0 }),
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
    expect(html.indexOf("text-silver")).toBeGreaterThan(-1);
    expect(html.indexOf("text-silver")).toBeLessThan(html.indexOf("newer-silver"));
    expect(html.indexOf("text-fame")).toBeGreaterThan(-1);
    expect(html.indexOf("text-fame")).toBeLessThan(html.indexOf("older-fame"));
    expect(html).not.toContain("9,999");
    expect(html).toContain("500 silver");
    expect(html).not.toContain("· 500 silver");
    expect(html).toContain("1,234 fame");
    expect(html).not.toContain("· 1,234 fame");
    expect(html).not.toContain("· 0 silver");
    expect(html).toContain("10 fame · 20 silver");
    expect(html.indexOf("10 fame")).toBeLessThan(html.indexOf("1,234 fame"));
    expect(html.indexOf("1,234 fame")).toBeLessThan(html.indexOf("500 silver"));
  });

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

  it("renders active dungeon, distinct totals/today/parser and every event type class", () => {
    store.applySnapshot(
      snap({
        play_sessions: [
          played({
            fame: 1201,
            silver: 1302,
            respec: 1403,
            respec_silver: 1504,
            kills: 21,
            deaths: 22,
            loot: 23,
          }),
        ],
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
          fame: 37,
          silver: 1058,
          respec: 33,
          respec_silver: 92,
          kills: 5,
          deaths: 6,
          loot: 7,
        },
        parser: {
          packets_received: 12345,
          packets_processed: 11111,
          packets_malformed: 222,
          events_decoded: 3333,
          events_used: 1222,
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
    const types = ["loot", "kill", "death", "respec", "zone", "warning", "debug"] as const;
    store.applyBatch(
      types.map((type) => ({
        type,
        message: `${type}-msg`,
        timestamp: "2026-12-06T15:04:05Z",
      })),
    );
    store.applyBatch([{ type: "info", message: "info-msg", timestamp: "2026-12-06T15:04:05Z" }]);
    const html = renderToString(() => createComponent(Dashboard, {}));
    expect(html).toContain("Active dungeon");
    expect(html).toContain("Group Dungeon");
    const seg = (label: string) => {
      const i = html.indexOf(label);
      expect(i, label).toBeGreaterThan(-1);
      return html.slice(i, i + 400);
    };
    const heading = html.match(/<h3[^>]*\bid="([^"]+)"[^>]*>\s*This session\s*<\/h3>/);
    expect(heading, "session heading").not.toBeNull();
    const section = html.indexOf(`<section aria-labelledby="${heading?.[1]}"`);
    expect(section, "section named by its heading").toBeGreaterThan(-1);
    const cards = [
      "Fame",
      "ReSpec",
      "Silver",
      "Kills",
      "Deaths",
      "Loot",
      "Silver spent on ReSpec",
    ].map((label) => html.indexOf(`>${label}<`, section));
    expect(cards).not.toContain(-1);
    expect(cards).toEqual([...cards].sort((a, b) => a - b));
    for (const [label, session, today, total] of [
      ["Fame", "1,201", "37", "1,111"],
      ["ReSpec", "1,403", "33", "333"],
      ["Silver", "1,302", "1,058", "2,222"],
      ["Kills", "21", "5", "55"],
      ["Deaths", "22", "6", "66"],
      ["Loot", "23", "7", "77"],
      ["Silver spent on ReSpec", "1,504", "92", "444"],
    ] as const) {
      expect(seg(`>${label}<`), label).toContain(`>${session}<`);
      expect(seg(`>${label}<`), label).toContain(`Today: ${today}<`);
      expect(seg(`>${label}<`), label).toContain(`Total: ${total}<`);
    }
    expect(html).not.toContain("Packets/sec"); // on the diagnostics page
    for (const type of ["loot", "kill", "death", "respec", "zone", "warning", "debug"] as const) {
      expect(html.indexOf(`text-${type}`), `text-${type} class present`).toBeGreaterThan(-1);
      expect(html.indexOf(`text-${type}`)).toBeLessThan(html.indexOf(`${type}-msg`));
    }
    const infoIdx = html.indexOf("info-msg");
    expect(infoIdx).toBeGreaterThan(-1);
    const infoTypeIdx = html.indexOf(">info<");
    expect(infoTypeIdx).toBeGreaterThan(-1);
    expect(html.slice(Math.max(0, infoTypeIdx - 80), infoTypeIdx)).toContain("text-mist");
    const entered = new Date("2026-12-06T15:04:05Z");
    const pad = (n: number) => String(n).padStart(2, "0");
    expect(html).toContain("entered");
    expect(html).toContain(
      `${pad(entered.getHours())}:${pad(entered.getMinutes())}:${pad(entered.getSeconds())}`,
    );
  });
  it("renders empty states for no runs and no events", () => {
    store.applySnapshot(snap({ player: "Tester" }));
    const html = renderToString(() => createComponent(Dashboard, {}));
    expect(html).toContain("No dungeon runs yet.");
    expect(html).toContain("No events yet.");
    expect(html).toContain("Enter a dungeon while Albion Lens is open");
    expect(html).toContain("Play Albion Online with Albion Lens open");
    expect(html).toContain("This session");
    expect(html.match(/— per hour/g)).toHaveLength(3);
  });

  it("tells since when the totals count", () => {
    vi.useFakeTimers({ now: new Date(2026, 11, 28) });
    for (const [since, label] of [
      ["2026-12-27", "Since Dec 27: 0<"],
      ["2025-12-27", "Since Dec 27, 2025: 0<"],
      ["", "Total: 0<"],
    ] as const) {
      store.applySnapshot(snap({ totals_since: since }));
      expect(renderToString(() => createComponent(Dashboard, {}))).toContain(label);
    }
    vi.useRealTimers();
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
