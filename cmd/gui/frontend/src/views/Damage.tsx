import { createMemo, createSignal, For, onCleanup, Show } from "solid-js";
import { copyText, type FighterDTO, getDamage, resetDamage, setDamageResetOnMap } from "../api";
import DamageHints from "../components/DamageHints";
import EmptyState from "../components/EmptyState";
import ItemIcon from "../components/ItemIcon";
import PageHeader from "../components/PageHeader";
import Switch from "../components/Switch";
import Toggle from "../components/Toggle";
import { formatElapsedMs, formatInt } from "../format";
import { createHistory } from "../history";
import { loadDamageResetPreference, saveDamageResetPreference } from "../settingsStorage";

/** Fights change fast, and the meter is in memory, so it is read more often. */
export const DAMAGE_REFRESH_MS = 1000;

type Measure = "damage" | "dps" | "healing" | "hps";

const MEASURES: { id: Measure; label: string }[] = [
  { id: "damage", label: "Damage" },
  { id: "dps", label: "DPS" },
  { id: "healing", label: "Healing" },
  { id: "hps", label: "HPS" },
];

// Outside of this view, to stay chosen while the user looks at others.
const [measure, setMeasure] = createSignal<Measure>("damage");

const rate = (f: FighterDTO, value: number) => (f.combat_ms > 0 ? formatInt(value) : "–");

function percent(part: number, whole: number) {
  return `${whole > 0 ? ((100 * part) / whole).toFixed(1) : "0.0"}%`;
}

/** A line of the game's chat has little space. */
const COPIED_PLAYERS = 5;

/** The first players by what the bars show, in one line, since a chat message has only one. */
export function summary(fighters: FighterDTO[], by: Measure): string {
  const amount = by === "damage" || by === "dps" ? "damage" : "healing";
  const second = amount === "damage" ? "dps" : "hps";
  const total = fighters.reduce((sum, f) => sum + f[amount], 0);
  const players = fighters
    .filter((f) => f[amount] > 0)
    .sort((a, b) => b[by] - a[by])
    .slice(0, COPIED_PLAYERS)
    .map((f, i) => {
      const share = percent(f[amount], total);
      const speed = f.combat_ms > 0 ? `, ${formatInt(f[second])} ${second.toUpperCase()}` : "";
      return `${i + 1}. ${f.name || "Unknown"} ${formatInt(f[amount])} (${share}${speed})`;
    });
  return players.length > 0
    ? `${amount === "damage" ? "Damage" : "Healing"}: ${players.join(" | ")}`
    : "";
}

const BUTTON =
  "shrink-0 rounded-full border border-gold px-3 py-1 text-xs text-gold-bright focus-visible:outline-2 focus-visible:outline-gold-bright disabled:opacity-40";

function MeterTable(props: { fighters: FighterDTO[] }) {
  // The backend's order stays between equals.
  const rows = createMemo(() => [...props.fighters].sort((a, b) => b[measure()] - a[measure()]));
  const most = () => Math.max(1, ...props.fighters.map((f) => f[measure()]));
  const total = (of: "damage" | "healing") => props.fighters.reduce((sum, f) => sum + f[of], 0);
  return (
    <div class="mt-4 overflow-x-auto rounded-xl border border-white/10 bg-panel">
      <table id="damage-meter" class="data-table">
        <thead>
          <tr>
            <th scope="col" class="w-2/5">
              Player
            </th>
            <th scope="col" class="num">
              Damage
            </th>
            <th scope="col" class="num">
              DPS
            </th>
            <th scope="col" class="num">
              Healing
            </th>
            <th scope="col" class="num">
              HPS
            </th>
            <th scope="col" class="num">
              Overhealing
            </th>
            <th scope="col" class="num">
              In combat
            </th>
          </tr>
        </thead>
        <tbody>
          <For each={rows()} keyed={false}>
            {(f) => (
              <tr>
                <td>
                  <div class="flex items-center gap-3">
                    <Show keyed when={f().weapon || "unknown"}>
                      {(weapon) => (
                        <span title={f().weapon_name || f().weapon || "Weapon not known yet"}>
                          <ItemIcon name={weapon === "unknown" ? "" : weapon} fallback="⚔️" />
                        </span>
                      )}
                    </Show>
                    <div class="min-w-0 flex-1">
                      <span class={f().self ? "font-medium text-gold-bright" : ""}>
                        {f().name || "Unknown"}
                      </span>
                      <Show when={f().self}>
                        <span class="text-xs text-mist"> (you)</span>
                      </Show>
                      <div class="mt-1.5 h-2 rounded-full bg-panel-2" aria-hidden="true">
                        <div
                          class={`h-2 rounded-full ${
                            measure() === "damage" || measure() === "dps" ? "bg-kill" : "bg-loot"
                          }`}
                          style={{ width: `${(100 * f()[measure()]) / most()}%` }}
                        />
                      </div>
                    </div>
                  </div>
                </td>
                <td class="num">
                  {formatInt(f().damage)}
                  <span class="block text-xs text-mist">
                    {percent(f().damage, total("damage"))}
                  </span>
                </td>
                <td class="num">{rate(f(), f().dps)}</td>
                <td class="num">
                  {formatInt(f().healing)}
                  <span class="block text-xs text-mist">
                    {percent(f().healing, total("healing"))}
                  </span>
                </td>
                <td class="num">{rate(f(), f().hps)}</td>
                <td class="num">{formatInt(f().overhealing)}</td>
                <td class="num whitespace-nowrap">{formatElapsedMs(f().combat_ms)}</td>
              </tr>
            )}
          </For>
        </tbody>
      </table>
    </div>
  );
}

export default function Damage() {
  const { data, error } = createHistory(getDamage, DAMAGE_REFRESH_MS);
  const [resetError, setResetError] = createSignal("");
  const [perMap, setPerMap] = createSignal(loadDamageResetPreference());
  const [copied, setCopied] = createSignal(false);
  let hideCopied: ReturnType<typeof setTimeout> | undefined;
  onCleanup(() => clearTimeout(hideCopied));
  const fighters = () => data()?.fighters ?? [];

  const onReset = async () => {
    setResetError("");
    try {
      await resetDamage();
    } catch (err: unknown) {
      setResetError(`Could not reset the damage meter: ${String(err)}`);
    }
  };

  let changing = false;
  const onPerMap = async () => {
    if (changing) {
      return; // a double click would send the same choice twice
    }
    changing = true;
    const on = !perMap();
    setResetError("");
    try {
      await setDamageResetOnMap(on);
      saveDamageResetPreference(on);
      setPerMap(on);
    } catch (err: unknown) {
      setResetError(`Could not change when the damage meter resets: ${String(err)}`);
    } finally {
      changing = false;
    }
  };

  const onCopy = async () => {
    setResetError("");
    try {
      await copyText(summary(fighters(), measure()));
      setCopied(true);
      clearTimeout(hideCopied);
      hideCopied = setTimeout(() => setCopied(false), 2000);
    } catch (err: unknown) {
      setResetError(`Could not copy the summary: ${String(err)}`);
    }
  };

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <PageHeader
        title="Damage meter"
        description="What you and your party did in fights since the last reset. The time counts only while in combat."
      >
        <div class="flex shrink-0 flex-wrap items-center justify-end gap-x-3 gap-y-2">
          <Switch
            on={perMap()}
            label="Reset on map change"
            title="Starts from zero by itself on each new map"
            onClick={onPerMap}
          />
          <button
            type="button"
            onClick={onCopy}
            disabled={summary(fighters(), measure()) === ""}
            title={`Copies the first ${COPIED_PLAYERS} players in one line, to paste in the game's chat`}
            class={BUTTON}
          >
            {copied() ? "Copied" : "Copy summary"}
          </button>
          <button type="button" onClick={onReset} class={BUTTON}>
            Reset
          </button>
        </div>
      </PageHeader>
      <DamageHints setup={data()?.setup} />
      <Show when={resetError() || error()}>
        <p
          role="alert"
          class="mb-4 rounded-xl border border-red-400/40 bg-panel-2 p-4 text-sm text-red-200"
        >
          {resetError() || error()}
        </p>
      </Show>
      <Show
        when={fighters().length > 0}
        fallback={
          <Show when={data()}>
            <EmptyState
              title="No fights yet."
              hint="Hit something or heal someone with Albion Lens open."
            />
          </Show>
        }
      >
        <fieldset class="flex flex-wrap gap-2">
          <legend class="sr-only">Show the bars by</legend>
          <For each={MEASURES}>
            {(m) => (
              <Toggle on={measure() === m.id} label={m.label} onClick={() => setMeasure(m.id)} />
            )}
          </For>
        </fieldset>
        <MeterTable fighters={fighters()} />
      </Show>
    </div>
  );
}
