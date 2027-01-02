import { Show } from "solid-js";
import type { DungeonRunDTO } from "../api";
import { dungeonLook, RARITIES } from "../dungeonLook";
import { dungeonName, formatInt, formatTime, tierLabel } from "../format";
import GameIcon from "./GameIcon";
import Icon from "./Icon";

/** One run of a list, with its main numbers. A click opens it. */
export default function RunRow(props: {
  run: DungeonRunDTO;
  selected?: boolean;
  onOpen: () => void;
}) {
  const active = () => props.run.status === "Active";
  const details = () =>
    [
      tierLabel(props.run),
      formatTime(props.run.entered_at),
      props.run.status !== "Done" && props.run.status,
    ]
      .filter(Boolean)
      .join(", ");
  return (
    <button
      type="button"
      aria-current={props.selected ? "true" : undefined}
      onClick={() => props.onOpen()}
      class={`flex w-full items-center gap-3.5 rounded-xl px-3 py-2 text-left text-sm leading-snug focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-gold-bright ${
        props.selected ? "bg-panel-2" : "hover:bg-panel"
      }`}
    >
      <span class="flex size-11 shrink-0 items-center justify-center text-mist">
        <GameIcon
          name={dungeonLook(props.run).icon}
          class="size-11"
          fallback={<Icon name="dungeons" />}
        />
      </span>
      <span class="min-w-0 flex-1">
        <span class={`block font-semibold ${RARITIES[props.run.rarity] ?? ""}`}>
          {dungeonName(props.run, active() ? "Type not known yet" : "Not identified")}
        </span>
        <span class={`block text-xs ${active() ? "text-gold-bright" : "text-mist"}`}>
          {details()}
        </span>
      </span>
      <span class="shrink-0 text-right tabular-nums">
        <span class="block font-semibold">
          {formatInt(props.run.silver + props.run.loot_value)}
          <span class="sr-only"> silver</span>
        </span>
        <Show when={props.run.fame > 0}>
          <span class="block text-xs text-mist">{formatInt(props.run.fame)} fame</span>
        </Show>
      </span>
    </button>
  );
}
