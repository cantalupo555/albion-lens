// @vitest-environment jsdom

import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { LootDTO, LootTotalsDTO } from "./api";

const api = vi.hoisted(() => ({
  exportOthersLoot: vi.fn(),
  getLoot: vi.fn(),
  setDollars: vi.fn(async () => {}),
}));
vi.mock("./api", () => api);

import { setDollarsShown } from "./dollars";
import { formatDateTime } from "./format";
import { REFRESH_MS } from "./history";
import { applySnapshot, emptySnapshot } from "./store";
import Loot from "./views/Loot";

// Written by the backend's test, so that both sides agree on the format.
const read = (): LootDTO =>
  JSON.parse(
    readFileSync(
      fileURLToPath(new URL("../../../../internal/gui/testdata/loot.json", `file://${__filename}`)),
      "utf8",
    ),
  );

let dispose: (() => void) | undefined;

beforeEach(() => {
  localStorage.clear();
  vi.useFakeTimers();
});

afterEach(() => {
  dispose?.();
  dispose = undefined;
  document.body.replaceChildren();
  vi.useRealTimers();
  api.getLoot.mockReset();
  api.exportOthersLoot.mockReset();
  applySnapshot(emptySnapshot());
});

async function settle(ms = 0) {
  await vi.advanceTimersByTimeAsync(ms);
  flush();
}

async function open(data: LootDTO) {
  api.getLoot.mockResolvedValue(data);
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(() => <Loot />, root);
  flush();
  await settle();
}

const text = () => document.body.textContent ?? "";
const click = (label: string) => {
  [...document.querySelectorAll("button")].find((b) => b.textContent === label)?.click();
  flush();
};
const cards = () =>
  [...document.querySelectorAll(".grid > div")].map((card) =>
    [...card.querySelectorAll("p")].map((p) => p.textContent),
  );
const table = (id: string) =>
  [...document.querySelectorAll(`section[aria-labelledby="${id}"] table tr`)].map((row) =>
    [...row.children].map((cell) => cell.textContent?.replace("🎒", "")),
  );

const press = (label: string) => {
  click(label);
  const on = [...document.querySelectorAll('[aria-pressed="true"]')].map((b) => b.textContent);
  expect(on).toEqual([label]);
};

it("shows today first, with totals and what was taken last on top", async () => {
  await open(read());
  expect(cards()).toEqual([
    ["Estimated value", "12,213", "Without 12 of unknown value"],
    ["Value per hour", "73,278", "Silver, in 10m 0s without long pauses"],
    ["Most valuable item", "name of T5_SPEAR", "11,949 silver each"],
    ["Items", "25", "From mobs, chests and players"],
  ]);
  const rows = table("loot-items");
  expect(rows.map((row) => row.slice(0, 7))).toEqual([
    ["Item", "Quality", "Amount", "Est. value", "Black Market", "From", "Map"],
    ["name of T4_SOUL", "–", "2", "158", "–", "name of @MOB_KEEPER", "9999-X"],
    ["name of T4_RUNE", "–", "10", "105", "–", "name of @MOB_KEEPER", "9999-X"],
    ["name of T5_SPEAR", "Normal", "1", "11,949", "15,000", "name of SOLO_CHEST", "Random Dungeon"],
    ["name of T1_TOME", "–", "12", "–", "–", "name of SOLO_CHEST", "Random Dungeon"],
  ]);
  expect(rows[0]?.[7]).toBe("When");
  expect(rows[1]?.[7]).toBe(formatDateTime("2026-12-28T09:02:00Z")); // the last one, not the first
  const icons = [...document.querySelectorAll("img")].map((img) => img.getAttribute("src"));
  expect(icons[0]).toBe("/icons/T4_SOUL.png");
});

it("tells what is worth more on the Black Market", async () => {
  await open(read());
  const gold = () =>
    [...document.querySelectorAll("td.num.text-gold-bright")].map((cell) => cell.textContent);
  expect(text()).toContain(
    "1 item is worth about 3,051 silver more on the Black Market, before taxes.",
  );
  expect(gold()).toEqual(["15,000"]);
  press("All"); // also has one that is worth less there
  expect(text()).toContain("12,000");
  expect(gold()).toEqual(["15,000"]);
  press("Last session");
  expect(text()).not.toContain("on the Black Market, before taxes");
  dispose?.();
  document.body.replaceChildren();
  const data = read();
  Object.assign(data.characters[0]?.periods.today as LootTotalsDTO, { black_market_items: 2 });
  const records = data.characters[0]?.records ?? [];
  Object.assign(records[1] as object, { black_market: records[1]?.value }); // the same in both
  Object.assign(records[3] as object, { black_market: 500 }); // without a common value
  await open(data);
  press("Today");
  expect(table("loot-items").map((row) => row[4])).toEqual([
    "Black Market",
    "–",
    "105",
    "15,000",
    "500",
  ]);
  expect(gold()).toEqual(["15,000"]);
  expect(text()).toContain("2 items are worth about 3,051 silver more");
  click("Others' loot");
  expect(text()).not.toContain("silver more on");
  expect(table("loot-items")[0]).not.toContain("Black Market");
});

it("tells the value in dollars, only with the prices of the same server", async () => {
  const on = (server: string, known = true) => {
    const dollars = {
      premium_usd: 14.95,
      premium_silver: 37_076_250,
      gold_price: 9887,
      seen_at: "2027-01-01T03:37:08Z",
    };
    applySnapshot({ ...emptySnapshot(), server: { name: server, known }, dollars });
    flush();
  };
  const data = read();
  const today = data.characters[0]?.periods.today as LootTotalsDTO;
  Object.assign(today, { value: 7_144_669, active_ms: 5_473_000 });
  Object.assign(today.best as object, { value: 1_224_951 });
  await open(data);
  on("Europe");
  expect(cards().slice(0, 3)).toEqual([
    ["Estimated value", "7,144,669", "≈ US$2.88", "Without 12 of unknown value"],
    ["Value per hour", "4,699,581", "≈ US$1.89", "Silver, in 1h 31m 13s without long pauses"],
    ["Most valuable item", "name of T5_SPEAR", "1,224,951 silver each (≈ US$0.49)"],
  ]);
  expect(cards()[3]).toHaveLength(3);
  on("Asia");
  expect(text()).not.toContain("US$");
  const worthless = structuredClone(data);
  const totals = worthless.characters[0]?.periods.today as LootTotalsDTO;
  Object.assign(totals, { value: 0, best: null });
  api.getLoot.mockResolvedValue(worthless);
  await settle(REFRESH_MS);
  on("Europe");
  expect(cards()[0]).toEqual(["Estimated value", "0", "Without 12 of unknown value"]);
  api.getLoot.mockResolvedValue(data);
  await settle(REFRESH_MS);
  on("Europe", false);
  expect(text()).not.toContain("US$");
  on("Europe");
  setDollarsShown(false);
  flush();
  expect(text()).not.toContain("US$");
  setDollarsShown(true);
  flush();
  expect(text()).toContain("≈ US$2.88");
});

it("changes the period", async () => {
  await open(read());
  const counts = ["Last session", "7 days", "30 days", "All", "Today"].map((label) => {
    press(label);
    return [cards()[3]?.[1], table("loot-items").length - 1];
  });
  expect(counts).toEqual([
    ["2", 1],
    ["26", 5],
    ["28", 7],
    ["30", 9],
    ["25", 4],
  ]);
  press("All");
  expect(table("loot-items").at(-1)?.slice(0, 7)).toEqual([
    "name of T4_BAG",
    "Outstanding",
    "1",
    "20,000",
    "12,000",
    "name of Rival",
    "Unknown",
  ]);
});

it("changes the character, and shows no value when none is known", async () => {
  await open(read());
  const select = document.querySelector("select") as HTMLSelectElement;
  select.value = "Asia/Alt";
  select.dispatchEvent(new Event("change", { bubbles: true }));
  flush();
  expect(text()).toContain("No loot in this period.");
  expect(text()).toContain("Alt has a history since 2026-12-01");
  press("30 days");
  expect(cards().map((card) => card.slice(1))).toEqual([
    ["–", "Without 3 of unknown value"],
    ["–", "Silver, in 0s without long pauses"],
    ["–", "No known value"],
    ["3", "From mobs, chests and players"],
  ]);
});

it("tells when the list does not have all of them", async () => {
  const data = read();
  data.characters[0]?.records.splice(3);
  await open(data);
  expect(text()).toContain("The last 3 of 4.");
  press("Last session");
  expect(text()).not.toContain("The last");
});

it("does not tell so when the list has all of them", async () => {
  await open(read());
  press("All");
  expect(table("loot-items")).toHaveLength(10);
  expect(text()).not.toContain("The last");
});

it("follows the loot, and keeps the last one when reading fails", async () => {
  await open(read());
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("Americas: cannot read");
  const next = read();
  next.error = "";
  const hero = next.characters[0];
  if (hero?.records[0]) {
    hero.periods.today.amount = 26;
    hero.records[0].amount = 3;
  }
  api.getLoot.mockResolvedValue(next);
  await settle(REFRESH_MS);
  expect(document.querySelector('[role="alert"]')).toBeNull();
  expect(cards()[3]?.[1]).toBe("26");
  expect(table("loot-items")[1]?.[2]).toBe("3");
  api.getLoot.mockRejectedValue(new Error("gone"));
  await settle(REFRESH_MS);
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("gone");
  expect(cards()[3]?.[1]).toBe("26");
});

it("explains an empty history", async () => {
  await open({ characters: [], error: "" });
  expect(text()).toContain("No loot yet.");
  expect(document.querySelector("select")).toBeNull();
});

it("asks for no icon of an unknown item, and gives no rate for a short time", async () => {
  const data = read();
  const hero = data.characters[0];
  if (hero?.records[0]) {
    hero.records[0].item = "#979";
    hero.periods.today.active_ms = 59_999;
  }
  await open(data);
  const icons = [...document.querySelectorAll("img")].map((img) => img.getAttribute("src"));
  expect(icons[0]).toBe("/icons/T4_RUNE.png"); // of the second row
  expect(cards()[1]?.[1]).toBe("–");
});

it("gives the rate from one minute on, but not without a known value", async () => {
  const rate = async (change: (today: LootTotalsDTO) => void) => {
    const data = read();
    const today = data.characters[0]?.periods.today as LootTotalsDTO;
    today.active_ms = 60_000;
    change(today);
    await open(data);
    const value = cards()[1]?.[1];
    dispose?.();
    document.body.replaceChildren();
    return value;
  };
  expect(await rate(() => {})).toBe("732,780");
  expect(await rate((today) => Object.assign(today, { value: 0, unvalued: today.amount }))).toBe(
    "–",
  );
});

it("tells when the source is not known", async () => {
  const data = read();
  if (data.characters[0]?.records[0]) {
    data.characters[0].records[0].from_name = "";
  }
  await open(data);
  expect(table("loot-items")[1]?.[5]).toBe("Unknown");
});

const search = (value: string) => {
  const input = document.querySelector('input[type="search"]') as HTMLInputElement;
  input.value = value;
  input.dispatchEvent(new Event("input", { bubbles: true }));
  flush();
};
const pickTier = (value: string) => {
  const select = [...document.querySelectorAll("select")].at(-1) as HTMLSelectElement;
  select.value = value;
  select.dispatchEvent(new Event("change", { bubbles: true }));
  flush();
};
const found = () => ({
  items: table("loot-items")
    .slice(1)
    .map((row) => row[0]?.replace("name of ", "")),
  status: document.querySelector('[aria-labelledby="loot-items"] [role="status"]')?.textContent,
});

it("searches by item, quality, source and map, and by tier", async () => {
  await open(read());
  const all = ["T4_SOUL", "T4_RUNE", "T5_SPEAR", "T1_TOME"];
  const tiers = [...document.querySelectorAll("select:last-of-type option")];
  expect(tiers.slice(-9).map((o) => [o.getAttribute("value"), o.textContent])).toEqual([
    ["", "All"],
    ...["1", "2", "3", "4", "5", "6", "7", "8"].map((t) => [t, `T${t}`]),
  ]);
  expect(found()).toEqual({ items: all, status: "" });
  search("  RÚNE ");
  expect(found()).toEqual({ items: ["T4_RUNE"], status: "Found 10 items, 105 silver" });
  search("random solo_chest"); // words of two columns
  expect(found()).toEqual({
    items: ["T5_SPEAR", "T1_TOME"],
    status: "Found 13 items, 11,949 silver, without 12 of unknown value",
  });
  search("rune normal"); // each word is in another row
  expect(found()).toEqual({ items: [], status: "Nothing found" });
  search("normal");
  expect(found()).toEqual({ items: ["T5_SPEAR"], status: "Found 1 item, 11,949 silver" });
  search("solo_chest");
  pickTier("1");
  expect(found()).toEqual({ items: ["T1_TOME"], status: "Found 12 items, unknown value" });
  pickTier("4");
  expect(found()).toEqual({ items: [], status: "Nothing found" });
  search("");
  expect(found()).toEqual({
    items: ["T4_SOUL", "T4_RUNE"],
    status: "Found 12 items, 263 silver",
  });
  pickTier("");
  expect(found()).toEqual({ items: all, status: "" });
});

it("keeps the search when the period changes and new loot comes", async () => {
  await open(read());
  search("rune");
  press("All");
  expect(found().items).toEqual(Array(5).fill("T4_RUNE"));
  const next = read();
  const record = next.characters[0]?.records[1];
  if (record) {
    record.amount = 11;
  }
  api.getLoot.mockResolvedValue(next);
  await settle(REFRESH_MS);
  expect(table("loot-items")[1]?.[2]).toBe("11");
  expect((document.querySelector('input[type="search"]') as HTMLInputElement).value).toBe("rune");
});

it("searches what the table shows, and not the codes", async () => {
  const data = read();
  const record = data.characters[0]?.records[0];
  if (record) {
    record.item_name = "Adept's Soul";
    record.from_name = "";
    record.map_name = "Máwar Gorge";
  }
  await open(data);
  const rows = () => table("loot-items").length - 1;
  for (const [text, want] of [
    ["adept", 1],
    ["mawar", 1],
    ["unknown", 1], // the source
    ["t4_soul", 0],
    ["@mob_keeper", 1], // only the rune
    ["9999-x", 1], // only the rune
  ] as const) {
    search(text);
    expect([text, rows()]).toEqual([text, want]);
  }
  search("  ");
  expect(rows()).toBe(4);
  expect(found().status).toBe("");
  search("unknown");
  press("All");
  expect(table("loot-items").at(-1)?.[6]).toBe("Unknown"); // the map
});

const tab = (label: string) => {
  click(label);
  const on = [...document.querySelectorAll('[role="tab"][aria-selected="true"]')];
  expect(on.map((b) => b.textContent)).toEqual([label]);
  const panel = document.querySelector('[role="tabpanel"]');
  expect(panel?.getAttribute("aria-labelledby")).toBe(on[0]?.id);
};

it("keeps what others took in a tab of its own", async () => {
  await open(read());
  expect(document.querySelector("#loot-takers")).toBeNull();
  expect(text()).not.toContain("Ally");
  tab("Others' loot");
  expect(cards()).toEqual([]);
  expect(table("loot-takers")).toEqual([
    ["Player", "Guild", "Items", "Est. value", "Last"],
    ["Ally", "–", "6", "–", formatDateTime("2026-12-28T09:04:00Z")],
    ["Rival", "[ABC] Wolves", "6", "–", formatDateTime("2026-12-28T09:01:00Z")],
  ]);
  const heads = ["Looted by", "Guild", "Item", "Amount", "Est. value", "From", "Map", "When"];
  const today = [
    ["Ally", "–", "name of T4_RUNE", "5", "–", "name of @MOB_KEEPER", "9999-X"],
    ["Ally", "–", "name of T4_SOUL", "1", "–", "name of Rival", "9999-X"],
    ["Rival", "[ABC] Wolves", "name of T4_RUNE", "6", "–", "name of @MOB_KEEPER", "9999-X"],
  ];
  expect(table("loot-items")[0]).toEqual(heads);
  expect(
    table("loot-items")
      .slice(1)
      .map((row) => row.slice(0, 7)),
  ).toEqual(today);
  press("7 days");
  expect(table("loot-takers")[1]?.slice(0, 3)).toEqual(["Rival", "[ABC] Wolves", "7"]);
  // From the player's own body.
  expect(table("loot-items").at(-1)?.slice(0, 6)).toEqual([
    "Rival",
    "[ABC] Wolves",
    "name of T5_SPEAR",
    "1",
    "–",
    "You",
  ]);
  tab("My loot");
  expect(cards()[3]?.[1]).toBe("26"); // the period stays
});

it("searches what others took", async () => {
  await open(read());
  tab("Others' loot");
  press("7 days");
  const by = () =>
    table("loot-items")
      .slice(1)
      .map((row) => row[0]);
  search("ally rune");
  expect([by(), found().status]).toEqual([["Ally"], "Found 5 items, unknown value"]);
  search("[abc] wolves rune");
  expect([by(), found().status]).toEqual([["Rival"], "Found 6 items, unknown value"]);
  search("you");
  expect([by(), found().status]).toEqual([["Rival"], "Found 1 item, unknown value"]);
  search("–"); // they have no quality to search
  expect(found().status).toBe("Nothing found");
});

it("shows what the party took without a known name", async () => {
  await open(read());
  tab("Others' loot");
  press("30 days");
  expect(table("loot-takers")[1]?.slice(0, 4)).toEqual(["Party", "–", "30", "317"]);
  expect(table("loot-items").at(-1)?.slice(0, 6)).toEqual([
    "Party",
    "–",
    "name of T4_RUNE",
    "30",
    "317",
    "name of AVALON_CHEST",
  ]);
  search("party rune");
  expect([table("loot-items").length, found().status]).toEqual([2, "Found 30 items, 317 silver"]);
  search("party");
  tab("My loot");
  expect(table("loot-items").length).toBeGreaterThan(1);
  search("party"); // the own loot has no taker to search
  expect(found().status).toBe("Nothing found");
});

it("tells how much of what a player took has no known value", async () => {
  const data = read();
  const taker = data.characters[0]?.others.periods.today.takers[0];
  if (taker) {
    Object.assign(taker, { amount: 6, value: 1500, unvalued: 2 });
  }
  await open(data);
  tab("Others' loot");
  expect(table("loot-takers")[1]?.[3]).toBe("1,500without 2 of unknown value");
});

it("moves between the tabs with the arrow keys", async () => {
  await open(read());
  const key = (name: string, held: KeyboardEventInit = {}) => {
    const list = document.querySelector('[role="tablist"]');
    const init = { key: name, bubbles: true, cancelable: true, ...held };
    const event = new KeyboardEvent("keydown", init);
    list?.dispatchEvent(event);
    flush();
    const on = document.querySelector('[role="tab"][aria-selected="true"]');
    const off = document.querySelector('[role="tab"][aria-selected="false"]');
    return {
      on: on?.textContent,
      order: [on?.getAttribute("tabindex"), off?.getAttribute("tabindex")],
      focused: document.activeElement === on,
      prevented: event.defaultPrevented,
    };
  };
  const mine = { on: "My loot", order: ["0", "-1"], focused: true, prevented: true };
  const others = { ...mine, on: "Others' loot" };
  expect(key("ArrowRight")).toEqual(others);
  // The other keys keep what they do, such as Enter.
  expect(key("Enter")).toEqual({ ...others, prevented: false });
  for (const held of [{ altKey: true }, { ctrlKey: true }, { metaKey: true }]) {
    expect(key("ArrowLeft", held)).toEqual({ ...others, prevented: false });
  }
  expect(key("ArrowRight")).toEqual(mine);
  expect(key("ArrowLeft")).toEqual(others);
  const panel = document.querySelector('[role="tabpanel"]');
  for (const t of document.querySelectorAll('[role="tab"]')) {
    expect(t.getAttribute("aria-controls")).toBe(panel?.id);
  }
});

it("tells since when the loot of others is kept", async () => {
  const data = read();
  const [hero, alt] = data.characters;
  if (hero && alt) {
    hero.others.periods.today = alt.periods.today; // without records
  }
  await open(data);
  tab("Others' loot");
  expect(text()).toContain("No loot in this period.");
  const since = formatDateTime(hero?.others.since ?? "");
  expect(text()).toContain(`The loot of others seen by Hero is kept since ${since}.`);
});

it("tells apart no loot of the player and none of others", async () => {
  const data = read();
  const [hero, alt] = data.characters;
  if (hero && alt) {
    data.characters = [{ ...hero, ...alt.others, name: "Hero" }, alt];
  }
  await open(data);
  expect(text()).toContain("No loot yet.");
  tab("Others' loot");
  expect(text()).toContain("chest shared by your party");
  const select = document.querySelector("select") as HTMLSelectElement;
  select.value = "Asia/Alt";
  select.dispatchEvent(new Event("change", { bubbles: true }));
  flush();
  expect(text()).toContain("No loot of others yet.");
});

it("shows a guild without an alliance", async () => {
  const data = read();
  const others = data.characters[0]?.others;
  const [taker, record] = [others?.periods.today.takers[0], others?.records[0]];
  if (taker && record) {
    taker.guild = "Bears";
    record.by_guild = "Bears";
  }
  await open(data);
  tab("Others' loot");
  expect(table("loot-takers")[1]?.[1]).toBe("Bears");
  expect(table("loot-items")[1]?.[1]).toBe("Bears");
});

it("exports what others took in the chosen period", async () => {
  await open(read());
  expect(document.querySelector("#loot-export-help")).toBeNull(); // not for the own loot
  tab("Others' loot");
  press("7 days");
  const button = () => document.querySelector('[aria-describedby="loot-export-help"]');
  const result = () => document.querySelector("#loot-export-result")?.textContent;
  const busy = () => [button()?.getAttribute("aria-busy"), button()?.getAttribute("aria-disabled")];
  expect([busy(), result()]).toEqual([[null, null], ""]);

  let close = (_path: string) => {};
  api.exportOthersLoot.mockReturnValue(new Promise((resolve) => (close = resolve)));
  click("Export to file…");
  click("Export to file…"); // the dialog is still open
  expect(api.exportOthersLoot.mock.calls).toEqual([["Hero", "Europe", "week"]]);
  expect(busy()).toEqual(["true", "true"]);
  press("Today");
  close("/home/hero/loot.txt");
  await settle();
  expect([busy(), result()]).toEqual([[null, null], ""]); // it is of the other period
  press("7 days");
  expect([busy(), result()]).toEqual([[null, null], "Saved to /home/hero/loot.txt"]);

  api.exportOthersLoot.mockRejectedValue(new Error("disk full"));
  click("Export to file…");
  await settle();
  expect(result()).toBe("");
  const error = () => document.querySelector('#loot-export-error[role="alert"]')?.textContent;
  expect(error()).toBe("disk full");
  api.exportOthersLoot.mockRejectedValue("not an Error");
  click("Export to file…");
  await settle();
  expect(error()).toBe("not an Error");

  api.exportOthersLoot.mockResolvedValue(""); // given up
  click("Export to file…");
  await settle();
  expect(result()).toBe("");
  expect(document.querySelector("#loot-export-error")).toBeNull();
});

it("keeps an export and its result while the user looks elsewhere", async () => {
  const data = read();
  const hero = data.characters[0];
  if (hero) {
    data.characters = [hero, { ...hero, server: "Asia" }, { ...hero, name: "Other" }];
  }
  const openOthers = async () => {
    await open(data);
    tab("Others' loot");
  };
  const choose = (value: string) => {
    const select = document.querySelector("select") as HTMLSelectElement;
    select.value = value;
    select.dispatchEvent(new Event("change", { bubbles: true }));
    flush();
  };
  const result = () => document.querySelector("#loot-export-result")?.textContent;
  let close = (_path: string) => {};
  api.exportOthersLoot.mockImplementation(() => new Promise((resolve) => (close = resolve)));

  await openOthers();
  click("Export to file…");
  dispose?.(); // another page of the app
  document.body.replaceChildren();
  await openOthers();
  const button = document.querySelector('[aria-describedby="loot-export-help"]');
  expect(button?.getAttribute("aria-busy")).toBe("true");
  expect(button?.getAttribute("aria-disabled")).toBe("true");
  click("Export to file…");
  expect(api.exportOthersLoot).toHaveBeenCalledTimes(1);
  close("/home/hero/loot.txt");
  await settle();
  expect(result()).toBe("Saved to /home/hero/loot.txt");
  choose("Asia/Hero");
  expect(result()).toBe("");
  choose("Europe/Other");
  expect(result()).toBe("");
  choose("Europe/Hero");
  expect(result()).toBe("Saved to /home/hero/loot.txt");

  click("Export to file…");
  expect(result()).toBe(""); // not that of the last one while the dialog is open
  close("");
  await settle();
  expect(result()).toBe("");
});

it("keeps the period and the tab for the next visit", async () => {
  await open(read());
  press("Last session");
  click("Others' loot");
  dispose?.(); // to another page
  document.body.replaceChildren();
  await open(read());
  const chosen = (attribute: string) =>
    [...document.querySelectorAll(`[${attribute}="true"]`)].map((b) => b.textContent);
  expect(chosen("aria-pressed")).toEqual(["Last session"]);
  expect(chosen("aria-selected")).toEqual(["Others' loot"]);
});
