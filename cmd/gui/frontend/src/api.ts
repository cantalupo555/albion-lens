import { Call, Clipboard, Events } from "@wailsio/runtime";

// Wire DTOs mirroring internal/gui snapshot.go JSON shapes. The golden
// fixture in internal/gui/testdata/snapshot.json guards this shape.

export interface StatValues {
  fame: number;
  silver: number;
  respec: number;
  respec_silver: number;
  kills: number;
  deaths: number;
  loot: number;
}

export interface ServerDTO {
  name: string;
  known: boolean;
}

export interface ZoneDTO {
  display: string;
  map_type: string;
  cluster_index: string;
  island_name: string;
  has_dungeon_info: boolean;
}

export interface ParserDTO {
  packets_received: number;
  packets_processed: number;
  packets_malformed: number;
  events_decoded: number;
  events_used: number;
  events_dropped: number;
  packets_per_second: number;
  uptime_seconds: number;
}

export interface PartyMemberDTO {
  name: string; // empty until the game told it
  self: boolean; // the local player
}

export interface DungeonRunDTO {
  entered_at: string;
  exited_at: string;
  mode: string;
  faction: string;
  tier: number;
  level: number;
  status: string;
  close_at: string;
  fame: number;
  silver: number;
  respec: number;
  respec_silver: number;
  kills: number;
  deaths: number;
  loot: number;
  loot_value: number; // in silver, of the items with a value
  loot_unvalued: number; // items without one
  black_market_gain: number; // how much more some of it is worth on the Black Market
  // Of the whole party with the player, near them. Null in the runs of older versions.
  party_loot: RunLootDTO | null;
  greater: boolean; // the larger Mists
  rarity: string; // of the Mists, empty when unknown
  difficulty: string; // of a Corrupted Dungeon, or Duo or Trio in the Abyssal Depths, empty when unknown
  dungeon: string; // name of a static dungeon, empty when unknown and in other content
  map: string; // with the entrance, empty when unknown
  floors: number; // the player was on; 0 in the runs of older versions
  party: number; // most players at once; 0 in the runs of older versions
  points: RunPointsDTO[]; // only the kinds that were gained
  chests: ChestCountDTO[]; // only the ones that the player opened
}

export interface RunLootDTO {
  items: number;
  value: number; // in silver, of the items with a value
  unvalued: number; // items without one
}

export interface ChestKindDTO {
  name: string;
  rarity: string; // empty when it is not known
  boss: boolean;
}

export interface ChestCountDTO extends ChestKindDTO {
  count: number;
}

export interface RunChestDTO extends ChestKindDTO {
  opened_at: string;
  items: RunItemDTO[]; // that the player took, the most valuable first
}

export interface RunItemDTO {
  item: string;
  item_name: string;
  quality: number; // from 1 on, 0 for items without one
  amount: number;
  value: number; // of all, in silver
  valued: boolean;
  black_market: number; // like value, for a sale on the Black Market, 0 when unknown
}

export interface RunPointsDTO {
  name: string;
  gained: number;
}

export interface PlaySessionDTO extends StatValues {
  started_at: string;
  /** Last game traffic seen, also while the session is active. */
  ended_at: string;
  active: boolean;
  server: string;
}

export interface LogDTO {
  level: string;
  message: string;
  timestamp: string;
}

// GameDataDTO tells where item names come from. folder is empty without any.
export interface GameDataDTO {
  folder: string;
  items: number;
}

export interface Snapshot {
  /** Of the app, "dev" in a build that is not a release. Empty until the first answer. */
  version: string;
  player: string;
  online: boolean;
  debug: boolean;
  server: ServerDTO;
  zone: ZoneDTO;
  game_data: GameDataDTO;
  session: StatValues;
  totals: StatValues;
  /** Local day the totals began, empty when unknown. */
  totals_since: string;
  today: StatValues;
  /** What the character has, null until the game told. */
  balance: { silver: number; gold: number } | null;
  /** What silver costs in dollars, null while a price is not known. */
  dollars: DollarsDTO | null;
  party: PartyMemberDTO[]; // the local player first; empty without a party
  parser: ParserDTO;
  active_dungeon?: DungeonRunDTO;
  recent_runs: DungeonRunDTO[];
  play_sessions: PlaySessionDTO[];
  logs: LogDTO[];
  debug_filter: DebugCodeDTO[];
}

export interface DebugCodeDTO {
  code: number;
  name: string;
  count: number;
  hidden: boolean;
}

export interface FameDataDTO {
  gained: number;
  total: number;
  all_time: number;
  daily: number;
}

export interface SilverDataDTO {
  amount: number;
  total: number;
  daily: number;
  counted: boolean;
  looted_by: string;
  looted_from: string;
}

export interface LootDataDTO {
  item_name: string;
  unique_name: string; // for the icon, at /icons/<unique_name>.png; empty when unknown
  quantity: number;
  looted_by: string;
  looted_from: string;
}

export interface KillDataDTO {
  total_kills: number;
}

export interface DeathDataDTO {
  victim: string;
  killer: string;
  total_deaths: number;
}

export interface RespecDataDTO {
  gained: number;
  paid_silver: number;
  total: number;
  total_silver: number;
  daily: number;
}

export interface ZoneDataDTO {
  map_type: string;
  display: string;
  island_name: string;
  cluster_index: string;
  previous: string;
}

export interface EventDataDTO {
  fame?: FameDataDTO;
  silver?: SilverDataDTO;
  loot?: LootDataDTO;
  kill?: KillDataDTO;
  death?: DeathDataDTO;
  respec?: RespecDataDTO;
  zone?: ZoneDataDTO;
  debug_name?: string;
  debug_code?: number;
}

export interface EventDTO {
  type: string;
  message: string;
  timestamp: string;
  data?: EventDataDTO;
}

export const METHOD_GET_SNAPSHOT =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.GetSnapshot";
export const METHOD_SET_DEBUG = "github.com/cantalupo555/albion-lens/internal/gui.Service.SetDebug";
export const METHOD_SET_DEBUG_HIDDEN =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.SetDebugHidden";

export const METHOD_START_PLAY_SESSION =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.StartPlaySession";

export function getSnapshot(): Promise<Snapshot> {
  return Call.ByName(METHOD_GET_SNAPSHOT) as Promise<Snapshot>;
}

export function setDebug(enabled: boolean): Promise<void> {
  return Call.ByName(METHOD_SET_DEBUG, enabled) as Promise<void>;
}

export function setDebugHidden(code: number, hidden: boolean): Promise<void> {
  return Call.ByName(METHOD_SET_DEBUG_HIDDEN, code, hidden) as Promise<void>;
}

export function startPlaySession(): Promise<void> {
  return Call.ByName(METHOD_START_PLAY_SESSION) as Promise<void>;
}

export function onSnapshot(handler: (snapshot: Snapshot) => void): () => void {
  return Events.On("albion:snapshot", (ev) => handler(ev.data as Snapshot));
}

export function onEvents(handler: (batch: EventDTO[]) => void): () => void {
  return Events.On("albion:events", (ev) => handler(ev.data as EventDTO[]));
}

export function onLog(handler: (log: LogDTO) => void): () => void {
  return Events.On("albion:log", (ev) => handler(ev.data as LogDTO));
}

export const METHOD_CHOOSE_GAME_FOLDER =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.ChooseGameFolder";

// chooseGameFolder opens the folder dialog. It also resolves when the user
// gives up.
export function chooseGameFolder(): Promise<void> {
  return Call.ByName(METHOD_CHOOSE_GAME_FOLDER) as Promise<void>;
}

/** The total fame of one day. The date is local, like "2026-12-27". */
export interface FameDayDTO {
  date: string;
  total: number;
  gained: number;
  /** Earned while Albion Lens was not following the character. */
  away: number;
  /** What was seen being gained in each type. */
  pve: number;
  gathering: number;
  crafting: number;
  /** Fish caught and eaten. The game leaves the eaten ones out of the total. */
  fishing: number;
  /** The total of each type at the end of the day, when known. */
  types: FameTypesDTO | null;
}

export interface FameTypesDTO {
  pvp: number;
  pve: number;
  gathering: number;
  crafting: number;
}

/** The last profile read on one day. */
export interface FameProfileDTO {
  date: string;
  read_at: string;
  pvp: number;
  pve: number;
  gathering: number;
  crafting: number;
  players_killed: number;
}

export interface CharacterDTO {
  name: string;
  server: string;
  current: boolean;
  started_at: string;
  start_total: number;
  total: number;
  days: FameDayDTO[];
  profiles: FameProfileDTO[];
  /** The last profile plus the gains seen since. null until one was read. */
  types: FameTypesDTO | null;
  /** Earned since the last profile, without a known type. */
  untyped: number;
  /** When Albion Lens began to tell the type of each gain. */
  types_since: string | null;
  /** null until the game reported it. */
  respec: ReSpecDTO | null;
  /** The city of the faction, empty without one. */
  faction: string;
  /** The rank in the faction. null when the standing or the ranks are not known. */
  rank: RankDTO | null;
  /** Ranks of the standings outside the factions. One is missing when it is not known. */
  standing_ranks: Partial<Record<PointKind, RankDTO>>;
  /** Only the kinds that were seen, and only those of the current faction. */
  points: Partial<Record<PointKind, PointsDTO>>;
}

/** next_at is 0 for the highest rank. next is also empty when the game has no title for it. */
export interface RankDTO {
  title: string;
  next: string;
  next_at: number;
}

export type PointKind =
  "might" | "favor" | "challenge" | "infamy" | "faction_points" | "faction_standing" | StandingKind;

/** The standings outside the factions. */
export type StandingKind =
  "standing_brecilien" | "standing_smugglers" | "standing_antiquarian" | "standing_dragons";

/** One kind of points. Unlike fame, points have fractions. */
export interface PointsDTO {
  since: string;
  /** What the character has, null when the game did not tell. */
  total: number | null;
  days: PointsDayDTO[];
  /**
   * Progress of the daily bonus, for the challenge and the faction points. day is
   * in UTC. checked is false when points of the faction may be missing.
   */
  daily: { day: string; points: number; checked: boolean } | null;
}

/** total can fall, since some points can be spent. */
export interface PointsDayDTO {
  date: string;
  total: number | null;
  gained: number;
}

/** What a character has in ReSpec, the credits that a mastered item earns. */
export interface ReSpecDTO {
  since: string;
  total: number;
  days: ReSpecDayDTO[];
}

/** total can fall, since ReSpec is there to be spent. */
export interface ReSpecDayDTO {
  date: string;
  total: number;
  gained: number;
  silver: number;
}

export interface ChallengeDTO {
  daily: number;
  total: number;
}

/** error tells which histories could not be read; the others are still there. */
export interface ProgressDTO {
  characters: CharacterDTO[];
  error: string;
  /** Goals of the challenge of the month, null when the game did not tell. */
  challenge: ChallengeDTO | null;
  /** Faction points of one day that give a reward each, from the lowest. Can be empty. */
  faction_daily: number[];
}

export const METHOD_GET_PROGRESS =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.GetProgress";

export function getProgress(): Promise<ProgressDTO> {
  return Call.ByName(METHOD_GET_PROGRESS) as Promise<ProgressDTO>;
}

/** Sums of harvests. bonus and premium are parts of amount. */
export interface GatheringTotalsDTO {
  harvests: number;
  amount: number;
  bonus: number;
  premium: number;
  value: number; // silver, as the game estimated it
  unvalued: number; // the part of amount without a known value
  active_ms: number; // without the long pauses
}

/** One resource, by its unique name, or one map, by its cluster index. */
export interface GatheringGroupDTO extends GatheringTotalsDTO {
  id: string;
  name: string;
}

/** The most valuable groups come first. */
export interface GatheringPeriodDTO extends GatheringTotalsDTO {
  resources: GatheringGroupDTO[];
  maps: GatheringGroupDTO[];
}

export type GatheringPeriods = Record<
  "session" | "today" | "week" | "month" | "all",
  GatheringPeriodDTO
>;

export interface CharacterGatheringDTO {
  name: string;
  server: string;
  current: boolean;
  since: string;
  periods: GatheringPeriods;
}

/** error tells which histories could not be read; the others are still there. */
export interface GatheringDTO {
  characters: CharacterGatheringDTO[];
  error: string;
}

/** An item with the value of one, in silver. */
export interface LootBestDTO {
  name: string;
  value: number;
}

/** Sums of the loot of a period. */
export interface LootTotalsDTO {
  records: number;
  amount: number;
  value: number; // silver, as the game estimated it
  unvalued: number; // the part of amount without a known value
  black_market_items: number; // the part of amount worth more on the Black Market
  black_market_gain: number; // how much more, in silver
  active_ms: number; // without the long pauses
  best: LootBestDTO | null; // null when no value is known
  takers: LootTakerDTO[]; // the ones with the most first, empty in the own loot
}

/** What one person took. */
export interface LootTakerDTO {
  name: string; // empty for someone of the party who is not known
  guild: string; // the last known, empty without one
  alliance: string;
  amount: number;
  value: number; // silver, as the game estimated it
  unvalued: number; // the part of amount without a known value
  last: string;
}

export type LootPeriods = Record<"session" | "today" | "week" | "month" | "all", LootTotalsDTO>;

/** An item taken from one kind of source on one map, without a long pause. */
export interface LootRecordDTO {
  // Who took it. Empty in the own loot, and for someone of the party who is not known.
  by: string;
  by_guild: string; // empty when there is none or it is not known
  by_alliance: string;
  item: string; // unique name
  item_name: string;
  quality: number; // 1 to 5, or 0 for items without one
  from: string; // as the game sends it
  from_name: string;
  map: string;
  map_name: string;
  first: string;
  last: string;
  amount: number;
  value: number; // silver, for amount
  valued: boolean;
  black_market: number; // like value, for a sale on the Black Market, 0 when unknown
}

export interface CharacterLootDTO extends LootListDTO {
  name: string;
  server: string;
  current: boolean;
  /** What the character saw others take, without a known value. */
  others: LootListDTO;
}

export interface LootListDTO {
  since: string; // not a time without records
  periods: LootPeriods;
  /** The last taken come first, so those of a period are at the start. May be cut. */
  records: LootRecordDTO[];
}

/** error tells which histories could not be read; the others are still there. */
export interface LootDTO {
  characters: CharacterLootDTO[];
  error: string;
}

export const METHOD_GET_LOOT = "github.com/cantalupo555/albion-lens/internal/gui.Service.GetLoot";

export function getLoot(): Promise<LootDTO> {
  return Call.ByName(METHOD_GET_LOOT) as Promise<LootDTO>;
}

export const METHOD_EXPORT_OTHERS_LOOT =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.ExportOthersLoot";

/**
 * Asks the user for a file and writes there what others took in a period. Resolves to
 * the path, or to nothing when the user gives up.
 */
export function exportOthersLoot(
  name: string,
  server: string,
  period: keyof LootPeriods,
): Promise<string> {
  return Call.ByName(METHOD_EXPORT_OTHERS_LOOT, name, server, period) as Promise<string>;
}

/** 30 days of Premium, in the dollars of the shop and in the silver of the game. */
export interface DollarsDTO {
  premium_usd: number;
  premium_silver: number;
  gold_price: number; // of one gold, in silver
  seen_at: string; // when gold had that price
}

export const METHOD_SET_DOLLARS =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.SetDollars";

/** Chooses whether the app asks for the gold price, which the dollars need. */
export function setDollars(on: boolean): Promise<void> {
  return Call.ByName(METHOD_SET_DOLLARS, on) as Promise<void>;
}

/** What the player or a party member did since the last reset of the damage meter. */
export interface FighterDTO {
  name: string; // empty until it is known
  self: boolean;
  damage: number;
  healing: number;
  overhealing: number; // the part of the heals that found the health full
  combat_ms: number;
  dps: number; // per second of combat, 0 without any
  hps: number;
  weapon: string; // unique name, empty until it is known
  weapon_name: string;
}

/** What the damage meter still misses after a start in the middle of a map. */
export interface DamageSetupDTO {
  mid_map: boolean; // the rest counts only then
  self: boolean; // the hits of the player count
  party: boolean; // the members are known
  waiting: string[]; // members whose hits do not count yet
}

export interface DamageDTO {
  fighters: FighterDTO[];
  setup: DamageSetupDTO;
  error: string;
}

/** A spell that a player chose. */
export interface SpellDTO {
  spell: string; // unique name, for the icon at /spell-icons/<spell>.png
  name: string;
}

/** The item of one slot. */
export interface GearItemDTO {
  item: string; // unique name, empty for an empty slot, or "#" and a number when it has none
  name: string;
  spells: SpellDTO[]; // empty until they are known, and where there is no choice
}

export interface MemberGearDTO {
  name: string; // empty until it is known
  self: boolean;
  item_power: number; // the average when the game told it, 0 until then
  item_power_at: string; // not a time while item_power is 0
  // Main hand, off hand, head, chest, shoes, bag, cape, mount, potion and food, or empty
  // until the game described the player.
  gear: GearItemDTO[];
}

export interface PartyDTO {
  members: MemberGearDTO[]; // the local player first; empty without a party
  unknown: boolean; // there is a party, but not yet who is in it
  error: string;
}

export const METHOD_GET_PARTY = "github.com/cantalupo555/albion-lens/internal/gui.Service.GetParty";

export function getParty(): Promise<PartyDTO> {
  return Call.ByName(METHOD_GET_PARTY) as Promise<PartyDTO>;
}

export const METHOD_GET_RUN_CHESTS =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.GetRunChests";

/** The chests of the dungeon run with that entered_at. */
export function getRunChests(entered: string): Promise<RunChestDTO[]> {
  return Call.ByName(METHOD_GET_RUN_CHESTS, entered) as Promise<RunChestDTO[]>;
}

export const METHOD_GET_DAMAGE =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.GetDamage";
export const METHOD_RESET_DAMAGE =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.ResetDamage";

export const METHOD_SET_DAMAGE_RESET =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.SetDamageResetOnMap";

export function getDamage(): Promise<DamageDTO> {
  return Call.ByName(METHOD_GET_DAMAGE) as Promise<DamageDTO>;
}

export function resetDamage(): Promise<void> {
  return Call.ByName(METHOD_RESET_DAMAGE) as Promise<void>;
}

/** Chooses whether each map change starts the damage meter from zero. */
export function setDamageResetOnMap(on: boolean): Promise<void> {
  return Call.ByName(METHOD_SET_DAMAGE_RESET, on) as Promise<void>;
}

export function copyText(text: string): Promise<void> {
  return Clipboard.SetText(text);
}

export const METHOD_GET_GATHERING =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.GetGathering";

export function getGathering(): Promise<GatheringDTO> {
  return Call.ByName(METHOD_GET_GATHERING) as Promise<GatheringDTO>;
}

/** A release newer than the running version. */
export interface UpdateDTO {
  version: string;
  current: string;
}

export const METHOD_CHECK_UPDATE =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.CheckUpdate";
export const METHOD_OPEN_UPDATE_PAGE =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.OpenUpdatePage";

/** null when the running version is the newest. */
export function checkUpdate(): Promise<UpdateDTO | null> {
  return Call.ByName(METHOD_CHECK_UPDATE) as Promise<UpdateDTO | null>;
}

export function openUpdatePage(): Promise<void> {
  return Call.ByName(METHOD_OPEN_UPDATE_PAGE) as Promise<void>;
}

export interface FoundItemDTO {
  item: string; // unique name
  name: string; // with the tier
}

export interface FoundItemsDTO {
  items: FoundItemDTO[];
  more: boolean; // some were left out
}

/** A part of the menu of the market, as the game has it. */
export interface CategoryDTO {
  id: string; // with the ones above it in front: weapons/axe
  name: string;
  subs: CategoryDTO[];
}

export const METHOD_GET_MARKET_CATEGORIES =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.GetMarketCategories";

export function getMarketCategories(): Promise<CategoryDTO[]> {
  return Call.ByName(METHOD_GET_MARKET_CATEGORIES) as Promise<CategoryDTO[]>;
}

export interface OfferDTO {
  silver: number;
  at: string; // when a player saw it
}

/** What an item of one quality costs in one place. An offer that is not known is null. */
export interface MarketPriceDTO {
  place: string;
  quality: number;
  sell: OfferDTO | null; // the cheapest that someone sells it for
  buy: OfferDTO | null; // the most that someone pays for it
}

export const METHOD_SEARCH_ITEMS =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.SearchItems";

/** An empty category, tier 0 and enchantment -1 are for all. */
export function searchItems(
  text: string,
  category: string,
  tier: number,
  enchantment: number,
): Promise<FoundItemsDTO> {
  return Call.ByName(
    METHOD_SEARCH_ITEMS,
    text,
    category,
    tier,
    enchantment,
  ) as Promise<FoundItemsDTO>;
}

export const METHOD_GET_MARKET_PRICES =
  "github.com/cantalupo555/albion-lens/internal/gui.Service.GetMarketPrices";

/** Asks the Albion Online Data Project, through the backend. */
export function getMarketPrices(server: string, item: string): Promise<MarketPriceDTO[]> {
  return Call.ByName(METHOD_GET_MARKET_PRICES, server, item) as Promise<MarketPriceDTO[]>;
}
