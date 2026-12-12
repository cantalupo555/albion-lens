import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const KEY = "albion-lens.settings.v1";

let storage: typeof import("./settingsStorage");
let fakeStore: Map<string, string>;

beforeEach(async () => {
  vi.resetModules();
  fakeStore = new Map();
  vi.stubGlobal("localStorage", {
    getItem: (k: string) => fakeStore.get(k) ?? null,
    setItem: (k: string, v: string) => {
      fakeStore.set(k, v);
    },
    removeItem: (k: string) => {
      fakeStore.delete(k);
    },
  });
  storage = await import("./settingsStorage");
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("settingsStorage debug preference", () => {
  it("round-trips true and false through localStorage", () => {
    expect(storage.loadDebugPreference()).toBeUndefined();
    storage.saveDebugPreference(true);
    expect(fakeStore.get(KEY)).toBe("true");
    expect(storage.loadDebugPreference()).toBe(true);
    storage.saveDebugPreference(false);
    expect(fakeStore.get(KEY)).toBe("false");
    expect(storage.loadDebugPreference()).toBe(false);
  });

  it("reads unknown stored values as undefined", () => {
    fakeStore.set(KEY, "yes");
    expect(storage.loadDebugPreference()).toBeUndefined();
    fakeStore.set(KEY, "1");
    expect(storage.loadDebugPreference()).toBeUndefined();
    fakeStore.set(KEY, "");
    expect(storage.loadDebugPreference()).toBeUndefined();
  });

  it("prefers the in-memory save when setItem throws but getItem returns a stale value", () => {
    fakeStore.set(KEY, "false");
    vi.stubGlobal("localStorage", {
      getItem: (k: string) => fakeStore.get(k) ?? null,
      setItem: () => {
        throw new Error("quota");
      },
      removeItem: (k: string) => {
        fakeStore.delete(k);
      },
    });
    storage.saveDebugPreference(true);
    expect(storage.loadDebugPreference()).toBe(true);
    // Recovery: a later successful write clears the broken flag, so
    // reads follow storage again (an external change wins over memory).
    vi.stubGlobal("localStorage", {
      getItem: (k: string) => fakeStore.get(k) ?? null,
      setItem: (k: string, v: string) => {
        fakeStore.set(k, v);
      },
      removeItem: (k: string) => {
        fakeStore.delete(k);
      },
    });
    storage.saveDebugPreference(false);
    expect(fakeStore.get(KEY)).toBe("false");
    fakeStore.set(KEY, "true");
    expect(storage.loadDebugPreference()).toBe(true);
  });

  it("falls back to memory when storage later reads empty", () => {
    storage.saveDebugPreference(true);
    expect(storage.loadDebugPreference()).toBe(true);
    vi.stubGlobal("localStorage", {
      getItem: () => null,
      setItem: (k: string, v: string) => {
        fakeStore.set(k, v);
      },
      removeItem: (k: string) => {
        fakeStore.delete(k);
      },
    });
    expect(storage.loadDebugPreference()).toBe(true);
  });

  it("reads a preset stored value without any same-session save", () => {
    fakeStore.set(KEY, "true");
    expect(storage.loadDebugPreference()).toBe(true);
    fakeStore.set(KEY, "false");
    expect(storage.loadDebugPreference()).toBe(false);
  });

  it("returns the saved value when only getItem throws after a successful save", () => {
    storage.saveDebugPreference(true);
    vi.stubGlobal("localStorage", {
      getItem: () => {
        throw new Error("denied");
      },
      setItem: (k: string, v: string) => {
        fakeStore.set(k, v);
      },
      removeItem: (k: string) => {
        fakeStore.delete(k);
      },
    });
    expect(storage.loadDebugPreference()).toBe(true);
  });

  it("stored value wins over memory after a save (empty and false externals)", () => {
    storage.saveDebugPreference(true);
    expect(storage.loadDebugPreference()).toBe(true);
    fakeStore.set(KEY, "");
    expect(storage.loadDebugPreference()).toBeUndefined();
    fakeStore.set(KEY, "false");
    expect(storage.loadDebugPreference()).toBe(false);
  });

  it("falls back to memory when localStorage throws", () => {
    vi.stubGlobal("localStorage", {
      getItem: () => {
        throw new Error("denied");
      },
      setItem: () => {
        throw new Error("denied");
      },
      removeItem: () => {
        throw new Error("denied");
      },
    });
    storage.saveDebugPreference(true);
    expect(storage.loadDebugPreference()).toBe(true);
    storage.saveDebugPreference(false);
    expect(storage.loadDebugPreference()).toBe(false);
  });
});
