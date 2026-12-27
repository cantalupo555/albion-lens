import { beforeEach, describe, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({
  store: null as unknown as typeof import("./store"),
  handlers: new Map<string, (arg: never) => void>(),
  offs: [] as string[],
  getSnapshotCalls: 0,
  setDebugCalls: [] as boolean[],
  snapValue: null as unknown,
  throwDashboard: false,
  throwEventLog: false,
  throwZone: false,
  throwDungeons: false,
  throwDebugFilter: false,
  throwSettings: false,
  throwSessions: false,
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
  setDebug: async (b: boolean) => {
    h.setDebugCalls.push(b);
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
  h.throwDashboard = false;
  h.throwEventLog = false;
  h.throwZone = false;
  h.throwDungeons = false;
  h.throwDebugFilter = false;
  h.throwSettings = false;
  h.throwSessions = false;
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
    const logIdx = html.indexOf('data-view="eventlog"');
    expect(html.slice(logIdx, logIdx + 220)).not.toContain('aria-current="page"');
    expect(html.slice(logIdx, logIdx + 1200)).toContain('aria-keyshortcuts="2"');
    expect(html.slice(logIdx, logIdx + 1200)).toMatch(
      /<kbd[^>]*>(?:<!--\$-->)?2(?:<!--\/>-->)?<\/kbd>/,
    );
    const dashSeg = html.slice(dashIdx, dashIdx + 1200);
    expect(dashSeg).toContain('aria-keyshortcuts="1"');
    expect(dashSeg).toMatch(/<kbd[^>]*>(?:<!--\$-->)?1(?:<!--\/>-->)?<\/kbd>/);
    const settingsIdx = html.indexOf('data-view="settings"');
    const zoneIdx = html.indexOf('data-view="zone"');
    const dungeonsIdx = html.indexOf('data-view="dungeons"');
    const debugFilterIdx = html.indexOf('data-view="debugfilter"');
    const sessionsIdx = html.indexOf('data-view="sessions"');
    const order = [dashIdx, sessionsIdx, dungeonsIdx, zoneIdx, logIdx, debugFilterIdx, settingsIdx];
    expect(order).toEqual([...order].sort((a, b) => a - b));
    const sessionsSeg = html.slice(sessionsIdx, sessionsIdx + 1200);
    expect(sessionsSeg).toContain('aria-keyshortcuts="7"');
    expect(sessionsSeg).toMatch(/<kbd[^>]*>(?:<!--\$-->)?7(?:<!--\/>-->)?<\/kbd>/);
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
    expect(html.slice(debugFilterIdx, debugFilterIdx + 1200)).toContain('aria-keyshortcuts="6"');
    expect(html.slice(debugFilterIdx, debugFilterIdx + 1200)).toMatch(
      /<kbd[^>]*>(?:<!--\$-->)?6(?:<!--\/>-->)?<\/kbd>/,
    );
    expect(settingsSeg).toContain('aria-keyshortcuts="3"');
    expect(settingsSeg).toMatch(/<kbd[^>]*>(?:<!--\$-->)?3(?:<!--\/>-->)?<\/kbd>/);
    expect(html).toContain("Event Log");
    expect(html).toContain("Settings");
    expect(html).not.toContain("MockEventLog");
    expect(html).not.toContain("MockSettings");
    // Solid 2 SSR disposes the render root (cancelling the first pull),
    // so dispose it explicitly (idempotent if already disposed) and
    // mount a persistent root to exercise subscribe/settle/dispose.
    ssrDispose?.();
    const callsBefore = h.getSnapshotCalls;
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
    expect(html.match(/aria-current/g)).toHaveLength(1);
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
    expect(htmlSettings).toContain("Event Log");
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
    expect(html).toContain("Debug Filter");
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
    expect(htmlDungeons).toContain("Debug Filter");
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
