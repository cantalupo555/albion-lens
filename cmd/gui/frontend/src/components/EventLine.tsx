import { Show } from "solid-js";
import type { EventDTO } from "../api";
import { formatClock } from "../format";
import ItemIcon from "./ItemIcon";
import { typeClass } from "./typeClass";

/** One game event in a list, with the item's icon when it is loot. */
export default function EventLine(props: { event: EventDTO }) {
  return (
    <li
      class={`flex gap-3 rounded-lg border border-white/5 bg-panel px-3 text-sm ${props.event.data?.loot ? "items-center py-1" : "items-baseline py-2"}`}
    >
      <span class="shrink-0 text-mist">{formatClock(props.event.timestamp)}</span>
      <span class={`shrink-0 text-xs uppercase ${typeClass(props.event.type)}`}>
        {props.event.type}
      </span>
      <Show
        when={props.event.data?.loot}
        fallback={<span class="min-w-0 flex-1 break-words">{props.event.message}</span>}
      >
        {(loot) => (
          <span class="flex min-w-0 flex-1 items-center gap-2">
            <ItemIcon name={loot().unique_name} />
            {/* The icon takes the place of the bag in the message. */}
            <span class="min-w-0 break-words">{props.event.message.replace(/^🎒 /u, "")}</span>
          </span>
        )}
      </Show>
    </li>
  );
}
