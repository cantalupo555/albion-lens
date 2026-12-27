// @vitest-environment jsdom

import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

vi.mock("./api", () => ({
  onSnapshot: () => () => {},
  onEvents: () => () => {},
  onLog: () => () => {},
  getSnapshot: () => new Promise(() => {}),
  setDebug: vi.fn(),
  setDebugHidden: vi.fn(),
  chooseGameFolder: vi.fn(),
}));

import App from "./App";
import { applySnapshot, emptySnapshot, setActiveView } from "./store";

let dispose: () => void;

beforeEach(() => {
  setActiveView("dashboard");
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(() => <App />, root);
  flush();
});

afterEach(() => {
  dispose();
  document.body.replaceChildren();
  applySnapshot(emptySnapshot());
  flush();
});

const main = () => document.querySelector("main")?.textContent;
const page = (view: string) => document.querySelector(`button[data-view="${view}"]`);
const marked = () =>
  [...document.querySelectorAll<HTMLElement>("[aria-current]")].map((button) => [
    button.dataset.view,
    button.getAttribute("aria-current"),
  ]);
const announced = () => document.querySelector('p[role="status"]')?.textContent;

function click(text: string) {
  [...document.querySelectorAll<HTMLButtonElement>("main button")]
    .find((button) => button.textContent?.includes(text))
    ?.click();
  flush();
}

function press(key: string) {
  window.dispatchEvent(new KeyboardEvent("keydown", { key }));
  flush();
}

it("opens from Settings, changes page, and goes back", () => {
  expect(marked()).toEqual([["dashboard", "page"]]);
  press("3");
  expect(main()).not.toContain("Packets/sec");
  expect(marked()).toEqual([["settings", "page"]]);
  click("Open diagnostics");
  expect(announced()).toBe("Event Log");
  expect(main()).toContain("No events yet.");
  expect(marked()).toEqual([
    ["settings", "true"],
    ["eventlog", "page"],
  ]);
  click("Debug Filter");
  expect(announced()).toBe("Debug Filter");
  expect(main()).toContain("No debug codes counted yet.");
  expect(main()).not.toContain("No events yet.");
  expect(marked()).toEqual([
    ["settings", "true"],
    ["debugfilter", "page"],
  ]);
  click("← Settings");
  expect(announced()).toBe("Settings");
  expect(marked()).toEqual([["settings", "page"]]);
  expect(page("eventlog")).toBeNull();
});

it("opens by the shortcuts from any page and moves the focus there", () => {
  for (const [key, view] of [
    ["6", "debugfilter"],
    ["2", "eventlog"],
    ["5", "dungeons"],
    ["2", "eventlog"],
  ] as const) {
    press(key);
    expect(page(view)).not.toBeNull();
    expect(document.activeElement).toBe(page(view));
    expect(page(view)?.getAttribute("aria-keyshortcuts")).toBe(key);
    expect(page(view)?.querySelector("kbd")?.textContent).toBe(key);
  }
});

it("shows the counters and whether discovery is on", () => {
  const facts = () =>
    [...document.querySelectorAll("main dl > div")].map((fact) =>
      [...fact.children].map((part) => part.textContent),
    );
  press("2");
  expect(facts()).toContainEqual(["Discovery", "Disabled"]);
  applySnapshot({
    ...emptySnapshot(),
    discovery: true,
    parser: {
      packets_received: 12345,
      packets_processed: 11111,
      packets_malformed: 222,
      events_decoded: 3333,
      events_dropped: 9,
      packets_per_second: 12.6,
      uptime_seconds: 3661,
    },
  });
  flush();
  expect(facts()).toEqual([
    ["Uptime", "1h 01m"],
    ["Packets/sec", "13"],
    ["Received", "12,345"],
    ["Dropped", "9"],
    ["Discovery", "Enabled"],
  ]);
});
