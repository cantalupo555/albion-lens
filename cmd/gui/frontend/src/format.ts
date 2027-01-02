import type { DungeonRunDTO } from "./api";

const INT_FORMATTER = new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 });

export function formatInt(n: number): string {
  return INT_FORMATTER.format(n);
}

/**
 * Like the game, which leaves fractions out instead of rounding them. A small
 * amount keeps two places, or the points of a weak mob would be 0.
 */
export function formatAmount(n: number): string {
  const places = Math.abs(n) < 10 ? 100 : 1;
  // Sums of fractions can end just below the value they stand for.
  return (Math.floor(n * places + 1e-6) / places).toLocaleString("en-US");
}

function pad2(n: number): string {
  return String(n).padStart(2, "0");
}

export function formatClock(value: Date | string): string {
  const d = typeof value === "string" ? new Date(value) : value;
  if (Number.isNaN(d.getTime())) {
    return "--:--:--";
  }
  return `${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}`;
}

/** Like 19:42, for a list of the last hours. */
export function formatTime(value: string): string {
  return formatClock(value).slice(0, 5);
}

export function formatDateTime(value: string): string {
  const d = new Date(value);
  if (Number.isNaN(d.getTime())) {
    return "—";
  }
  const date = `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())}`;
  return `${date} ${pad2(d.getHours())}:${pad2(d.getMinutes())}`;
}

export function formatElapsedMs(ms: number): string {
  const totalSeconds = Math.floor(Math.max(0, Number.isFinite(ms) ? ms : 0) / 1000);
  const hours = Math.floor(totalSeconds / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const seconds = totalSeconds % 60;
  if (hours > 0) {
    return `${hours}h ${minutes}m ${seconds}s`;
  }
  if (minutes > 0) {
    return `${minutes}m ${seconds}s`;
  }
  return `${seconds}s`;
}

export function formatUptime(totalSeconds: number): string {
  if (!Number.isFinite(totalSeconds)) {
    return "--:--";
  }
  const s = Math.max(0, Math.floor(totalSeconds));
  const h = Math.floor(s / 3600);
  const m = Math.floor((s % 3600) / 60);
  const sec = s % 60;
  if (h > 0) {
    return `${h}h ${pad2(m)}m`;
  }
  return `${pad2(m)}m ${pad2(sec)}s`;
}

// As StatisticsAnalysis calls them, by the names of the backend. It says Standard for the
// Group one, which does not tell it from the Solo one.
const DUNGEON_NAMES: Record<string, string> = {
  Solo: "Solo Dungeon",
  Group: "Group Dungeon",
  Avalon: "Avalonian Dungeon",
  Corrupted: "Corrupted",
  HellGate: "Hellgate",
  Abyssal: "Abyssal Depths",
  Expedition: "Expedition",
  Mists: "Mists",
  MistsDungeon: "Knightfall Abbey",
  AncientLands: "Ancient Lands",
  Static: "Static Dungeon",
};

/** The name of the kind of dungeon of a run, or fallback while it is not known. */
export function dungeonName(
  run: Pick<DungeonRunDTO, "mode" | "greater" | "rarity" | "difficulty" | "dungeon">,
  fallback: string,
): string {
  if (run.mode === "Unknown") {
    return fallback;
  }
  const name = run.dungeon || (DUNGEON_NAMES[run.mode] ?? run.mode);
  const kind = run.rarity || run.difficulty;
  return `${run.greater ? "Greater " : ""}${name}${kind ? ` · ${kind}` : ""}`;
}

/**
 * As the game writes it for items: T4.2 is tier 4 and level 2. Empty when the tier is
 * not known.
 */
export function tierLabel(run: Pick<DungeonRunDTO, "tier" | "level">): string {
  if (run.tier < 0) {
    return "";
  }
  return run.level < 0 ? `T${run.tier + 1}` : `T${run.tier + 1}.${run.level}`;
}

/** The names that the game gives the qualities of items, from 1 on. */
export const QUALITIES = ["Normal", "Good", "Outstanding", "Excellent", "Masterpiece"];
