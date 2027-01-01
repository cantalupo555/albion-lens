import { beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  store: null as unknown as typeof import("./store"),
  handlers: new Map<string, (arg: never) => void>(),
  offs: [] as string[],
  getSnapshotCalls: 0,
  setDebugCalls: [] as boolean[],
  checkUpdateCalls: 0,
  damageResetCalls: [] as boolean[],
  dollarsCalls: [] as boolean[],
  snapValue: null as unknown,
  throwDashboard: false,
  throwEventLog: false,
  throwZone: false,
  throwDungeons: false,
  throwDebugFilter: false,
  throwSettings: false,
  throwSessions: false,
  throwProgress: false,
  throwLoot: false,
  throwDamage: false,
  throwParty: false,
  throwMarket: false,
}));

vi.mock("./api", () => ({
  onSnapshot: (cb: never) => {
    h.handlers.set("snapshot", cb);
    return () => {
      h.offs.push("snapshot");
    };
  },
  onEvents: (cb: never) => {
    h.handlers.set("events", cb);
    return () => {
      h.offs.push("events");
    };
  },
  onLog: (cb: never) => {
    h.handlers.set("log", cb);
    return () => {
      h.offs.push("log");
    };
  },
  getSnapshot: async () => {
    h.getSnapshotCalls++;
    return h.snapValue;
  },
  checkUpdate: async () => {
    h.checkUpdateCalls++;
    return { version: "0.11.0", current: "0.10.0" };
  },
  openUpdatePage: async () => {},
  setDebug: async (b: boolean) => {
    h.setDebugCalls.push(b);
  },
  setDollars: async (on: boolean) => {
    h.dollarsCalls.push(on);
  },
  setDamageResetOnMap: async (on: boolean) => {
    h.damageResetCalls.push(on);
  },
}));

vi.mock("./views/Dashboard", () => ({
  default: () => {
    if (h.throwDashboard) throw new Error("dashboard boom");
    return <div>MockDashboard</div>;
  },
}));

vi.mock("./views/EventLog", () => ({
  default: () => {
    if (h.throwEventLog) throw new Error("eventlog boom");
    return <div>MockEventLog</div>;
  },
}));

vi.mock("./views/Settings", () => ({
  default: () => {
    if (h.throwSettings) throw new Error("settings boom");
    return <div>MockSettings</div>;
  },
}));

vi.mock("./views/Zone", () => ({
  default: () => {
    if (h.throwZone) throw new Error("zone boom");
    return <div>MockZone</div>;
  },
}));

vi.mock("./views/Dungeons", () => ({
  default: () => {
    if (h.throwDungeons) throw new Error("dungeons boom");
    return <div>MockDungeons</div>;
  },
}));

vi.mock("./views/Sessions", () => ({
  default: () => {
    if (h.throwSessions) throw new Error("sessions boom");
    return <div>MockSessions</div>;
  },
}));

vi.mock("./views/Gathering", () => ({ default: () => <div>MockGathering</div> }));

vi.mock("./views/Market", () => ({
  default: () => {
    if (h.throwMarket) throw new Error("market boom");
    return <div>MockMarket</div>;
  },
}));

vi.mock("./views/Party", () => ({
  default: () => {
    if (h.throwParty) throw new Error("party boom");
    return <div>MockParty</div>;
  },
}));

vi.mock("./views/Damage", () => ({
  default: () => {
    if (h.throwDamage) throw new Error("damage boom");
    return <div>MockDamage</div>;
  },
}));

vi.mock("./views/Loot", () => ({
  default: () => {
    if (h.throwLoot) throw new Error("loot boom");
    return <div>MockLoot</div>;
  },
}));

vi.mock("./views/Progress", () => ({
  default: () => {
    if (h.throwProgress) throw new Error("progress boom");
    return <div>MockProgress</div>;
  },
}));

vi.mock("./views/DebugFilter", () => ({
  default: () => {
    if (h.throwDebugFilter) throw new Error("debugfilter boom");
    return <div>MockDebugFilter</div>;
  },
}));

beforeEach(async () => {
  vi.resetModules();
  h.handlers.clear();
  h.offs.length = 0;
  h.getSnapshotCalls = 0;
  h.setDebugCalls.length = 0;
  h.checkUpdateCalls = 0;
  h.damageResetCalls.length = 0;
  h.dollarsCalls.length = 0;
  h.throwDashboard = false;
  h.throwEventLog = false;
  h.throwZone = false;
  h.throwDungeons = false;
  h.throwDebugFilter = false;
  h.throwSettings = false;
  h.throwSessions = false;
  h.throwProgress = false;
  h.throwLoot = false;
  h.throwDamage = false;
  h.throwParty = false;
  h.throwMarket = false;
  const store = await import("./store");
  h.snapValue = store.emptySnapshot();
  h.store = store;
});

describe("App wiring", () => {
  it("subscribes and loads the initial snapshot on mount, unsubscribing on dispose", async () => {
    const { createComponent } = await import("@solidjs/web");
    const { createRoot } = await import("solid-js");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    let dispose: (() => void) | undefined;
    let ssrDispose: (() => void) | undefined;
    h.snapValue = { ...h.store.emptySnapshot(), player: "Settled" };
    const html = renderToString(() =>
      createRoot((d) => {
        ssrDispose = d;
        return createComponent(App, {});
      }),
    );
    expect(html).toContain("MockDashboard");
    expect(html.match(/aria-current/g)).toHaveLength(1);
    expect(html).not.toContain('role="alert"');
    const dashIdx = html.indexOf('data-view="dashboard"');
    expect(dashIdx).toBeGreaterThan(-1);
    expect(html.slice(dashIdx, dashIdx + 220)).toContain('aria-current="page"');
    expect(html).not.toContain('data-view="eventlog"'); // opened from Settings
    expect(html).not.toContain('data-view="debugfilter"');
    const dashSeg = html.slice(dashIdx, dashIdx + 1200);
    expect(dashSeg).toContain('aria-keyshortcuts="1"');
    expect(dashSeg).toMatch(/<kbd[^>]*>(?:<!--\$-->)?1(?:<!--\/>-->)?<\/kbd>/);
    const settingsIdx = html.indexOf('data-view="settings"');
    const zoneIdx = html.indexOf('data-view="zone"');
    const dungeonsIdx = html.indexOf('data-view="dungeons"');
    const sessionsIdx = html.indexOf('data-view="sessions"');
    const progressIdx = html.indexOf('data-view="progress"');
    const order = [dashIdx, progressIdx, sessionsIdx, dungeonsIdx, zoneIdx, settingsIdx];
    expect(order).toEqual([...order].sort((a, b) => a - b));
    const progressSeg = html.slice(progressIdx, sessionsIdx);
    expect(progressSeg).toContain('aria-keyshortcuts="8"');
    expect(progressSeg).toMatch(/<kbd[^>]*>(?:<!--\$-->)?8(?:<!--\/>-->)?<\/kbd>/);
    expect(progressSeg).toContain("M8 16v-4"); // the chart icon
    const sessionsSeg = html.slice(sessionsIdx, sessionsIdx + 1200);
    expect(sessionsSeg).toContain('aria-keyshortcuts="7"');
    expect(sessionsSeg).toMatch(/<kbd[^>]*>(?:<!--\$-->)?7(?:<!--\/>-->)?<\/kbd>/);
    const lootSeg = html.slice(html.indexOf('data-view="loot"'), dungeonsIdx);
    expect(lootSeg).toContain('aria-keyshortcuts="0"');
    expect(lootSeg).toMatch(/<kbd[^>]*>(?:<!--\$-->)?0(?:<!--\/>-->)?<\/kbd>/);
    const partyIdx = html.indexOf('data-view="party"');
    const damageSeg = html.slice(html.indexOf('data-view="damage"'), partyIdx);
    expect(damageSeg).toContain('aria-keyshortcuts="d"');
    expect(damageSeg).toMatch(
      /<kbd class="[^"]*uppercase[^"]*">(?:<!--\$-->)?d(?:<!--\/>-->)?<\/kbd>/,
    );
    const marketIdx = html.indexOf('data-view="market"');
    const marketSeg = html.slice(marketIdx, dungeonsIdx);
    expect(marketSeg).toContain('aria-keyshortcuts="m"');
    expect(marketSeg).toMatch(/<kbd[^>]*>(?:<!--\$-->)?m(?:<!--\/>-->)?<\/kbd>/);
    const partySeg = html.slice(partyIdx, marketIdx);
    expect(partySeg).toContain('aria-keyshortcuts="p"');
    expect(partySeg).toMatch(/<kbd[^>]*>(?:<!--\$-->)?p(?:<!--\/>-->)?<\/kbd>/);
    expect(html).not.toContain("MockSessions");
    expect(html).not.toContain("MockZone");
    expect(html).not.toContain("MockDungeons");
    expect(html).not.toContain("MockDebugFilter");
    const settingsSeg = html.slice(settingsIdx, settingsIdx + 1200);
    expect(html.slice(zoneIdx, zoneIdx + 1200)).toContain('aria-keyshortcuts="4"');
    expect(html.slice(zoneIdx, zoneIdx + 1200)).toMatch(
      /<kbd[^>]*>(?:<!--\$-->)?4(?:<!--\/>-->)?<\/kbd>/,
    );
    expect(html.slice(dungeonsIdx, dungeonsIdx + 1200)).toContain('aria-keyshortcuts="5"');
    expect(html.slice(dungeonsIdx, dungeonsIdx + 1200)).toMatch(
      /<kbd[^>]*>(?:<!--\$-->)?5(?:<!--\/>-->)?<\/kbd>/,
    );
    expect(settingsSeg).toContain('aria-keyshortcuts="3"');
    expect(settingsSeg).toMatch(/<kbd[^>]*>(?:<!--\$-->)?3(?:<!--\/>-->)?<\/kbd>/);
    expect(html).toContain("Settings");
    expect(html).not.toContain("MockEventLog");
    expect(html).not.toContain("MockSettings");
    // Solid 2 SSR disposes the render root (cancelling the first pull),
    // so dispose it explicitly (idempotent if already disposed) and
    // mount a persistent root to exercise subscribe/settle/dispose.
    ssrDispose?.();
    const callsBefore = h.getSnapshotCalls;
    h.checkUpdateCalls = 0;
    const offsBefore = h.offs.length;
    createRoot((d) => {
      dispose = d;
      createComponent(App, {});
    });
    expect(h.getSnapshotCalls).toBe(callsBefore + 1);
    expect(h.offs).toHaveLength(offsBefore);
    // The initial pull settles the gate with the distinctive snapshot.
    for (let i = 0; i < 20 && h.store.snapshot().player !== "Settled"; i++) {
      await Promise.resolve();
    }
    expect(h.store.snapshot().player).toBe("Settled");
    expect(h.checkUpdateCalls).toBe(1);
    const fireEvents = h.handlers.get("events") as unknown as (batch: unknown[]) => void;
    const fireLog = h.handlers.get("log") as unknown as (log: unknown) => void;
    const fireSnapshot = h.handlers.get("snapshot") as unknown as (s: unknown) => void;
    fireEvents([{ type: "fame", message: "app-event", timestamp: "2026-12-06T15:04:05Z" }]);
    fireLog({ level: "info", message: "app-log", timestamp: "2026-12-06T15:04:05Z" });
    fireSnapshot({ player: "Live" });
    expect(h.store.snapshot().player).toBe("Live");
    expect(h.store.events().map((e) => e.message)).toEqual(["app-event"]);
    expect(h.store.logs().map((l) => l.message)).toEqual(["app-log"]);
    expect(h.handlers.has("snapshot")).toBe(true);
    expect(h.handlers.has("events")).toBe(true);
    expect(h.handlers.has("log")).toBe(true);
    dispose?.();
    expect(h.offs.slice(offsBefore)).toEqual(["snapshot", "events", "log"]);
  });

  it("shows the notice of a new version", async () => {
    const { createComponent, renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    await (await import("./updates")).lookForUpdate();
    expect(renderToString(() => createComponent(App, {}))).toContain("0.11.0");
  });

  it("keeps the top bar on every page, in a column that long names cannot widen", async () => {
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    h.store.applySnapshot({ ...h.store.emptySnapshot(), player: "Tester", online: true });
    for (const view of ["dashboard", "settings"] as const) {
      h.store.setActiveView(view);
      const html = renderToString(() => createComponent(App, {}));
      const column = html.indexOf('class="min-w-0 flex-1"');
      const bar = html.indexOf("<header");
      expect(column).toBeGreaterThan(html.indexOf("</aside>"));
      expect(bar).toBeGreaterThan(column);
      expect(html.indexOf("<main")).toBeGreaterThan(bar);
      const text = html.slice(bar, html.indexOf("</header>"));
      expect(text).toContain("Tester");
      expect(text).toContain("Online");
    }
  });

  it("renders the seeded non-default view and names it current", async () => {
    h.store.setActiveView("eventlog");
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("MockEventLog");
    expect(html).not.toContain("MockDashboard");
    expect(html.match(/aria-current="page"/g)).toHaveLength(1);
    expect(html.match(/aria-current="true"/g)).toHaveLength(1); // Settings, which opens it
    const settingsNav = html.indexOf('data-view="settings"');
    expect(html.slice(settingsNav, html.indexOf(">", settingsNav))).toContain(
      'aria-current="true"',
    );
    const eventlogIdx = html.indexOf('data-view="eventlog"');
    expect(html.slice(eventlogIdx, eventlogIdx + 220)).toContain('aria-current="page"');
    const statusIdx = html.indexOf('role="status"');
    expect(statusIdx).toBeGreaterThan(-1);
    expect(html.slice(statusIdx, statusIdx + 160)).toContain("Event Log");
    h.store.setActiveView("settings");
    const htmlSettings = renderToString(() => createComponent(App, {}));
    expect(htmlSettings).toContain("MockSettings");
    expect(htmlSettings).not.toContain("MockEventLog");
    const settingsIdx = htmlSettings.indexOf('data-view="settings"');
    expect(htmlSettings.slice(settingsIdx, settingsIdx + 220)).toContain('aria-current="page"');
    const settingsStatusIdx = htmlSettings.indexOf('role="status"');
    const settingsStatusSeg = htmlSettings.slice(
      settingsStatusIdx,
      htmlSettings.indexOf("</p>", settingsStatusIdx),
    );
    expect(settingsStatusSeg).toContain("Settings");
    expect(settingsStatusSeg).not.toContain("MockSettings");
    for (const [view, marker, label] of [
      ["zone", "MockZone", "Map history"],
      ["dungeons", "MockDungeons", "Dungeons"],
      ["debugfilter", "MockDebugFilter", "Debug Filter"],
      ["sessions", "MockSessions", "Sessions"],
      ["progress", "MockProgress", "Progress"],
      ["gathering", "MockGathering", "Gathering"],
      ["loot", "MockLoot", "Loot"],
      ["damage", "MockDamage", "Damage meter"],
      ["party", "MockParty", "Party"],
      ["market", "MockMarket", "Market prices"],
    ] as const) {
      h.store.setActiveView(view);
      const seeded = renderToString(() => createComponent(App, {}));
      expect(seeded).toContain(marker);
      for (const other of [
        "MockDashboard",
        "MockEventLog",
        "MockSettings",
        "MockZone",
        "MockDungeons",
        "MockDebugFilter",
        "MockSessions",
        "MockProgress",
        "MockGathering",
        "MockLoot",
        "MockDamage",
        "MockParty",
        "MockMarket",
      ]) {
        if (other !== marker) {
          expect(seeded).not.toContain(other);
        }
      }
      const viewIdx = seeded.indexOf(`data-view="${view}"`);
      expect(seeded.slice(viewIdx, viewIdx + 220)).toContain('aria-current="page"');
      const statusIdx = seeded.indexOf('role="status"');
      expect(seeded.slice(statusIdx, seeded.indexOf("</p>", statusIdx))).toContain(label);
    }
  });

  it("re-applies a persisted debug preference through App wiring on settle", async () => {
    vi.stubGlobal("localStorage", {
      getItem: () => "true",
      setItem: () => {},
      removeItem: () => {},
    });
    let dispose: (() => void) | undefined;
    try {
      const { createComponent } = await import("@solidjs/web");
      const { createRoot } = await import("solid-js");
      const App = (await import("./App")).default;
      createRoot((d) => {
        dispose = d;
        createComponent(App, {});
      });
      for (let i = 0; i < 20 && h.setDebugCalls.length === 0; i++) {
        await Promise.resolve();
      }
      expect(h.setDebugCalls).toEqual([true]);
    } finally {
      dispose?.();
      vi.unstubAllGlobals();
    }
  });

  it("tells the backend what the user chose", async () => {
    let choice = "off";
    let dollars: string | null = null;
    vi.stubGlobal("localStorage", {
      getItem: (k: string) =>
        k === "albion-lens.damage-reset.v1"
          ? choice
          : k === "albion-lens.dollars.v1"
            ? dollars
            : null,
      setItem: () => {},
    });
    try {
      const { createComponent } = await import("@solidjs/web");
      const { createRoot } = await import("solid-js");
      const App = (await import("./App")).default;
      const start = () =>
        createRoot((dispose) => {
          createComponent(App, {});
          dispose();
        });
      start();
      expect(h.damageResetCalls).toEqual([]);
      expect(h.dollarsCalls).toEqual([true]); // on until turned off
      choice = "on";
      start();
      expect(h.damageResetCalls).toEqual([true]);
      dollars = "off";
      start();
      expect(h.dollarsCalls).toEqual([true, true, false]);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it("shows the hoisted load-error banner above the views", async () => {
    h.store.setLoadError("boom-app");
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("boom-app");
    expect(html).toContain('role="alert"');
    expect(html.indexOf("boom-app")).toBeLessThan(html.indexOf("MockDashboard"));
    expect(html.indexOf("boom-app")).toBeLessThan(html.indexOf("<main"));
  });

  it("re-applies a persisted false preference through App wiring on settle", async () => {
    vi.stubGlobal("localStorage", {
      getItem: () => "false",
      setItem: () => {},
      removeItem: () => {},
    });
    let dispose: (() => void) | undefined;
    try {
      h.snapValue = { ...h.store.emptySnapshot(), debug: true };
      const { createComponent } = await import("@solidjs/web");
      const { createRoot } = await import("solid-js");
      const App = (await import("./App")).default;
      createRoot((d) => {
        dispose = d;
        createComponent(App, {});
      });
      for (let i = 0; i < 20 && h.setDebugCalls.length === 0; i++) {
        await Promise.resolve();
      }
      expect(h.setDebugCalls).toEqual([false]);
    } finally {
      dispose?.();
      vi.unstubAllGlobals();
    }
  });

  it("keeps navigation usable when Dashboard throws and another view is selected", async () => {
    h.throwDashboard = true;
    h.store.setActiveView("eventlog");
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("MockEventLog");
    expect(html).toContain("Settings");
    expect(html).not.toContain("Something went wrong");
  });

  it("falls back per-view while navigation survives EventLog and Settings crashes", async () => {
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    h.throwEventLog = true;
    h.store.setActiveView("eventlog");
    const htmlLog = renderToString(() => createComponent(App, {}));
    expect(htmlLog).toContain("Something went wrong:");
    expect(htmlLog).toContain('role="alert"');
    expect(htmlLog).toContain("eventlog boom");
    expect(htmlLog).toContain("Overview");
    expect(htmlLog).toContain("Settings");
    h.throwEventLog = false;
    h.throwSettings = true;
    h.store.setActiveView("settings");
    const htmlSettings = renderToString(() => createComponent(App, {}));
    expect(htmlSettings).toContain("Something went wrong:");
    expect(htmlSettings).toContain('role="alert"');
    expect(htmlSettings).toContain("settings boom");
    expect(htmlSettings).toContain("Overview");
  });

  it("falls back per-view while navigation survives a Zone crash", async () => {
    h.throwZone = true;
    h.store.setActiveView("zone");
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("Something went wrong:");
    expect(html).toContain('role="alert"');
    expect(html).toContain("zone boom");
    expect(html).toContain("Overview");
    expect(html).toContain("Dungeons");
  });

  it("falls back per-view while navigation survives Dungeons and DebugFilter crashes", async () => {
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    h.throwDungeons = true;
    h.store.setActiveView("dungeons");
    const htmlDungeons = renderToString(() => createComponent(App, {}));
    expect(htmlDungeons).toContain("Something went wrong:");
    expect(htmlDungeons).toContain('role="alert"');
    expect(htmlDungeons).toContain("dungeons boom");
    expect(htmlDungeons).toContain("Map history");
    expect(htmlDungeons).toContain("Settings");
    h.throwDungeons = false;
    h.throwDebugFilter = true;
    h.store.setActiveView("debugfilter");
    const htmlFilter = renderToString(() => createComponent(App, {}));
    expect(htmlFilter).toContain("Something went wrong:");
    expect(htmlFilter).toContain('role="alert"');
    expect(htmlFilter).toContain("debugfilter boom");
    expect(htmlFilter).toContain("Dungeons");
  });

  it("falls back per-view while navigation survives a Sessions crash", async () => {
    h.throwSessions = true;
    h.store.setActiveView("sessions");
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("Something went wrong:");
    expect(html).toContain('role="alert"');
    expect(html).toContain("sessions boom");
    expect(html).toContain("Overview");
  });

  it("falls back per-view while navigation survives a Progress crash", async () => {
    h.throwProgress = true;
    h.store.setActiveView("progress");
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("Something went wrong:");
    expect(html).toContain('role="alert"');
    expect(html).toContain("progress boom");
    expect(html).toContain("Overview");
  });

  it("falls back per-view while navigation survives a Loot crash", async () => {
    h.throwLoot = true;
    h.store.setActiveView("loot");
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("Something went wrong:");
    expect(html).toContain('role="alert"');
    expect(html).toContain("loot boom");
    expect(html).toContain("Overview");
  });

  it("tells on every page how to be recognized", async () => {
    h.store.applySnapshot({ ...h.store.emptySnapshot(), online: true });
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    for (const view of ["dashboard", "loot"] as const) {
      h.store.setActiveView(view);
      const html = renderToString(() => createComponent(App, {}));
      expect(html).toContain('id="character-notice"');
    }
    h.store.applySnapshot(h.store.emptySnapshot());
  });

  it("falls back per-view while navigation survives a Damage crash", async () => {
    h.throwDamage = true;
    h.store.setActiveView("damage");
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("Something went wrong:");
    expect(html).toContain('role="alert"');
    expect(html).toContain("damage boom");
    expect(html).toContain("Overview");
  });

  it("falls back per-view while navigation survives a Party crash", async () => {
    h.throwParty = true;
    h.store.setActiveView("party");
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("Something went wrong:");
    expect(html).toContain("party boom");
    expect(html).toContain("Overview");
  });

  it("falls back per-view when Market crashes, keeping the nav alive", async () => {
    h.throwMarket = true;
    h.store.setActiveView("market");
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("Something went wrong:");
    expect(html).toContain("market boom");
    expect(html).toContain("Overview");
  });

  it("renders the Errored fallback when Dashboard throws", async () => {
    h.throwDashboard = true;
    const { createComponent } = await import("@solidjs/web");
    const { renderToString } = await import("@solidjs/web");
    const App = (await import("./App")).default;
    const html = renderToString(() => createComponent(App, {}));
    expect(html).toContain("Something went wrong:");
    expect(html).toContain("Error: dashboard boom");
  });
});
