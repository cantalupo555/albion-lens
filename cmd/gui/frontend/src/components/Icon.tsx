import { For } from "solid-js";

// Drawn on a 24x24 grid with lines only, so that they follow the text color.
const PATHS = {
  overview: ["M4 4h7v7H4z", "M13 4h7v4h-7z", "M13 11h7v9h-7z", "M4 14h7v6H4z"],
  progress: ["M4 4v16h16", "M8 16v-4", "M12 16V8", "M16 16v-6"],
  sessions: ["M12 3a9 9 0 1 0 0 18a9 9 0 0 0 0-18z", "M12 7v5l3 2"],
  gathering: ["M4 9c5-6 11-6 16 0", "M12 4.5V21"],
  loot: ["M4 11V9a4 4 0 0 1 4-4h8a4 4 0 0 1 4 4v2", "M3 11h18v8H3z", "M12 9.5v4.5"],
  damage: [
    "M4 4l11 11",
    "M20 4L9 15",
    "M12.5 17.5l5-5",
    "M16 16l4 4",
    "M11.5 17.5l-5-5",
    "M8 16l-4 4",
  ],
  party: [
    "M9 5a3 3 0 1 0 0 6a3 3 0 0 0 0-6z",
    "M3 19a6 6 0 0 1 12 0",
    "M16 5.5a2.5 2.5 0 0 1 0 5",
    "M17.5 14a5 5 0 0 1 3.5 5",
  ],
  dungeons: ["M5 21V11a7 7 0 0 1 14 0v10", "M3 21h18", "M9 21v-9", "M15 21v-9", "M9 16h6"],
  market: ["M4 10l1.5-5h13L20 10", "M4 10h16", "M5.5 10v10h13V10", "M10 20v-5h4v5"],
  map: ["M9 4L3 6.5v13.5l6-2.5l6 2.5l6-2.5V4l-6 2.5z", "M9 4v13.5", "M15 6.5V20"],
  log: ["M8 6h13", "M8 12h13", "M8 18h13", "M3.5 6h.01", "M3.5 12h.01", "M3.5 18h.01"],
  filter: ["M3 5h18l-7 8.5V20l-4-2v-4.5z"],
  settings: [
    "M4 7h9",
    "M19 7h1",
    "M16 4.5a2.5 2.5 0 1 0 0 5a2.5 2.5 0 0 0 0-5z",
    "M4 17h1",
    "M11 17h9",
    "M8 14.5a2.5 2.5 0 1 0 0 5a2.5 2.5 0 0 0 0-5z",
  ],
  sidebar: ["M4 4h16v16H4z", "M9.5 4v16"],
} as const;

export type IconName = keyof typeof PATHS;

/** Decorative: whatever uses it must also have a name in text. */
export default function Icon(props: { name: IconName }) {
  return (
    <svg
      viewBox="0 0 24 24"
      class="size-5.5 shrink-0"
      fill="none"
      stroke="currentColor"
      stroke-width="1.75"
      stroke-linecap="round"
      stroke-linejoin="round"
      aria-hidden="true"
    >
      <For each={PATHS[props.name]}>{(path) => <path d={path} />}</For>
    </svg>
  );
}
