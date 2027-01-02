import { Show } from "solid-js";
import { formatInt, QUALITIES } from "../format";
import ItemIcon from "./ItemIcon";

/** An item that was taken, with its picture and what it is worth. */
export default function ItemCard(props: {
  item: string;
  name: string;
  amount: number;
  quality: number;
  value: number;
  valued: boolean;
  blackMarket: number;
}) {
  const better = () => props.valued && props.blackMarket > props.value;
  return (
    <li class="flex min-w-0 items-center gap-3 rounded-xl bg-panel px-3 py-2 text-xs leading-snug">
      <ItemIcon large name={props.item} />
      <div class="min-w-0">
        <p class="wrap-break-word">
          {`${props.amount > 1 ? `${formatInt(props.amount)} × ` : ""}${props.name}`}
        </p>
        <p class={props.valued ? "text-base font-semibold tabular-nums" : "text-mist"}>
          {props.valued ? formatInt(props.value) : "Unknown value"}
        </p>
        <Show when={QUALITIES[props.quality - 1]}>
          {(quality) => <p class="text-mist">{quality()}</p>}
        </Show>
        <Show when={props.blackMarket > 0}>
          <p class={better() ? "text-gold-bright" : "text-mist"}>
            {`Black Market: ${formatInt(props.blackMarket)}`}
          </p>
        </Show>
      </div>
    </li>
  );
}
