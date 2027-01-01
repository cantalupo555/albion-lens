import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { describe, expect, it } from "vitest";
import type { EventDTO, Snapshot } from "./api";

describe("wire fixture", () => {
  it("parses the Go golden snapshot with full field equality", () => {
    const path = fileURLToPath(
      new URL("../../../../internal/gui/testdata/snapshot.json", import.meta.url),
    );
    const parsed = JSON.parse(readFileSync(path, "utf8")) as Snapshot;
    const expected = {
      version: "0.12.0",
      player: "Tester",
      online: true,
      debug: false,
      server: { name: "Europe", known: true },
      zone: {
        display: "Sunken Catacombs",
        map_type: "Random Dungeon",
        cluster_index: "4000",
        island_name: "",
        has_dungeon_info: false,
      },
      game_data: { folder: "/games/albion", items: 12255 },
      session: {
        fame: 321,
        silver: 432,
        respec: 54,
        respec_silver: 65,
        kills: 6,
        deaths: 8,
        loot: 9,
      },
      totals: {
        fame: 1234,
        silver: 9999,
        respec: 100,
        respec_silver: 250,
        kills: 7,
        deaths: 3,
        loot: 2,
      },
      totals_since: "2026-12-27",
      today: {
        fame: 555,
        silver: 500,
        respec: 66,
        respec_silver: 77,
        kills: 1,
        deaths: 0,
        loot: 1,
      },
      balance: { silver: 3973621, gold: 150 },
      dollars: {
        premium_usd: 14.95,
        premium_silver: 37076250,
        gold_price: 9887,
        seen_at: "2027-01-01T04:37:08Z",
      },
      party: [
        { name: "Hero", self: true },
        { name: "Ann", self: false },
      ],
      parser: {
        packets_received: 100,
        packets_processed: 90,
        packets_malformed: 2,
        events_decoded: 42,
        events_used: 12,
        events_dropped: 3,
        packets_per_second: 1.5,
        uptime_seconds: 120,
      },
      active_dungeon: {
        entered_at: "2026-12-06T16:00:00Z",
        exited_at: "0001-01-01T00:00:00Z",
        mode: "Solo",
        faction: "",
        tier: 5,
        level: 2,
        status: "Active",
        close_at: "0001-01-01T00:00:00Z",
        fame: 50,
        silver: 10,
        respec: 21,
        respec_silver: 22,
        kills: 0,
        deaths: 23,
        loot: 24,
        loot_value: 25,
        loot_unvalued: 26,
        black_market_gain: 35,
        party_loot: { items: 32, value: 33, unvalued: 34 },
        greater: true,
        rarity: "Epic",
        difficulty: "",
        dungeon: "",
        map: "Skysand Ridge · T5 · Yellow",
        floors: 29,
        party: 27,
        points: [{ name: "Might", gained: 28.5 }],
        chests: [{ name: "Rare Chest", rarity: "Rare", boss: true, count: 31 }],
      },
      recent_runs: [
        {
          entered_at: "2026-12-06T15:00:00Z",
          exited_at: "2026-12-06T15:10:00Z",
          mode: "Solo",
          faction: "",
          tier: 3,
          level: -1,
          status: "Done",
          close_at: "0001-01-01T00:00:00Z",
          fame: 4321,
          silver: 610,
          respec: 12,
          respec_silver: 34,
          kills: 6,
          deaths: 5,
          loot: 7,
          loot_value: 8,
          loot_unvalued: 9,
          black_market_gain: 10,
          party_loot: null,
          greater: false,
          rarity: "",
          difficulty: "",
          dungeon: "",
          map: "",
          floors: 0,
          party: 0,
          points: [],
          chests: [],
        },
      ],
      play_sessions: [
        {
          started_at: "2026-12-06T15:00:00Z",
          ended_at: "2026-12-06T17:00:00Z",
          active: true,
          server: "Europe",
          fame: 8000,
          silver: 900,
          respec: 11,
          respec_silver: 13,
          kills: 4,
          deaths: 1,
          loot: 14,
        },
      ],
      debug_filter: [
        { code: 1, name: "Leave", count: 42, hidden: true },
        { code: 231, name: "PartyDisbanded", count: 7, hidden: false },
      ],
      logs: [
        {
          level: "warning",
          message: "could not load persisted state: corrupt",
          timestamp: "2026-12-06T15:00:00Z",
        },
      ],
    } satisfies Snapshot;
    expect(parsed).toEqual(expected);
  });

  it("parses the Go golden events covering every kind", () => {
    const path = fileURLToPath(
      new URL("../../../../internal/gui/testdata/event.json", import.meta.url),
    );
    const parsed = JSON.parse(readFileSync(path, "utf8")) as EventDTO[];
    const expected = [
      {
        type: "fame",
        message: "⭐ FAME: +1234 | Pool: 50000000000 | Total: 987654",
        timestamp: "2026-12-06T15:04:05Z",
        data: {
          fame: { gained: 1234, total: 50000000000, all_time: 987654, daily: 4321 },
        },
      },
      {
        type: "silver",
        message: "💰 Tester looted silver (500) from Mob | Total: 9999",
        timestamp: "2026-12-06T15:04:05Z",
        data: {
          silver: {
            amount: 500,
            total: 9999,
            daily: 125,
            counted: true,
            looted_by: "Tester",
            looted_from: "Mob",
          },
        },
      },
      {
        type: "loot",
        message: "🎒 Adept's Bag x3 looted by Tester from Mob",
        timestamp: "2026-12-06T15:04:05Z",
        data: {
          loot: {
            item_name: "Adept's Bag",
            unique_name: "T4_BAG",
            quantity: 3,
            looted_by: "Tester",
            looted_from: "Mob",
          },
        },
      },
      {
        type: "kill",
        message: "⚔️ Kill recorded (total kills: 7)",
        timestamp: "2026-12-06T15:04:05Z",
        data: { kill: { total_kills: 7 } },
      },
      {
        type: "death",
        message: "💀 Tester killed by Ganker (total deaths: 3)",
        timestamp: "2026-12-06T15:04:05Z",
        data: { death: { victim: "Tester", killer: "Ganker", total_deaths: 3 } },
      },
      {
        type: "respec",
        message: "🏆 RESPEC: +100 credits | Silver cost: -250 | Total: 1000",
        timestamp: "2026-12-06T15:04:05Z",
        data: {
          respec: { gained: 100, paid_silver: 250, total: 1000, total_silver: 750, daily: 25 },
        },
      },
      {
        type: "zone",
        message: "Sunken Catacombs",
        timestamp: "2026-12-06T15:04:05Z",
        data: {
          zone: {
            map_type: "Random Dungeon",
            display: "Sunken Catacombs",
            island_name: "Isle",
            cluster_index: "4000",
            previous: "Mists",
          },
        },
      },
      {
        type: "debug",
        message: "local player detected",
        timestamp: "2026-12-06T15:04:05Z",
        data: { debug_name: "Tester" },
      },
      {
        type: "debug",
        message: "🔍 PartyDisbanded (231)",
        timestamp: "2026-12-06T15:04:05Z",
        data: { debug_code: 231 },
      },
      {
        type: "info",
        message: "plain-info",
        timestamp: "2026-12-06T15:04:05Z",
      },
      {
        type: "silver",
        message: "💰 Other looted silver (321) from Mob | Total: 9999",
        timestamp: "2026-12-06T15:04:05Z",
        data: {
          silver: {
            amount: 321,
            total: 9999,
            daily: 123,
            counted: false,
            looted_by: "Other",
            looted_from: "Mob",
          },
        },
      },
      {
        type: "debug",
        message: "🔍 Unused (0)",
        timestamp: "2026-12-06T15:04:05Z",
        data: { debug_code: 0 },
      },
    ] satisfies EventDTO[];
    expect(parsed).toEqual(expected);
  });
});
