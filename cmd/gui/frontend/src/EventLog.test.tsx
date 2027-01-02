import { beforeEach, describe, expect, it, vi } from "vitest";
import type { EventDTO } from "./api";

type Store = typeof import("./store");

let store: Store;
let EventLog: typeof import("./views/EventLog").default;
let createComponent: typeof import("@solidjs/web").createComponent;
let renderToString: typeof import("@solidjs/web").renderToString;

beforeEach(async () => {
  vi.resetModules();
  ({ createComponent } = await import("@solidjs/web"));
  ({ renderToString } = await import("@solidjs/web"));
  store = await import("./store");
  EventLog = (await import("./views/EventLog")).default;
});

function ev(type: string, message: string, timestamp = "2026-12-06T15:04:05Z"): EventDTO {
  return { type, message, timestamp };
}

describe("EventLog view", () => {
  it("renders events newest-first with type classes and clocks", () => {
    store.applyBatch([ev("fame", "evt-old"), ev("silver", "evt-new")]);
    const html = renderToString(() => createComponent(EventLog, {}));
    expect(html.indexOf("evt-new")).toBeGreaterThan(-1);
    expect(html.indexOf("evt-new")).toBeLessThan(html.indexOf("evt-old"));
    expect(html.indexOf("text-silver")).toBeGreaterThan(-1);
    expect(html.indexOf("text-silver")).toBeLessThan(html.indexOf("evt-new"));
    expect(html.indexOf("text-fame")).toBeGreaterThan(-1);
    expect(html.indexOf("text-fame")).toBeLessThan(html.indexOf("evt-old"));
    const d = new Date("2026-12-06T15:04:05Z");
    const pad = (n: number) => String(n).padStart(2, "0");
    expect(html).toContain(`${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`);
    expect(html).toContain("Clear events");
    expect(html).not.toContain("Showing newest");
    expect(html).toContain(">fame<");
    expect(html).toContain(">silver<");
  });

  it("renders diagnostic logs newest-first with levels", () => {
    store.applyLog({ level: "warning", message: "log-old", timestamp: "2026-12-06T15:04:05Z" });
    store.applyLog({ level: "info", message: "log-mid", timestamp: "2026-12-06T15:04:06Z" });
    store.applyLog({ level: "error", message: "log-new", timestamp: "2026-12-06T15:04:07Z" });
    const html = renderToString(() => createComponent(EventLog, {}));
    expect(html.indexOf("log-new")).toBeGreaterThan(-1);
    expect(html.indexOf("log-new")).toBeLessThan(html.indexOf("log-mid"));
    expect(html.indexOf("log-mid")).toBeLessThan(html.indexOf("log-old"));
    expect(html.indexOf("text-red-200")).toBeGreaterThan(-1);
    expect(html.indexOf("text-red-200")).toBeLessThan(html.indexOf("log-new"));
    expect(html.indexOf("text-warning")).toBeGreaterThan(-1);
    expect(html.indexOf("text-warning")).toBeLessThan(html.indexOf("log-old"));
    expect(html).toContain("info");
    expect(html).toContain('uppercase text-mist">info');
    expect(html).toContain(">error<");
    expect(html).toContain(">warning<");
    const d = new Date("2026-12-06T15:04:07Z");
    const pad = (n: number) => String(n).padStart(2, "0");
    expect(html).toContain(`${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`);
    expect(html).toContain("Clear messages");
  });

  it("shows the at-cap caption only at 1000 entries, for both streams", () => {
    store.applyBatch(
      Array.from({ length: 999 }, (_, i) => ev("info", `cap-${i}`, "2026-12-06T15:04:05Z")),
    );
    const below = renderToString(() => createComponent(EventLog, {}));
    expect(below).not.toContain("Showing newest");
    store.applyBatch([ev("info", "cap-999"), ev("info", "cap-1000")]);
    const html = renderToString(() => createComponent(EventLog, {}));
    expect(html).toContain("Showing newest 1000 entries");
    expect(html.match(/Showing newest/g)).toHaveLength(1);
    for (let i = 0; i < 999; i++) {
      store.applyLog({ level: "info", message: `lcap-${i}`, timestamp: "2026-12-06T15:04:05Z" });
    }
    const belowLogs = renderToString(() => createComponent(EventLog, {}));
    expect(belowLogs.match(/Showing newest 1000 entries/g)).toHaveLength(1);
    store.applyLog({ level: "info", message: "lcap-999", timestamp: "2026-12-06T15:04:05Z" });
    store.applyLog({ level: "info", message: "lcap-1000", timestamp: "2026-12-06T15:04:05Z" });
    const withLogs = renderToString(() => createComponent(EventLog, {}));
    expect(withLogs.match(/Showing newest 1000 entries/g)).toHaveLength(2);
  });

  it("renders exactly one event and one log instead of empty states", () => {
    store.applyBatch([ev("info", "only-event")]);
    store.applyLog({ level: "info", message: "only-log", timestamp: "2026-12-06T15:04:05Z" });
    const html = renderToString(() => createComponent(EventLog, {}));
    expect(html).toContain("only-event");
    expect(html).toContain("only-log");
    expect(html).not.toContain("No events yet.");
    expect(html).not.toContain("No messages yet.");
  });

  it("renders empty states when nothing has streamed", () => {
    const html = renderToString(() => createComponent(EventLog, {}));
    expect(html).toContain("No events yet.");
    expect(html).toContain("No messages yet.");
    expect(html).toContain("Play Albion Online with Albion Lens open");
    expect(html).toContain("Notices and problems of Albion Lens itself");
    expect(html.match(/border-dashed/g)).toHaveLength(2);
    expect(html).toMatch(/<h3[^>]*id="eventlog-logs-heading"[^>]*>\s*App messages\s*<\/h3>/);
  });

  it("colors the events by their type", () => {
    const types = ["fame", "loot", "kill", "death", "respec", "zone", "warning", "debug"];
    store.applyBatch([...types, "info"].map((type) => ev(type, `${type}-msg`)));
    const html = renderToString(() => createComponent(EventLog, {}));
    const color = (type: string) => html.match(new RegExp(`class="([^"]*)">(<!--.*?-->)?${type}<`));
    for (const type of types) {
      expect(color(type)?.[1], type).toContain(`text-${type}`);
    }
    expect(color("info")?.[1]).toContain("text-mist");
  });
});
