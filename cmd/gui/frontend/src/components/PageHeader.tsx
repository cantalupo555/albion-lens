import type { JSX } from "@solidjs/web";
import { Show } from "solid-js";

/** The title of a page, with what it is for and, at the right, its actions. */
export default function PageHeader(props: {
  title: string;
  id?: string;
  description?: string;
  children?: JSX.Element;
}) {
  return (
    <div class="mb-6 flex items-start justify-between gap-6">
      <div>
        <h2 id={props.id} class="text-xl font-semibold">
          {props.title}
        </h2>
        <Show when={props.description}>
          <p class="mt-1 text-xs text-mist">{props.description}</p>
        </Show>
      </div>
      {props.children}
    </div>
  );
}
