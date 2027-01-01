// @vitest-environment jsdom

import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { MarketPriceDTO } from "./api";

const api = vi.hoisted(() => ({
  getMarketCategories: vi.fn(),
  searchItems: vi.fn(),
  getMarketPrices: vi.fn(),
  setDollars: vi.fn(async () => {}),
}));
vi.mock("./api", () => api);

import { applySnapshot, emptySnapshot } from "./store";
import Market, { ageText, bestPrices, RECENT_MS, RETRY_MS, TYPING_MS } from "./views/Market";

const NOW = Date.parse("2027-01-01T12:00:00Z");
const offer = (silver: number, hours = 1) => ({
  silver,
  at: new Date(NOW - hours * 3_600_000).toISOString(),
});
const price = (place: string, partial: Partial<MarketPriceDTO>): MarketPriceDTO => ({
  place,
  quality: 1,
  sell: null,
  buy: null,
  ...partial,
});
const BAG = { item: "T4_BAG", name: "T4 Adept's Bag" };
const CAPE = { item: "T4_CAPE", name: "T4 Adept's Cape" };

const leaf = (id: string, name: string) => ({ id, name, subs: [] });
const MENU = [
  {
    id: "weapons",
    name: "Weapons",
    subs: [
      { id: "weapons/axe", name: "Axe", subs: [leaf("weapons/axe/halberd", "Halberd")] },
      leaf("weapons/bow", "Bow"),
    ],
  },
  leaf("weaponsother", "Other"),
];

let dispose: (() => void) | undefined;

beforeEach(() => {
  vi.useFakeTimers();
  vi.setSystemTime(NOW);
  api.searchItems.mockResolvedValue({ items: [BAG, CAPE], more: false });
  api.getMarketPrices.mockResolvedValue([]);
  api.getMarketCategories.mockResolvedValue(MENU);
});

afterEach(() => {
  dispose?.();
  dispose = undefined;
  document.body.replaceChildren();
  vi.useRealTimers();
  vi.resetAllMocks();
  applySnapshot(emptySnapshot());
});

async function settle(ms = 0) {
  await vi.advanceTimersByTimeAsync(ms);
  flush();
}

function open() {
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(() => <Market />, root);
  flush();
}

const text = () => document.body.textContent ?? "";
const button = (label: string) =>
  [...document.querySelectorAll("button")].find((b) => b.textContent?.includes(label));
async function click(label: string) {
  button(label)?.click();
  flush();
  await settle();
}
function type(value: string) {
  const input = document.querySelector("input") as HTMLInputElement;
  input.value = value;
  input.dispatchEvent(new InputEvent("input", { bubbles: true }));
  flush();
}
function choose(index: number, value: string) {
  const select = document.querySelectorAll("select")[index];
  select.value = value;
  select.dispatchEvent(new Event("change", { bubbles: true }));
  flush();
}
const rows = () =>
  [...document.querySelectorAll("tbody tr")].map((tr) =>
    [...tr.querySelectorAll("td")].map((td) => td.textContent),
  );
const gold = () => [...document.querySelectorAll("td .text-gold-bright")].map((e) => e.textContent);

it("asks once the user stops writing, with the filters", async () => {
  open();
  expect(text()).toContain("Choose a category, or search");
  type("b");
  await settle(TYPING_MS - 1);
  type("bag");
  await settle(TYPING_MS - 1);
  expect(api.searchItems).not.toHaveBeenCalled();
  await settle(1);
  expect(api.searchItems.mock.calls).toEqual([["bag", "", 0, -1]]);
  expect(text()).not.toContain("Choose a category, or search");
  choose(1, "4");
  choose(2, "0");
  await settle(TYPING_MS);
  expect(api.searchItems.mock.calls.slice(1)).toEqual([["bag", "", 4, 0]]);
  expect(text()).not.toContain("Only the first");

  api.searchItems.mockResolvedValue({ items: [BAG], more: true });
  type("ba");
  await settle(TYPING_MS);
  expect(text()).toContain("Only the first 1.");
  api.searchItems.mockResolvedValue({ items: [], more: false });
  type("zz");
  await settle(TYPING_MS);
  expect(text()).toContain("Nothing found");
  api.searchItems.mockRejectedValue(new Error("no game"));
  type("zzz");
  await settle(TYPING_MS);
  expect(document.querySelector('[role="alert"]')?.textContent).toBe("no game");
  expect(text()).not.toContain("Nothing found"); // the items from before are gone
  expect(text()).not.toContain("Choose a category, or search");
  type("bag"); // and the error goes at once
  expect(document.querySelector('[role="alert"]')).toBeNull();
  type(" ");
  await settle(TYPING_MS);
  expect(text()).toContain("Choose a category, or search");
  expect(api.searchItems).toHaveBeenCalledTimes(5);
});

const menu = () =>
  [...document.querySelectorAll("nav button")].map(
    (b) =>
      `${b.textContent}${b.getAttribute("aria-expanded") ?? ""}${b.getAttribute("aria-current") ? "*" : ""}`,
  );

it("goes through the menu of the market", async () => {
  open();
  await settle();
  expect(menu()).toEqual(["Weapons▸false", "Other"]);
  await click("Weapons");
  expect(menu()).toEqual(["Weapons▾true*", "Axe▸false", "Bow", "Other"]);
  await click("Axe");
  await click("Halberd");
  expect(menu()).toEqual(["Weapons▾true", "Axe▾true", "Halberd*", "Bow", "Other"]);
  expect(api.searchItems.mock.calls).toEqual([
    ["", "weapons", 0, -1],
    ["", "weapons/axe", 0, -1],
    ["", "weapons/axe/halberd", 0, -1],
  ]);
  expect(button("Cape")).toBeDefined();
  choose(1, "4");
  await settle(TYPING_MS);
  expect(api.searchItems).toHaveBeenLastCalledWith("", "weapons/axe/halberd", 4, -1);

  await click("Halberd"); // closes it
  expect(menu()[1]).toBe("Axe▾true*");
  expect(api.searchItems).toHaveBeenLastCalledWith("", "weapons/axe", 4, -1);

  // A name is looked for everywhere, and a category forgets the name.
  type("bag");
  await settle(TYPING_MS);
  expect(menu()).toEqual(["Weapons▸false", "Other"]);
  expect(api.searchItems).toHaveBeenLastCalledWith("bag", "", 4, -1);
  await click("Other");
  expect(document.querySelector("input")?.value).toBe("");
  expect(api.searchItems).toHaveBeenLastCalledWith("", "weaponsother", 4, -1);
  expect(menu()).toEqual(["Weapons▸false", "Other*"]);
  await click("Other");
  expect(button("Cape")).toBeUndefined(); // nothing is chosen
});

it("waits for the game to be read", async () => {
  api.getMarketCategories.mockRejectedValueOnce(new Error("not started"));
  api.getMarketCategories.mockResolvedValueOnce([]);
  open();
  await settle();
  expect(text()).toContain("The menu comes from the installed game.");
  await settle(RETRY_MS);
  await settle(RETRY_MS);
  expect(menu()).toHaveLength(2);
  await settle(RETRY_MS * 3);
  expect(api.getMarketCategories).toHaveBeenCalledTimes(3);
});

it("stops asking once it is closed", async () => {
  api.getMarketCategories.mockResolvedValue([]);
  open();
  await settle();
  type("bag");
  dispose?.();
  dispose = undefined;
  await settle(RETRY_MS * 3);
  expect(api.getMarketCategories).toHaveBeenCalledTimes(1);
  expect(api.searchItems).not.toHaveBeenCalled();
});

it("does not ask again when the menu comes after it is closed", async () => {
  let late: (menu: unknown) => void = () => {};
  api.getMarketCategories.mockReturnValueOnce(
    new Promise((resolve) => {
      late = resolve;
    }),
  );
  open();
  dispose?.();
  dispose = undefined;
  late([]);
  await settle(RETRY_MS * 3);
  expect(api.getMarketCategories).toHaveBeenCalledTimes(1);
});

it.each(["answer", "error"])("leaves out an %s that comes after a newer search", async (kind) => {
  let late: (answer: unknown) => void = () => {};
  api.searchItems.mockReturnValueOnce(
    new Promise((resolve, reject) => {
      late = kind === "answer" ? resolve : reject;
    }),
  );
  open();
  type("cape");
  await settle(TYPING_MS);
  api.searchItems.mockResolvedValue({ items: [BAG], more: false });
  type("bag");
  await settle(TYPING_MS);
  late({ items: [CAPE], more: false });
  await settle();
  expect(button("Bag")).toBeDefined();
  expect(button("Cape")).toBeUndefined();
  expect(document.querySelector('[role="alert"]')).toBeNull();
});

it("shows the prices of each city, and marks the best recent ones", async () => {
  api.getMarketPrices.mockResolvedValue([
    price("Lymhurst", { quality: 2, sell: offer(50) }),
    price("Lymhurst", { sell: offer(4000, 0.5), buy: offer(2000) }),
    price("Martlock", { sell: offer(3000, 30), buy: offer(9000, 72) }),
    price("Thetford", { sell: offer(3500) }),
    price("Black Market", { sell: offer(3500), buy: offer(3600, 2) }),
    price("Bridgewatch", { sell: offer(3500, 48) }), // as cheap as the best one, but old
  ]);
  open();
  type("bag");
  await settle(TYPING_MS);
  await click("Bag");
  expect(api.getMarketPrices.mock.calls).toEqual([["Americas", "T4_BAG"]]);
  expect(rows()).toEqual([
    ["Lymhurst", "4,00030 min ago", "2,0001 h ago"],
    ["Martlock", "3,00030 h ago, old", "9,0003 days ago, old"],
    ["Thetford", "3,5001 h ago", "–"],
    ["Black Market", "3,5001 h ago", "3,6002 h ago"],
    ["Bridgewatch", "3,5002 days ago, old", "–"],
  ]);
  expect(gold()).toEqual(["3,500", "3,600"]);
  expect(button("Bag")?.getAttribute("aria-pressed")).toBe("true");
  expect([...document.querySelectorAll("fieldset button")].map((b) => b.textContent)).toEqual([
    "Normal",
    "Good",
  ]);
  await click("Good");
  expect(rows()).toEqual([["Lymhurst", "501 h ago", "–"]]);

  // The chosen quality may not be there on another server.
  api.getMarketPrices.mockResolvedValue([price("Thetford", { quality: 3, sell: offer(8) })]);
  choose(0, "Asia");
  await settle();
  expect(rows()).toEqual([["Thetford", "81 h ago", "–"]]);
  expect(document.querySelector("fieldset")).toBeNull(); // only one quality

  // The prices stay without a search, and nothing tells to choose an item.
  type("");
  await settle(TYPING_MS);
  expect(button("Cape")).toBeUndefined();
  expect(rows()).toHaveLength(1);
  expect(text()).not.toContain("Choose a category, or search");
});

it("asks again for another server or item, and never mixes the answers", async () => {
  applySnapshot({ ...emptySnapshot(), server: { name: "Europe", known: true } });
  let late: (answer: unknown) => void = () => {};
  api.getMarketPrices.mockReturnValueOnce(
    new Promise((resolve) => {
      late = resolve;
    }),
  );
  open();
  expect(document.querySelector("select")?.value).toBe("Europe");
  type("a");
  await settle(TYPING_MS);
  await click("Bag");
  expect(text()).toContain("Looking for prices…");
  await click("Cape");
  late([price("Lymhurst", { sell: offer(1) })]);
  await settle();
  expect(rows()).toEqual([]);
  expect(text()).toContain("No known price.");
  choose(0, "Asia");
  await settle();
  // Another server of the game does not change what the user chose.
  applySnapshot({ ...emptySnapshot(), server: { name: "Americas", known: true } });
  flush();
  expect(document.querySelector("select")?.value).toBe("Asia");
  expect(api.getMarketPrices.mock.calls).toEqual([
    ["Europe", "T4_BAG"],
    ["Europe", "T4_CAPE"],
    ["Asia", "T4_CAPE"],
  ]);
});

it.each(["prices", "error"])("leaves out the %s of the server from before", async (kind) => {
  let late: (answer: unknown) => void = () => {};
  api.getMarketPrices.mockReturnValueOnce(
    new Promise((resolve, reject) => {
      late = kind === "prices" ? resolve : reject;
    }),
  );
  open();
  type("bag");
  await settle(TYPING_MS);
  await click("Bag");
  api.getMarketPrices.mockResolvedValue([price("Lymhurst", { sell: offer(7) })]);
  choose(0, "Asia");
  await settle();
  late([price("Martlock", { sell: offer(1) })]);
  await settle();
  expect(rows()).toEqual([["Lymhurst", "71 h ago", "–"]]);
  expect(document.querySelector('[role="alert"]')).toBeNull();
});

it("tells why there is no answer, and tries again", async () => {
  api.getMarketPrices.mockRejectedValueOnce(new Error("offline"));
  open();
  type("bag");
  await settle(TYPING_MS);
  await click("Bag");
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("offline");
  api.getMarketPrices.mockResolvedValue([price("Lymhurst", { sell: offer(7) })]);
  await click("Try again");
  expect(rows()).toHaveLength(1);
  expect(document.querySelector('[role="alert"]')).toBeNull();
});

it("knows what is recent", () => {
  const at = (ms: number) => ({ silver: 5, at: new Date(NOW - ms).toISOString() });
  const best = (ms: number) => bestPrices([price("Lymhurst", { sell: at(ms), buy: at(ms) })], NOW);
  expect(RECENT_MS).toBe(86_400_000); // the page says 24 hours
  expect(best(RECENT_MS)).toEqual({ sell: 5, buy: 5 });
  expect(best(RECENT_MS + 1)).toEqual({ sell: undefined, buy: undefined });
  expect([0, 59.5, 60, 47.9 * 60, 48 * 60, 71 * 60].map((m) => ageText(m * 60_000))).toEqual([
    "0 min ago",
    "59 min ago",
    "1 h ago",
    "47 h ago",
    "2 days ago",
    "2 days ago",
  ]);
});

// The clock of the computer may be behind.
it("never shows a negative age", async () => {
  api.getMarketPrices.mockResolvedValue([price("Lymhurst", { sell: offer(7, -0.5) })]);
  open();
  type("bag");
  await settle(TYPING_MS);
  await click("Bag");
  expect(rows()).toEqual([["Lymhurst", "70 min ago", "–"]]);
});
