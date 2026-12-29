import { render } from "@solidjs/web";
import { flush } from "solid-js";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

const h = vi.hoisted(() => ({ chooseGameFolder: vi.fn<() => Promise<void>>() }));

vi.mock("./api", () => ({
  chooseGameFolder: h.chooseGameFolder,
  checkUpdate: vi.fn(async () => null),
  openUpdatePage: vi.fn(),
  setDebug: vi.fn(),
}));

import { applySnapshot, emptySnapshot } from "./store";
import Settings from "./views/Settings";

let dispose: (() => void) | undefined;

function open(): void {
  const root = document.createElement("div");
  document.body.append(root);
  dispose = render(() => <Settings />, root);
}

beforeEach(open);

afterEach(() => {
  dispose?.();
  document.body.replaceChildren();
  h.chooseGameFolder.mockReset();
  applySnapshot(emptySnapshot());
});

function clickChoose(): void {
  [...document.querySelectorAll("button")]
    .find((b) => b.textContent?.includes("Choose folder"))
    ?.click();
}

it("tells where the item names come from", () => {
  expect(document.body.textContent).toContain("Albion Online was not found");
  applySnapshot({ ...emptySnapshot(), game_data: { folder: "/games/albion", items: 12255 } });
  flush();
  expect(document.body.textContent).toContain("12,255 items read from");
  expect(document.body.textContent).toContain("/games/albion");
  expect(document.body.textContent).not.toContain("was not found");
});

it("tells the version in use", () => {
  const text = () => document.body.textContent;
  expect(text()).not.toContain("You are using");
  expect(text()).not.toContain("development build");
  applySnapshot({ ...emptySnapshot(), version: "0.12.0" });
  flush();
  expect(text()).toContain("You are using Albion Lens 0.12.0");
  applySnapshot({ ...emptySnapshot(), version: "dev" });
  flush();
  expect(text()).toContain("This is a development build");
  expect(text()).not.toContain("You are using");
});

it("opens one folder dialog at a time", async () => {
  let close = () => {};
  h.chooseGameFolder.mockReturnValue(new Promise((resolve) => (close = resolve)));
  clickChoose();
  clickChoose();
  expect(h.chooseGameFolder).toHaveBeenCalledTimes(1);
  flush();
  expect(document.querySelector('button[aria-busy="true"][aria-disabled="true"]')).not.toBeNull();
  // The dialog is still open after a visit to another view.
  dispose?.();
  document.body.replaceChildren();
  open();
  expect(document.querySelector('button[aria-busy="true"][aria-disabled="true"]')).not.toBeNull();
  clickChoose();
  expect(h.chooseGameFolder).toHaveBeenCalledTimes(1);
  close();
  await vi.waitFor(() =>
    expect(document.querySelector("button[aria-busy], button[aria-disabled]")).toBeNull(),
  );
  await vi.waitFor(() => {
    clickChoose();
    expect(h.chooseGameFolder).toHaveBeenCalledTimes(2);
  });
  expect(document.querySelector('[role="alert"]')).toBeNull();
});

it("shows why a folder was refused", async () => {
  h.chooseGameFolder.mockRejectedValue(new Error("Albion Online was not found in /tmp"));
  clickChoose();
  await vi.waitFor(() =>
    expect(document.querySelector('[role="alert"]')?.textContent).toBe(
      "Albion Online was not found in /tmp",
    ),
  );
  expect(document.querySelector("button[aria-busy]")).toBeNull();
  let refuse = (_: string) => {};
  h.chooseGameFolder.mockReturnValue(new Promise((_, reject) => (refuse = reject)));
  clickChoose();
  flush();
  expect(document.querySelector('[role="alert"]')).toBeNull(); // while the next dialog is open
  refuse("not an Error");
  await vi.waitFor(() =>
    expect(document.querySelector('[role="alert"]')?.textContent).toBe("not an Error"),
  );
});

it("still shows the error after leaving the view during the dialog", async () => {
  let refuse = (_: Error) => {};
  h.chooseGameFolder.mockReturnValue(new Promise((_, reject) => (refuse = reject)));
  clickChoose();
  dispose?.();
  document.body.replaceChildren();
  refuse(new Error("no game there"));
  await new Promise((resolve) => setTimeout(resolve));
  open();
  expect(document.querySelector('[role="alert"]')?.textContent).toContain("no game there");
});
