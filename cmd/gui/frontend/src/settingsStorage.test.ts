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

describe("settingsStorage item power", () => {
  const key = "albion-lens.item-power.v1";

  it("has no limits until they are chosen, and remembers", () => {
    expect(storage.loadItemPowerLimits()).toEqual({ min: 0, max: 0 });
    storage.saveItemPowerLimits({ min: 1200, max: 1400 });
    expect(storage.loadItemPowerLimits()).toEqual({ min: 1200, max: 1400 });
    for (const bad of ["null", "{", '{"min":-1,"max":"5"}', '{"min":1.5}']) {
      fakeStore.set(key, bad);
      expect(storage.loadItemPowerLimits()).toEqual({ min: 0, max: 0 });
    }
  });

  it("keeps the limits for this run while storage fails", () => {
    fakeStore.set(key, '{"min":1,"max":2}');
    vi.stubGlobal("localStorage", {
      getItem: (k: string) => fakeStore.get(k) ?? null,
      setItem: () => {
        throw new Error("denied");
      },
    });
    storage.saveItemPowerLimits({ min: 1100, max: 0 });
    expect(storage.loadItemPowerLimits()).toEqual({ min: 1100, max: 0 });

    vi.stubGlobal("localStorage", {
      getItem: (k: string) => fakeStore.get(k) ?? null,
      setItem: (k: string, v: string) => fakeStore.set(k, v),
    });
    storage.saveItemPowerLimits({ min: 1200, max: 0 });
    fakeStore.set(key, '{"min":1300,"max":0}');
    expect(storage.loadItemPowerLimits()).toEqual({ min: 1300, max: 0 });
  });

  it("has no limits when storage cannot be read, and keeps the new ones", () => {
    const denied = () => {
      throw new Error("denied");
    };
    vi.stubGlobal("localStorage", { getItem: denied, setItem: denied });
    expect(storage.loadItemPowerLimits()).toEqual({ min: 0, max: 0 });
    storage.saveItemPowerLimits({ min: 1100, max: 0 });
    expect(storage.loadItemPowerLimits()).toEqual({ min: 1100, max: 0 });
  });
});

describe("settingsStorage reset of the damage meter", () => {
  const key = "albion-lens.damage-reset.v1";

  it("is off until it is chosen, and remembers", () => {
    expect(storage.loadDamageResetPreference()).toBe(false);
    storage.saveDamageResetPreference(true);
    expect(fakeStore.get(key)).toBe("on");
    expect(storage.loadDamageResetPreference()).toBe(true);
    storage.saveDamageResetPreference(false);
    expect(storage.loadDamageResetPreference()).toBe(false);
  });

  it("keeps the choice for this run while storage fails", () => {
    const denied = () => {
      throw new Error("denied");
    };
    vi.stubGlobal("localStorage", { getItem: denied, setItem: denied });
    expect(storage.loadDamageResetPreference()).toBe(false);
    storage.saveDamageResetPreference(true);
    expect(storage.loadDamageResetPreference()).toBe(true);
    storage.saveDamageResetPreference(false);
    expect(storage.loadDamageResetPreference()).toBe(false);
    storage.saveDamageResetPreference(true);
    vi.stubGlobal("localStorage", {
      getItem: (k: string) => fakeStore.get(k) ?? null,
      setItem: (k: string, v: string) => fakeStore.set(k, v),
    });
    storage.saveDamageResetPreference(false); // stored again
    expect(storage.loadDamageResetPreference()).toBe(false);
  });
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

describe("settingsStorage choices", () => {
  const options = [{ id: "all" }, { id: "today" }, { id: "week" }] as const;
  const load = (name = "loot") => storage.loadChoice(name, options, "today");

  it("remembers each choice under its own name, and only a known one", () => {
    expect(load()).toBe("today");
    storage.saveChoice("loot", "week");
    expect(load()).toBe("week");
    expect(load("gathering")).toBe("today");
    expect(fakeStore.get("albion-lens.loot.v1")).toBe("week");
    fakeStore.set("albion-lens.loot.v1", "gone in this version");
    expect(load()).toBe("today");
  });

  it("keeps the choice for this run while storage fails", () => {
    const denied = () => {
      throw new Error("denied");
    };
    const getItem = (k: string) => fakeStore.get(k) ?? null;
    storage.saveChoice("loot", "week");
    vi.stubGlobal("localStorage", { getItem, setItem: denied });
    storage.saveChoice("loot", "all");
    expect(load()).toBe("all"); // not the older one, which is still stored
    vi.stubGlobal("localStorage", { getItem: denied, setItem: denied });
    expect(load()).toBe("all");
    expect(load("gathering")).toBe("today");
    vi.stubGlobal("localStorage", {
      getItem,
      setItem: (k: string, v: string) => fakeStore.set(k, v),
    });
    storage.saveChoice("loot", "week");
    fakeStore.set("albion-lens.loot.v1", "today");
    expect(load()).toBe("today");
  });
});

describe("settingsStorage dollars", () => {
  it("shows them until they are turned off", () => {
    expect(storage.loadDollarsPreference()).toBe(true);
    storage.saveDollarsPreference(false);
    expect(storage.loadDollarsPreference()).toBe(false);
    storage.saveDollarsPreference(true);
    expect(storage.loadDollarsPreference()).toBe(true);
  });

  it("shows them when storage is blocked, and does not fail", () => {
    const denied = () => {
      throw new Error("denied");
    };
    vi.stubGlobal("localStorage", { getItem: denied, setItem: denied });
    expect(storage.loadDollarsPreference()).toBe(true);
    expect(() => storage.saveDollarsPreference(false)).not.toThrow();
  });
});
