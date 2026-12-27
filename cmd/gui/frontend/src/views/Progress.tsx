import { createMemo, createSignal, For, onSettled, Show } from "solid-js";
import { type CharacterDTO, getProgress, type ProgressDTO } from "../api";
import EmptyState from "../components/EmptyState";
import PageHeader from "../components/PageHeader";
import ProgressChart from "../components/ProgressChart";
import { formatDateTime, formatInt } from "../format";
import {
  type Choice,
  FAME_TYPES,
  lastProfiles,
  localDate,
  METRICS,
  type MetricId,
  PERIODS,
  parseChoice,
  series,
} from "../progress";
import { loadProgressChoice, saveProgressChoice } from "../settingsStorage";
import { snapshot } from "../store";

/** The history changes with play, and nothing announces it. */
export const REFRESH_MS = 5000;

const MODES: { id: Choice["mode"]; label: string }[] = [
  { id: "gain", label: "Gain per day" },
  { id: "total", label: "Total" },
];

const keyOf = (c: CharacterDTO) => `${c.server}/${c.name}`;

function Toggle(props: { on: boolean; label: string; onClick: () => void }) {
  return (
    <button
      type="button"
      aria-pressed={props.on ? "true" : "false"}
      onClick={() => props.onClick()}
      class={`rounded-full border px-3 py-1 text-xs focus-visible:outline-2 focus-visible:outline-gold-bright ${
        props.on
          ? "border-gold bg-gold/15 font-medium text-gold-bright"
          : "border-white/15 text-mist hover:text-fg"
      }`}
    >
      {props.label}
    </button>
  );
}

function TotalCard(props: { character: CharacterDTO }) {
  const c = () => props.character;
  return (
    <div class="rounded-xl border border-gold/30 bg-panel p-4">
      <p class="text-xs uppercase tracking-wider text-mist">Total fame</p>
      <p class="mt-1 flex flex-wrap items-baseline gap-x-3">
        <span class="text-3xl font-semibold tabular-nums">{formatInt(c().total)}</span>
        <span class="text-sm text-gold-bright">
          {`+${formatInt(c().total - c().start_total)} since the start`}
        </span>
      </p>
      <p class="mt-2 text-xs text-mist">
        {`Started at ${formatInt(c().start_total)} on ${formatDateTime(c().started_at)}`}
      </p>
    </div>
  );
}

function TypeCards(props: { character: CharacterDTO }) {
  const profiles = createMemo(() => lastProfiles(props.character));
  const gain = (id: Exclude<MetricId, "total">) => {
    const { last, before } = profiles();
    return last && before ? last[id] - before[id] : 0;
  };
  return (
    <section aria-labelledby="fame-by-type" class="mt-6">
      <div class="flex flex-wrap items-baseline gap-x-3">
        <h3 id="fame-by-type" class="section-title">
          Fame by type
        </h3>
        <Show when={profiles().last}>
          {(last) => (
            <p class="text-xs text-mist">
              {`Read on ${formatDateTime(last().read_at)}. Open your profile in the game to update it.`}
            </p>
          )}
        </Show>
      </div>
      <Show
        when={profiles().last}
        fallback={
          <EmptyState
            title="No profile read yet."
            hint="Open your own profile in the game to see it here."
          />
        }
      >
        {(last) => (
          <div class="mt-2 grid grid-cols-2 gap-4 lg:grid-cols-4">
            <For each={METRICS.filter((m) => FAME_TYPES.includes(m.id))}>
              {(m) => {
                const id = m.id as Exclude<MetricId, "total">;
                return (
                  <div class="rounded-xl border border-white/10 bg-panel p-4">
                    <p class="text-xs uppercase tracking-wider text-mist">{m.label}</p>
                    <p class="mt-1 text-xl font-semibold tabular-nums">{formatInt(last()[id])}</p>
                    <Show when={gain(id) > 0}>
                      <p class="mt-1 text-xs text-gold-bright">
                        {`+${formatInt(gain(id))} since ${profiles().before?.date}`}
                      </p>
                    </Show>
                  </div>
                );
              }}
            </For>
          </div>
        )}
      </Show>
    </section>
  );
}

export default function Progress() {
  const [progress, setProgress] = createSignal<ProgressDTO | undefined>(undefined);
  const [error, setError] = createSignal("");
  const [picked, setPicked] = createSignal("");
  const [choice, setChoice] = createSignal(parseChoice(loadProgressChoice()));

  onSettled(() => {
    let closed = false;
    let timer: ReturnType<typeof setTimeout>;
    const refresh = async () => {
      let next: ProgressDTO | undefined;
      let failure = "";
      try {
        next = await getProgress();
        failure = next.error && `Some histories could not be read. ${next.error}`;
      } catch (err: unknown) {
        failure = `Could not read the history: ${String(err)}`;
      }
      if (closed) {
        return;
      }
      if (next) {
        setProgress(next);
      }
      setError(failure);
      timer = setTimeout(refresh, REFRESH_MS);
    };
    void refresh();
    return () => {
      closed = true;
      clearTimeout(timer);
    };
  });

  const characters = () => progress()?.characters ?? [];
  // Without a pick, the first one: who is playing, or who played last.
  const character = createMemo(
    () => characters().find((c) => keyOf(c) === picked()) ?? characters()[0],
  );
  // By name, since a select shows the wrong option when the chosen one moves.
  const options = () =>
    characters()
      .map((c) => ({ key: keyOf(c), label: `${c.name} (${c.server})` }))
      .sort((a, b) => a.label.localeCompare(b.label));
  const change = (next: Partial<Choice>) => {
    const all = { ...choice(), ...next };
    setChoice(all);
    saveProgressChoice(all);
  };
  const toggle = (id: MetricId) => {
    const shown = choice().shown;
    change({ shown: shown.includes(id) ? shown.filter((x) => x !== id) : [...shown, id] });
  };

  return (
    <div class="mx-auto w-full max-w-6xl p-6">
      <PageHeader title="Progress" description="How your fame grows, day by day.">
        <Show when={characters().length > 1}>
          <label class="flex shrink-0 items-center gap-2 text-xs text-mist">
            Character
            <select
              class="rounded-lg border border-white/15 bg-panel-2 px-2 py-1 text-sm text-fg focus-visible:outline-2 focus-visible:outline-gold-bright"
              onChange={(e) => setPicked(e.currentTarget.value)}
            >
              <For each={options()} keyed={(o) => o.key}>
                {(o) => (
                  <option value={o().key} selected={o().key === keyOf(character() as CharacterDTO)}>
                    {o().label}
                  </option>
                )}
              </For>
            </select>
          </label>
        </Show>
      </PageHeader>
      <Show when={error()}>
        <p
          role="alert"
          class="mb-4 rounded-xl border border-red-400/40 bg-panel-2 p-4 text-sm text-red-200"
        >
          {error()}
        </p>
      </Show>
      {/* The game names the character only on login and when a map loads. */}
      <Show when={snapshot().online && !snapshot().player}>
        <p
          role="status"
          class="mb-4 rounded-xl border border-gold/30 bg-panel-2 p-4 text-sm text-gold-bright"
        >
          Change maps or log in again so Albion Lens can tell which character you are playing. Fame
          earned before that is added with your next gain.
        </p>
      </Show>
      <Show
        when={character()}
        fallback={
          <Show when={progress()}>
            <EmptyState
              title="No progress yet."
              hint="Play with Albion Lens open: change maps once, then gain some fame or open your profile in the game."
            />
          </Show>
        }
      >
        {(c) => (
          <>
            <TotalCard character={c()} />
            <TypeCards character={c()} />
            <section aria-labelledby="progress-by-day" class="mt-6">
              <h3 id="progress-by-day" class="section-title">
                By day
              </h3>
              <div class="mt-2 flex flex-wrap justify-between gap-3">
                <fieldset class="flex flex-wrap gap-2">
                  <legend class="sr-only">Period</legend>
                  <For each={PERIODS}>
                    {(days) => (
                      <Toggle
                        on={choice().days === days}
                        label={days ? `${days} days` : "All"}
                        onClick={() => change({ days })}
                      />
                    )}
                  </For>
                </fieldset>
                <fieldset class="flex flex-wrap gap-2">
                  <legend class="sr-only">Values</legend>
                  <For each={MODES}>
                    {(m) => (
                      <Toggle
                        on={choice().mode === m.id}
                        label={m.label}
                        onClick={() => change({ mode: m.id })}
                      />
                    )}
                  </For>
                </fieldset>
              </div>
              <fieldset class="mt-3 flex flex-wrap gap-2">
                <legend class="sr-only">What to show</legend>
                <For each={METRICS}>
                  {(m) => (
                    <Toggle
                      on={choice().shown.includes(m.id)}
                      label={m.label}
                      onClick={() => toggle(m.id)}
                    />
                  )}
                </For>
              </fieldset>
              <For
                each={METRICS.filter((m) => choice().shown.includes(m.id))}
                fallback={
                  <EmptyState title="Nothing selected." hint="Choose at least one item above." />
                }
              >
                {(m) => (
                  <ProgressChart
                    label={m.label}
                    points={series(c(), m.id, choice().days, localDate(new Date()))}
                    mode={choice().mode}
                  />
                )}
              </For>
            </section>
          </>
        )}
      </Show>
    </div>
  );
}
