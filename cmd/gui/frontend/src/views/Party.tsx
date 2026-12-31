import { createSignal, For, onCleanup, Show } from "solid-js";
import { type GearItemDTO, getParty, type MemberGearDTO, type SpellDTO } from "../api";
import EmptyState from "../components/EmptyState";
import ItemIcon from "../components/ItemIcon";
import PageHeader from "../components/PageHeader";
import { createHistory } from "../history";

/** Players change what they wear at any moment, and it is in memory. */
export const PARTY_REFRESH_MS = 1000;

/** The backend asks for a picture that it could not get again after the same time. */
export const PICTURE_RETRY_MS = 60_000;

/** The columns, with the position that the backend gives to each slot. */
const SLOTS: { label: string; at: number }[] = [
  { label: "Main hand", at: 0 },
  { label: "Off hand", at: 1 },
  { label: "Head", at: 2 },
  { label: "Chest", at: 3 },
  { label: "Shoes", at: 4 },
  { label: "Cape", at: 6 },
  { label: "Bag", at: 5 },
  { label: "Mount", at: 7 },
  { label: "Potion", at: 8 },
  { label: "Food", at: 9 },
];

/** The tier as players write it, such as "8.1", or nothing for an item without one. */
export function tierOf(item: string): string {
  const found = /^T(\d)_[^@]*(?:@(\d))?$/.exec(item);
  return found ? `${found[1]}.${found[2] ?? 0}` : "";
}

function Spell(props: { spell: SpellDTO }) {
  const [missing, setMissing] = createSignal(false);
  let retry: ReturnType<typeof setTimeout> | undefined;
  onCleanup(() => clearTimeout(retry));
  const failed = () => {
    setMissing(true);
    retry = setTimeout(() => setMissing(false), PICTURE_RETRY_MS);
  };
  return (
    <span class="flex size-6 items-center justify-center" title={props.spell.name}>
      <Show when={!missing()} fallback={<span aria-hidden="true">✦</span>}>
        <img
          src={`/spell-icons/${props.spell.spell}.png`}
          alt=""
          loading="lazy"
          onError={failed}
          class="size-6 rounded"
        />
      </Show>
      <span class="sr-only">{props.spell.name} </span>
    </span>
  );
}

function Item(props: { item: GearItemDTO | undefined }) {
  return (
    <Show keyed when={props.item?.item} fallback={<span class="text-mist">–</span>}>
      {(item) => {
        const spells = () => props.item?.spells ?? [];
        const name = () => props.item?.name || (item.startsWith("#") ? "Unknown item" : item);
        return (
          <>
            <span class="inline-flex flex-col items-center" title={name()}>
              <ItemIcon name={item.startsWith("#") ? "" : item} />
              <span class="sr-only">{name()} </span>
              <span class="text-xs text-mist">{tierOf(item)}</span>
            </span>
            <Show when={spells().length > 0}>
              <span class="mt-1 flex justify-center gap-0.5">
                <For each={spells()} keyed={(s) => s.spell}>
                  {(spell) => <Spell spell={spell()} />}
                </For>
              </span>
            </Show>
          </>
        );
      }}
    </Show>
  );
}

function Member(props: { member: MemberGearDTO }) {
  return (
    <tr>
      <td>
        <span class={props.member.self ? "font-medium text-gold-bright" : ""}>
          {props.member.name || "Name not known yet"}
        </span>
        <Show when={props.member.self}>
          <span class="text-xs text-mist"> (you)</span>
        </Show>
      </td>
      <Show
        when={props.member.gear.length > 0}
        fallback={
          <td colspan={SLOTS.length} class="text-mist">
            {props.member.self
              ? "Choose another spell in your equipment, or change maps."
              : "Shows when they come into your sight. To see it now, open it in the game's party finder."}
          </td>
        }
      >
        <For each={SLOTS}>
          {(slot) => (
            <td class="text-center" style={{ "vertical-align": "top" }}>
              <Item item={props.member.gear[slot.at]} />
            </td>
          )}
        </For>
      </Show>
    </tr>
  );
}

export default function Party() {
  const { data, error } = createHistory(getParty, PARTY_REFRESH_MS);
  const members = () => data()?.members ?? [];
  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <PageHeader
        title="Party"
        description="What each member of your party has equipped, and the spells they chose. The spells show when they come into your sight, or when you inspect them in the game."
      />
      <Show when={error()}>
        <p
          role="alert"
          class="mb-4 rounded-xl border border-red-400/40 bg-panel-2 p-4 text-sm text-red-200"
        >
          {error()}
        </p>
      </Show>
      <Show
        when={members().length > 0}
        fallback={
          <Show when={data()}>
            <EmptyState
              title={data()?.unknown ? "You are in a party." : "No party yet."}
              hint={
                data()?.unknown
                  ? "Open the game's party finder once to see who is in it."
                  : "Create or join a party with Albion Lens open. If you are already in one, open the game's party finder."
              }
            />
          </Show>
        }
      >
        <div class="overflow-x-auto rounded-xl border border-white/10 bg-panel">
          <table id="party-gear" class="data-table">
            <thead>
              <tr>
                <th scope="col">Player</th>
                <For each={SLOTS}>
                  {(slot) => (
                    <th scope="col" style={{ "text-align": "center" }}>
                      {slot.label}
                    </th>
                  )}
                </For>
              </tr>
            </thead>
            <tbody>
              <For each={members()} keyed={false}>
                {(member) => <Member member={member()} />}
              </For>
            </tbody>
          </table>
        </div>
      </Show>
    </div>
  );
}
