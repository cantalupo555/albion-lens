// @vitest-environment jsdom

import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import CharacterNotice from "./components/CharacterNotice";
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
        <CharacterNotice />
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
const values = () => [...document.querySelectorAll("dd")];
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

it("lists the pages without groups, under the logo", () => {
  open();
  const buttons = [...document.querySelectorAll<HTMLButtonElement>("nav button")];
  expect(document.querySelector("nav")?.textContent).toBe(
    buttons.map((button) => button.textContent).join(""),
  );
  expect(document.querySelector("aside img")?.getAttribute("src")).toMatch(/appicon|^data:/);
  const gold = buttons.filter((button) => button.classList.contains("bg-gold"));
  expect(gold.map((button) => button.dataset.view)).toEqual(["dashboard"]);
  expect(page("dungeons")?.className).toContain("text-mist");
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
    ["Character", "Character not detected yet"],
    ["Server", "Server unknown"],
    ["Zone", "Map not detected yet"],
  ]);
  expect(values().every((value) => value.classList.contains("text-mist"))).toBe(true);
  const labels = [...document.querySelectorAll("dt")];
  expect(labels.every((label) => label.classList.contains("sr-only"))).toBe(true);
  // Each one has its place in the grid, whichever of them are there.
  const places = labels.map((label) => label.parentElement?.className.match(/row-start-\d/)?.[0]);
  expect(places).toEqual(["row-start-1", "row-start-2", "row-start-2"]);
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
  expect(values().some((value) => value.classList.contains("text-mist"))).toBe(false);
  expect(values().map((value) => value.title)).toEqual(["Tester", "Europe", "Elms"]); // may be cut
  expect(status?.textContent).toBe("Online");
  expect(status?.querySelector("span")?.className).toContain("bg-emerald-400");
});

it("shows the version once it is known", () => {
  const version = () => document.querySelector('[title="Version of Albion Lens"]')?.textContent;
  open();
  expect(version()).toBeUndefined();
  applySnapshot({ ...emptySnapshot(), version: "0.12.0" });
  flush();
  expect(version()).toBe("v0.12.0");
  applySnapshot({ ...emptySnapshot(), version: "dev" });
  flush();
  expect(version()).toBe("Dev build");
});

it("shows the silver and the gold once the game told them", () => {
  open();
  expect(facts().map(([label]) => label)).toEqual(["Character", "Server", "Zone"]);
  for (const [balance, silver, gold] of [
    [{ silver: 3973621, gold: 150 }, "3,973,621", "150"],
    [{ silver: 0, gold: 0 }, "0", "0"],
  ] as const) {
    applySnapshot({ ...emptySnapshot(), balance });
    flush();
    expect(facts().slice(3)).toEqual([
      ["Silver", silver],
      ["Gold", gold],
    ]);
    const gray = values().map((value) => value.classList.contains("text-mist"));
    expect(gray.slice(3)).toEqual([false, false]);
  }
});

it("uses the pictures of the game once it is found", () => {
  const pictures = () => [...document.querySelectorAll<HTMLImageElement>("header img")];
  const sources = () => pictures().map((img) => `${img.alt} ${img.getAttribute("src")}`);
  const balance = { silver: 1, gold: 2 };
  applySnapshot({ ...emptySnapshot(), balance });
  open();
  expect(sources()).toEqual([]);
  expect(document.querySelector("header")?.textContent).toContain("Silver1Gold2");
  const amounts = () => [...document.querySelectorAll("header dt")].slice(3);
  const label = amounts()[0]?.querySelector("span");
  expect(label?.className).toContain("text-mist");
  const found = { ...emptySnapshot(), balance, game_data: { folder: "game", items: 1 } };
  applySnapshot(found);
  flush();
  const gold = "Gold /game-icons/icon_gold.png";
  expect(sources()).toEqual(["Silver /game-icons/icon_silver.png", gold]);
  // The game's pictures have up to 512 pixels, and stand beside the number.
  expect(pictures().every((img) => img.classList.contains("size-8"))).toBe(true);
  expect(amounts().every((dt) => dt.parentElement?.className.includes("flex items-center"))).toBe(
    true,
  );
  pictures()[0]?.dispatchEvent(new Event("error"));
  flush();
  expect(sources()).toEqual([gold]);
  expect(document.querySelector("header")?.textContent).toContain("Silver1");
  applySnapshot({ ...found, balance: { silver: 5, gold: 2 } });
  flush();
  expect(sources()).toEqual([gold]); // not asked again with each snapshot
  applySnapshot({ ...emptySnapshot(), balance });
  flush();
  applySnapshot(found);
  flush();
  expect(sources()).toHaveLength(2); // another folder may have it
});

it("shows who is in the party after a click", () => {
  const button = () => document.querySelector<HTMLButtonElement>("header dd button");
  const names = () => [...document.querySelectorAll("header li")].map((li) => li.textContent);
  const hero = { name: "Hero", self: true };
  const added = vi.spyOn(document, "addEventListener");
  open();
  for (const party of [[], [hero]]) {
    applySnapshot({ ...emptySnapshot(), party });
    flush();
    expect(button()).toBeNull();
  }
  const party = [hero, { name: "Ann", self: false }, { name: "", self: false }];
  applySnapshot({ ...emptySnapshot(), party });
  flush();
  expect(facts()[3]).toEqual(["Party", "3 players"]);
  expect(button()?.title).toBe("Hero (you)\nAnn\nName not known yet");
  expect(button()?.getAttribute("aria-expanded")).toBe("false");
  expect(names()).toEqual([]);

  const press = () => {
    button()?.click();
    flush();
  };
  press();
  expect(button()?.getAttribute("aria-expanded")).toBe("true");
  expect(names()).toEqual(["Hero (you)", "Ann", "Name not known yet"]);
  const has = (name: string) =>
    [...document.querySelectorAll("header li")].map((li) => li.classList.contains(name));
  expect(has("text-gold-bright")).toEqual([true, false, false]);
  expect(has("text-mist")).toEqual([false, false, true]);
  applySnapshot({ ...emptySnapshot(), party: [hero, { name: "Bob", self: false }] });
  flush();
  expect(names()).toEqual(["Hero (you)", "Bob"]); // still open after an update
  press();
  expect(names()).toEqual([]);

  press();
  document.querySelector("header li")?.dispatchEvent(new Event("pointerdown", { bubbles: true }));
  flush();
  expect(names()).toHaveLength(2);
  document.body.dispatchEvent(new Event("pointerdown", { bubbles: true }));
  flush();
  expect(names()).toEqual([]);

  press();
  button()?.blur();
  document.body.dispatchEvent(new KeyboardEvent("keydown", { key: "Tab", bubbles: true }));
  flush();
  expect(names()).toHaveLength(2);
  expect(document.activeElement).not.toBe(button());
  button()?.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
  flush();
  expect(names()).toEqual([]);
  expect(document.activeElement).toBe(button());

  // Closed, it leaves the keyboard alone.
  button()?.blur();
  const pressed = () => new KeyboardEvent("keydown", { key: "Escape", bubbles: true });
  document.body.dispatchEvent(pressed());
  expect(document.activeElement).not.toBe(button());

  // Without a party, nothing keeps listening.
  const removed = vi.spyOn(document, "removeEventListener");
  applySnapshot(emptySnapshot());
  flush();
  const own = ([type]: unknown[]) => type === "keydown" || type === "pointerdown";
  expect(removed.mock.calls.filter(own)).toHaveLength(2);
  expect(removed.mock.calls.filter(own)).toEqual(added.mock.calls.filter(own));
  removed.mockRestore();
  added.mockRestore();
});

it("tells how to be recognized until the character is known", () => {
  const notice = () => document.querySelector("#character-notice");
  open();
  expect(notice()).toBeNull(); // the game is closed
  const live = document.querySelector('header ~ [role="status"]');
  expect(live?.textContent).toBe(""); // there from the start, to be read when it fills
  applySnapshot({ ...emptySnapshot(), online: true });
  flush();
  expect(live?.contains(notice())).toBe(true);
  expect([...(notice()?.querySelectorAll("p") ?? [])].map((p) => p.textContent)).toEqual([
    "Albion Lens does not know yet which character you are playing.",
    "Any of these in the game can tell:",
    "If you played with Albion Lens closed, gain some fame and also open your profile.",
  ]);
  const ways = [...document.querySelectorAll("#character-notice li")].map((li) => li.textContent);
  expect(ways).toHaveLength(5);
  for (const way of ["silver", "fame", "profile", "party", "Change maps"]) {
    expect(ways.filter((text) => text?.includes(way))).toHaveLength(1);
  }
  expect(facts()[2]).toEqual(["Zone", "Change maps to see the map"]);
  setActiveView("damage"); // has its own hints
  flush();
  expect(notice()).toBeNull();
  setActiveView("loot");
  flush();
  expect(notice()).not.toBeNull();
  applySnapshot({ ...emptySnapshot(), online: true, player: "Hero" });
  flush();
  expect(notice()).toBeNull();
  expect(facts()[2]).toEqual(["Zone", "Change maps to see the map"]); // still not known
});
