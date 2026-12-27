// @vitest-environment jsdom

import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import Sidebar from "./components/Sidebar";
import TopBar from "./components/TopBar";
import { activeView, applySnapshot, emptySnapshot, setActiveView } from "./store";

let dispose: (() => void) | undefined;
let saved: Map<string, string>;

beforeEach(() => {
  saved = new Map();
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => saved.get(key) ?? null,
    setItem: (key: string, value: string) => saved.set(key, value),
  });
});

function open() {
  dispose?.();
  document.body.replaceChildren();
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(
    () => (
      <>
        <Sidebar />
        <TopBar />
      </>
    ),
    root,
  );
  flush();
}

afterEach(() => {
  dispose?.();
  dispose = undefined;
  document.body.replaceChildren();
  vi.unstubAllGlobals();
  applySnapshot(emptySnapshot());
  setActiveView("dashboard");
  flush();
});

const toggle = () => document.querySelector<HTMLButtonElement>("aside button[aria-label]");
const page = (view: string) =>
  document.querySelector<HTMLButtonElement>(`button[data-view="${view}"]`);
const facts = () =>
  [...document.querySelectorAll("dt")].map((dt) => [
    dt.textContent,
    dt.nextElementSibling?.textContent,
  ]);

it("opens a page and marks it as the current one", () => {
  open();
  page("dungeons")?.click();
  flush();
  expect(activeView()).toBe("dungeons");
  expect(page("dungeons")?.getAttribute("aria-current")).toBe("page");
  expect(page("dashboard")?.hasAttribute("aria-current")).toBe(false);
});

it("collapses, keeps the names of the pages, and remembers it", () => {
  open();
  expect(toggle()?.getAttribute("aria-label")).toBe("Collapse sidebar");
  expect(page("zone")?.hasAttribute("title")).toBe(false);
  toggle()?.click();
  flush();
  for (let i = 0; i < 2; i++) {
    expect(toggle()?.getAttribute("aria-label")).toBe("Expand sidebar");
    expect(page("zone")?.textContent).toBe("Map history");
    expect(page("zone")?.querySelector("span")?.className).toBe("sr-only");
    expect(page("zone")?.title).toBe("Map history (4)");
    open(); // as in the next start
  }
  toggle()?.click();
  flush();
  open();
  expect(toggle()?.getAttribute("aria-label")).toBe("Collapse sidebar");
  expect(page("zone")?.textContent).toBe("Map history4");
});

it("collapses even when nothing can be stored", () => {
  const broken = () => {
    throw new Error("denied");
  };
  vi.stubGlobal("localStorage", { getItem: broken, setItem: broken });
  open();
  toggle()?.click();
  flush();
  expect(toggle()?.getAttribute("aria-label")).toBe("Expand sidebar");
});

it("tells who is playing and where", () => {
  applySnapshot({ ...emptySnapshot(), server: { name: "Nowhere", known: false } });
  open();
  expect(facts()).toEqual([
    ["Character", "Not detected yet"],
    ["Server", "Unknown"],
    ["Zone", "Not detected yet"],
  ]);
  const status = document.querySelector('header [role="status"]');
  expect(status?.textContent).toBe("Offline");
  expect(status?.querySelector("span")?.className).toContain("bg-mist");
  applySnapshot({
    ...emptySnapshot(),
    player: "Tester",
    online: true,
    server: { name: "Europe", known: true },
    zone: { ...emptySnapshot().zone, display: "Elms" },
  });
  flush();
  expect(facts()).toEqual([
    ["Character", "Tester"],
    ["Server", "Europe"],
    ["Zone", "Elms"],
  ]);
  expect(status?.textContent).toBe("Online");
  expect(status?.querySelector("span")?.className).toContain("bg-emerald-400");
});
