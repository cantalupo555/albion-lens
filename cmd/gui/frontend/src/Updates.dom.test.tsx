// @vitest-environment jsdom

import { afterEach, beforeEach, expect, it, vi } from "vitest";
import type { UpdateDTO } from "./api";

const h = vi.hoisted(() => ({
  checkUpdate: vi.fn<() => Promise<UpdateDTO | null>>(),
  openUpdatePage: vi.fn<() => Promise<void>>(),
}));

vi.mock("./api", () => ({ ...h, chooseGameFolder: vi.fn(), setDebug: vi.fn() }));

const NEWER = { version: "0.11.0", current: "0.10.0" };
let saved: Map<string, string>;
let dispose: (() => void) | undefined;
let flush: () => void;

/** Opens the app again: the modules forget everything but what was saved. */
async function start(): Promise<void> {
  dispose?.();
  document.body.replaceChildren();
  vi.resetModules();
  // Also Solid, or the clicks would reach the copy of the last start.
  const { render } = await import("@solidjs/web");
  ({ flush } = await import("solid-js"));
  const updates = await import("./updates");
  const { default: UpdateNotice } = await import("./components/UpdateNotice");
  const { default: Settings } = await import("./views/Settings");
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(
    () => (
      <>
        <UpdateNotice />
        <Settings />
      </>
    ),
    root,
  );
  await updates.lookForUpdate();
  flush();
}

beforeEach(() => {
  saved = new Map();
  vi.stubGlobal("localStorage", {
    getItem: (key: string) => saved.get(key) ?? null,
    setItem: (key: string, value: string) => saved.set(key, value),
  });
  h.checkUpdate.mockReset().mockResolvedValue(NEWER);
  h.openUpdatePage.mockReset().mockResolvedValue();
});

afterEach(() => {
  dispose?.();
  dispose = undefined;
  document.body.replaceChildren();
  vi.unstubAllGlobals();
});

const notice = () => document.querySelector('[role="status"]')?.textContent;
const toggle = () =>
  document.querySelector<HTMLInputElement>("#settings-updates-toggle") as HTMLInputElement;
const click = (label: string) => {
  [...document.querySelectorAll("button")].find((b) => b.textContent === label)?.click();
  flush();
};

it("tells about a new version and opens its page", async () => {
  await start();
  expect(notice()).toContain("Version 0.11.0 is available. You have 0.10.0.");
  click("See what's new");
  expect(h.openUpdatePage).toHaveBeenCalledTimes(1);
  await new Promise((resolve) => setTimeout(resolve));
  h.openUpdatePage.mockRejectedValueOnce(new Error("no browser"));
  click("See what's new");
  await vi.waitFor(() => expect(notice()).toContain("albion-lens/releases/latest"));
  click("See what's new");
  await vi.waitFor(() => expect(notice()).not.toContain("albion-lens/releases/latest"));
});

it("opens one page for a double click", async () => {
  await start();
  let done = () => {};
  h.openUpdatePage.mockReturnValueOnce(new Promise((resolve) => (done = resolve)));
  click("See what's new");
  click("See what's new");
  expect(h.openUpdatePage).toHaveBeenCalledTimes(1);
  done();
  await new Promise((resolve) => setTimeout(resolve));
  click("See what's new");
  expect(h.openUpdatePage).toHaveBeenCalledTimes(2);
});

it("does not bring an old error back", async () => {
  await start();
  h.openUpdatePage.mockRejectedValueOnce(new Error("no browser"));
  click("See what's new");
  await vi.waitFor(() => expect(notice()).toContain("could not be opened"));
  click("Later");
  toggle().click();
  toggle().click();
  await vi.waitFor(() => expect(notice()).toContain("0.11.0"));
  expect(notice()).not.toContain("could not be opened");
});

it("hides the notice until the next start", async () => {
  await start();
  click("Later");
  expect(notice()).toBe("");
  await start();
  expect(notice()).toContain("0.11.0");
});

it("says nothing without a new version or internet", async () => {
  h.checkUpdate.mockResolvedValue(null);
  await start();
  expect(notice()).toBe("");
  h.checkUpdate.mockRejectedValue(new Error("offline"));
  await start();
  expect(notice()).toBe("");
  expect(document.querySelector('[role="alert"]')).toBeNull();
});

it("can be turned off, and remembers it", async () => {
  await start();
  expect(toggle().checked).toBe(true);
  toggle().click();
  flush();
  expect(notice()).toBe("");
  expect((await import("./updates")).updatesEnabled()).toBe(false); // for the next visit to Settings
  await start();
  expect(toggle().checked).toBe(false);
  expect(h.checkUpdate).toHaveBeenCalledTimes(1);
  toggle().click();
  await vi.waitFor(() => expect(notice()).toContain("0.11.0"));
  await start();
  expect(toggle().checked).toBe(true);
});

it("drops an answer that arrives after it was turned off", async () => {
  h.checkUpdate.mockResolvedValue(null);
  await start();
  let answer = (_: UpdateDTO) => {};
  h.checkUpdate.mockReturnValue(new Promise((resolve) => (answer = resolve)));
  toggle().click();
  toggle().click(); // on again, which asks
  toggle().click();
  answer(NEWER);
  await new Promise((resolve) => setTimeout(resolve));
  flush();
  expect(notice()).toBe("");
});

it("keeps the answer to the last question", async () => {
  h.checkUpdate.mockResolvedValue(null);
  await start();
  const answers: ((update: UpdateDTO | null) => void)[] = [];
  h.checkUpdate.mockImplementation(() => new Promise((resolve) => answers.push(resolve)));
  for (let i = 0; i < 4; i++) {
    toggle().click(); // off, on, off, on
  }
  answers[1](null);
  answers[0](NEWER);
  await new Promise((resolve) => setTimeout(resolve));
  flush();
  expect(answers).toHaveLength(2);
  expect(notice()).toBe("");
});

it("works when nothing can be saved", async () => {
  const refuse = () => {
    throw new Error("blocked");
  };
  vi.stubGlobal("localStorage", { getItem: refuse, setItem: refuse });
  await start();
  expect(notice()).toContain("0.11.0");
  toggle().click();
  flush();
  expect(notice()).toBe("");
  expect(toggle().checked).toBe(false);
});
