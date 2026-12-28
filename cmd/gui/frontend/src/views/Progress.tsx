import { createMemo, createSignal, For, onSettled, Show } from "solid-js";
import {
  type ChallengeDTO,
  type CharacterDTO,
  getProgress,
  type PointKind,
  type ProgressDTO,
  type RankDTO,
} from "../api";
import EmptyState from "../components/EmptyState";
import PageHeader from "../components/PageHeader";
import ProgressChart from "../components/ProgressChart";
import { formatAmount, formatDateTime, formatInt } from "../format";
import {
  type Choice,
  challengeNow,
  FAME_TYPES,
  type FameType,
  factionToday,
  formatDay,
  GROUPS,
  gainSeen,
  gainToday,
  lastProfile,
  localDate,
  METRICS,
  type MetricId,
  PERIODS,
  parseChoice,
  STANDINGS,
  series,
  sinceDay,
  summarize,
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

function ReSpecCard(props: { character: CharacterDTO }) {
  const today = (id: MetricId) => gainToday(props.character, id, localDate(new Date()));
  return (
    <div class="rounded-xl border border-gold/30 bg-panel p-4">
      <p class="text-xs uppercase tracking-wider text-mist">ReSpec</p>
      <Show
        when={props.character.respec}
        fallback={
          <>
            <p class="mt-1 text-3xl font-semibold">–</p>
            <p class="mt-2 text-xs text-mist">Change maps in the game to see it.</p>
          </>
        }
      >
        {(respec) => (
          <>
            <p class="mt-1 flex flex-wrap items-baseline gap-x-3">
              <span class="text-3xl font-semibold tabular-nums">{formatInt(respec().total)}</span>
              <span class="text-sm text-gold-bright">{`+${formatInt(today("respec"))} today`}</span>
            </p>
            <p class="mt-2 text-xs text-mist">
              {`${formatInt(today("respec_silver"))} silver spent on it today`}
            </p>
          </>
        )}
      </Show>
    </div>
  );
}

function TypeCard(props: {
  label: string;
  value: string;
  goal?: number | undefined;
  today: number;
  note?: string;
}) {
  return (
    <div class="rounded-xl border border-white/10 bg-panel p-4">
      <p class="text-xs uppercase tracking-wider text-mist">{props.label}</p>
      <p class="mt-1 text-xl font-semibold tabular-nums">
        {props.value}
        <Show when={props.goal}>
          {" "}
          <span class="whitespace-nowrap text-sm font-normal text-mist">
            {`/ ${formatInt(props.goal ?? 0)}`}
          </span>
        </Show>
      </p>
      <Show when={props.today > 0}>
        <p class="mt-1 text-xs text-gold-bright">{`+${formatAmount(props.today)} today`}</p>
      </Show>
      <Show when={props.note}>
        <p class="mt-1 whitespace-pre-line text-xs text-mist">{props.note}</p>
      </Show>
    </div>
  );
}

function TypeCards(props: { character: CharacterDTO }) {
  const c = () => props.character;
  const since = () => sinceDay(c());
  const today = (id: MetricId) => gainToday(c(), id, localDate(new Date()));
  const value = (id: FameType) => {
    const types = c().types;
    if (types) {
      return formatInt(types[id]);
    }
    // Without a profile only what was seen is known, and never PvP.
    return id === "pvp" ? "–" : formatInt(gainSeen(c(), id));
  };
  const hint = () => {
    const profile = lastProfile(c());
    if (profile) {
      return `Updated as you play. Profile last read on ${formatDateTime(profile.read_at)}.`;
    }
    return "Only what was gained with Albion Lens open. Open your profile in the game to see the totals.";
  };
  return (
    <section aria-labelledby="fame-by-type" class="mt-6">
      <div class="flex flex-wrap items-baseline gap-x-3">
        <h3 id="fame-by-type" class="section-title">
          Fame by type
        </h3>
        <Show when={c().types || since()}>
          <p class="text-xs text-mist">{hint()}</p>
        </Show>
      </div>
      <Show
        when={c().types || since()}
        fallback={
          <EmptyState
            title="No fame by type yet."
            hint="Gain some fame, or open your own profile in the game to see it here."
          />
        }
      >
        <div class="mt-2 grid grid-cols-2 gap-4 md:grid-cols-3 lg:grid-cols-5">
          <For each={FAME_TYPES}>
            {(id) => (
              <TypeCard
                label={METRICS.find((m) => m.id === id)?.label ?? id}
                value={value(id)}
                today={today(id)}
              />
            )}
          </For>
          <TypeCard
            label="Fishing"
            value={formatInt(gainSeen(c(), "fishing"))}
            today={today("fishing")}
            note={since() ? `Since ${formatDay(since() as string)}` : "Not counted yet"}
          />
        </div>
        <Show when={c().untyped > 0}>
          <p class="mt-2 text-xs text-mist">
            {`${formatInt(c().untyped)} fame has no type yet. Open your profile in the game to update it.`}
          </p>
        </Show>
      </Show>
    </section>
  );
}

const formatPoints = (n: number | null | undefined) => (n == null ? "–" : formatAmount(n));

function nextRank(rank: RankDTO) {
  if (!rank.next_at) {
    return "\nHighest rank";
  }
  return rank.next && `\nNext: ${rank.next}`;
}

function PointCards(props: {
  character: CharacterDTO;
  goals: ChallengeDTO | null;
  factionDaily: number[];
}) {
  const today = (kind: PointKind) => gainToday(props.character, kind, localDate(new Date()));
  const might = () => props.character.points.might?.days ?? [];
  const since = () => might()[0]?.date;
  const favor = () => props.character.points.favor;
  const challenge = () => challengeNow(props.character, new Date());
  const dailyBonus = (points: number) => {
    const goal = props.goals?.daily;
    if (goal && points >= goal) {
      return "Daily bonus: done";
    }
    return `Daily bonus: ${formatAmount(points)}${goal ? ` / ${formatInt(goal)}` : ""}`;
  };
  const dailyNote = () => {
    const now = challenge();
    return now ? dailyBonus(now.daily) : "Change maps in the game to see it.";
  };
  const faction = () => props.character.faction || "Join a faction and change maps to see it.";
  const factionNote = () => {
    if (!props.character.faction || !props.factionDaily.length) {
      return faction();
    }
    const { points, checked } = factionToday(props.character, new Date());
    const goal = props.factionDaily.find((g) => points < g);
    const reward = goal
      ? `Daily reward: ${formatAmount(points)} / ${formatInt(goal)}`
      : "Daily rewards: done";
    const hint = goal && !checked ? "\nOpen the faction window in the game to check it." : "";
    return `${faction()}\n${reward}${hint}`;
  };
  const rank = () => {
    const now = props.character.rank;
    if (!now) {
      return faction();
    }
    return `${faction()} · ${now.title}${nextRank(now)}`;
  };
  return (
    <section aria-labelledby="points" class="mt-6">
      <h3 id="points" class="section-title">
        Points
      </h3>
      <div class="mt-2 grid grid-cols-2 gap-4 md:grid-cols-3 lg:grid-cols-5">
        <TypeCard
          label="Might"
          value={formatPoints(since() ? might().reduce((sum, d) => sum + d.gained, 0) : null)}
          today={today("might")}
          note={since() ? `Gained since ${formatDay(since() ?? "")}` : "Defeat a mob to see it."}
        />
        <TypeCard
          label="Favor"
          value={formatPoints(favor()?.total)}
          today={today("favor")}
          note={favor()?.total == null ? "Change maps in the game to see it." : "What you have now"}
        />
        <TypeCard
          label="Challenge"
          value={formatPoints(challenge()?.total)}
          goal={challenge() && props.goals?.total}
          today={today("challenge")}
          note={dailyNote()}
        />
        <TypeCard
          label="Faction Points"
          value={formatPoints(props.character.points.faction_points?.total)}
          today={today("faction_points")}
          note={factionNote()}
        />
        <TypeCard
          label="Faction Standing"
          value={formatPoints(props.character.points.faction_standing?.total)}
          goal={props.character.rank?.next_at}
          today={today("faction_standing")}
          note={rank()}
        />
      </div>
    </section>
  );
}

function StandingCards(props: { character: CharacterDTO }) {
  return (
    <section aria-labelledby="standings" class="mt-6">
      <h3 id="standings" class="section-title">
        Standings
      </h3>
      <div class="mt-2 grid grid-cols-2 gap-4 lg:grid-cols-4">
        <For each={STANDINGS}>
          {(kind) => {
            const total = () => props.character.points[kind]?.total;
            const rank = () => props.character.standing_ranks[kind];
            const note = () => {
              const now = rank();
              if (now) {
                return now.title + nextRank(now);
              }
              return total() == null ? "Change maps in the game to see it." : "";
            };
            return (
              <TypeCard
                label={METRICS.find((m) => m.id === kind)?.label ?? kind}
                value={formatPoints(total())}
                goal={rank()?.next_at}
                today={gainToday(props.character, kind, localDate(new Date()))}
                note={note()}
              />
            );
          }}
        </For>
      </div>
    </section>
  );
}

function SummaryCard(props: { label: string; value: string; note: string }) {
  return (
    <div class="rounded-xl border border-white/10 bg-panel p-4">
      <p class="text-xs uppercase tracking-wider text-mist">{props.label}</p>
      <p class="mt-1 text-xl font-semibold tabular-nums">{props.value}</p>
      <p class="mt-1 text-xs text-mist">{props.note}</p>
    </div>
  );
}

function PeriodSummary(props: { character: CharacterDTO; days: number }) {
  const s = createMemo(() => summarize(props.character, props.days, localDate(new Date())));
  const played = () => (s().played === 1 ? "1 day played" : `${s().played} days played`);
  const change = () => {
    const { gain, before } = s();
    if (!before) {
      return "–";
    }
    const percent = Math.round((gain / before - 1) * 100);
    return `${percent > 0 ? "+" : ""}${formatInt(percent)}%`;
  };
  const compared = () => {
    const { gain, before } = s();
    if (!props.days) {
      return "Choose a shorter period to compare";
    }
    if (before === null) {
      return `Needs ${props.days * 2} days of history`;
    }
    return `${formatInt(gain)} now, ${formatInt(before)} before`;
  };
  return (
    <section aria-label="Total fame in this period" class="mt-4">
      <div class="grid gap-4 sm:grid-cols-3">
        <SummaryCard
          label="Average per day played"
          value={formatInt(s().average ?? 0)}
          note={played()}
        />
        <SummaryCard
          label="Best day"
          value={formatInt(s().best?.gain ?? 0)}
          note={s().best ? formatDay(s().best?.date ?? "") : "No fame in this period"}
        />
        <SummaryCard
          label={
            props.days ? `Compared with the ${props.days} days before` : "Compared with before"
          }
          value={change()}
          note={compared()}
        />
      </div>
      <Show when={s().away > 0}>
        <p class="mt-2 text-xs text-mist">
          {`The average and the best day leave out ${formatInt(s().away)} fame earned while not tracked.`}
        </p>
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
      <PageHeader title="Progress" description="How your character grows, day by day.">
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
            <div class="grid gap-4 md:grid-cols-2">
              <TotalCard character={c()} />
              <ReSpecCard character={c()} />
            </div>
            <TypeCards character={c()} />
            <PointCards
              character={c()}
              goals={progress()?.challenge ?? null}
              factionDaily={progress()?.faction_daily ?? []}
            />
            <StandingCards character={c()} />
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
              <div class="mt-4 flex flex-wrap gap-x-8 gap-y-3">
                <For each={GROUPS}>
                  {(group) => (
                    <fieldset>
                      <legend class="mb-1.5 text-xs text-mist">{group.label}</legend>
                      <div class="flex flex-wrap gap-2">
                        <For each={METRICS.filter((m) => group.ids.includes(m.id))}>
                          {(m) => (
                            <Toggle
                              on={choice().shown.includes(m.id)}
                              label={m.label}
                              onClick={() => toggle(m.id)}
                            />
                          )}
                        </For>
                      </div>
                    </fieldset>
                  )}
                </For>
              </div>
              <PeriodSummary character={c()} days={choice().days} />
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
