// @vitest-environment jsdom

import { render } from "@solidjs/web";
import { type Component, flush } from "solid-js";
import { afterEach, expect, it } from "vitest";
import { applyBatch, clearEvents } from "./store";
import Dashboard from "./views/Dashboard";
import EventLog from "./views/EventLog";

let dispose: (() => void) | undefined;

function openWith(uniqueName: string, View: Component = EventLog) {
  applyBatch([
    { type: "fame", message: "⭐ fame", timestamp: "2026-12-06T15:04:05Z" },
    {
      type: "loot",
      message: "🎒 T4.1 Adept's Bag x3 looted by Tester from Mob",
      timestamp: "2026-12-06T15:04:05Z",
      data: {
        loot: {
          item_name: "T4.1 Adept's Bag",
          unique_name: uniqueName,
          quantity: 3,
          looted_by: "Tester",
          looted_from: "Mob",
        },
      },
    },
  ]);
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(() => <View />, root);
  flush();
}

const image = () => document.querySelector("img");
const line = () => document.querySelector("li")?.textContent;

afterEach(() => {
  dispose?.();
  document.body.replaceChildren();
  clearEvents();
  flush();
});

it("shows the item's icon in place of the bag", () => {
  openWith("T4_BAG@1");
  expect(document.querySelectorAll("img")).toHaveLength(1); // none for the fame
  expect(image()?.getAttribute("src")).toBe("/icons/T4_BAG@1.png");
  expect(image()?.getAttribute("alt")).toBe("");
  expect(image()?.className).toContain("opacity-0");
  expect(line()).toContain("🎒T4.1 Adept's Bag x3 looted by Tester from Mob");
  image()?.dispatchEvent(new Event("load"));
  flush();
  expect(image()?.className).not.toContain("opacity-0");
  expect(line()).not.toContain("🎒");
  expect(line()).toContain("T4.1 Adept's Bag x3 looted by Tester from Mob");
});

it("asks for an icon only when its line is near", () => {
  openWith("T4_BAG@1");
  expect(image()?.getAttribute("loading")).toBe("lazy");
});

it("centers the text of a line that has an icon", () => {
  openWith("T4_BAG@1");
  const [loot, fame] = document.querySelectorAll("li");
  expect(loot?.className).toContain("items-center py-1");
  expect(fame?.className).toContain("items-baseline py-2");
});

it("keeps the bag when there is no icon", () => {
  openWith("T4_BAG@1");
  image()?.dispatchEvent(new Event("error"));
  flush();
  expect(image()).toBeNull();
  expect(line()).toContain("🎒");
});

it("asks for no icon of an unknown item", () => {
  openWith("");
  expect(image()).toBeNull();
  expect(line()).toContain("🎒T4.1 Adept's Bag x3");
});

it("shows the icon on the dashboard too", () => {
  openWith("T4_BAG@1", Dashboard);
  expect(document.querySelectorAll("img")).toHaveLength(1);
  expect(image()?.getAttribute("src")).toBe("/icons/T4_BAG@1.png");
});
