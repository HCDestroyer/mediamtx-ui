import type { RadioEndpoint, RadioInput, RadioStation, RadioStationView } from "./radio";
import { byPriority, newPassword } from "./radio";

/** The booths of a station, the one that takes the air first on top. A relay is not one: the station fetches it by itself. */
export function boothsOf(station: Pick<RadioStation, "inputs">): RadioInput[] {
  return byPriority(station.inputs).filter((i) => i.url === undefined || i.url === "");
}

/** What a booth is called on screen. */
export const boothName = (i: Pick<RadioInput, "id" | "name">): string => i.name || i.id;

/** The station alone, as the server takes it back: it refuses the view's own fields (live state, addresses). */
export function stationBody(view: RadioStationView | RadioStation): RadioStation {
  const { live: _live, links: _links, outputsLive: _outputsLive, listenPath: _listenPath, outputPaths: _outputPaths, pagePath: _pagePath, recording: _recording, ...rest } = view as RadioStationView;
  return { ...rest, inputs: rest.inputs.map((i) => ({ ...i })) };
}

export function nextInputId(inputs: readonly RadioInput[]): string {
  for (let n = 2; ; n++) if (!inputs.some((i) => i.id === `cabina${n}`)) return `cabina${n}`;
}

/** "over" takes the air from the others when it connects; "under" waits for them to leave. */
export type BoothPlace = "over" | "under";

const LIMIT = 1000; // the server's: -1000 to 1000

/** The inputs with one more booth, over or under all the others, and that booth. */
export function withBooth(inputs: readonly RadioInput[], name: string, place: BoothPlace, password = newPassword()): { inputs: RadioInput[]; booth: RadioInput } {
  const order = byPriority(inputs);
  const top = order[0]?.priority ?? -10;
  const low = order.at(-1)?.priority ?? 10;
  const booth: RadioInput = { id: nextInputId(inputs), name: name.trim(), password, priority: place === "over" ? top + 10 : low - 10 };
  if (Math.abs(booth.priority) <= LIMIT) return { inputs: [...inputs, booth], booth };
  // No room left at that end: the same order again, counted from zero.
  const all = place === "over" ? [booth, ...order] : [...order, booth];
  const renumbered = all.map((x, i) => ({ ...x, priority: (all.length - 1 - i) * 10 }));
  return { inputs: renumbered, booth: renumbered.find((x) => x.id === booth.id) as RadioInput };
}

/** What the connect screen shows: a station and one of its booths. */
export interface Picked {
  station?: RadioStationView;
  /** Undefined while the one asked for has not arrived: never another one's details in its place. */
  booth?: RadioInput;
  booths: RadioInput[];
}

/** Finds the chosen station and booth in the list as it is now. Without a booth asked for, the first of the station. */
export function pick(stations: readonly RadioStationView[], stationId: string, boothId: string): Picked {
  const station = stations.find((s) => s.id === stationId);
  const booths = station ? boothsOf(station) : [];
  return { station, booths, booth: boothId ? booths.find((b) => b.id === boothId) : booths[0] };
}

/** The addresses Nodo Radio Cabina, the PC program, takes whole: with them there is nothing else to type. */
export interface CabinaAddress {
  /** The one to use first: SRT, which stands lost packets, or Icecast with SRT off. */
  main: string;
  /** Icecast, for networks that let no UDP through; absent when it is the main one. */
  other?: string;
}

export function cabinaAddress(ep: RadioEndpoint, station: Pick<RadioStation, "id" | "name">, booth: RadioInput): CabinaAddress {
  const direct = new URL(ep.direct);
  const port = direct.port || "80";
  const name = `name=${encodeURIComponent(`${station.name || station.id} · ${boothName(booth)}`)}`;
  const icecast = `icecast://source:${encodeURIComponent(booth.password)}@${direct.hostname}:${port}/${station.id}?${name}`;
  if (!ep.srtPort) return { main: icecast };
  // The titles of an SRT booth go to the radio port, 8000 unless the address says another.
  const meta = port === "8000" ? "" : `&meta=${port}`;
  return { main: `srt://${direct.hostname}:${ep.srtPort}?streamid=${encodeURIComponent(`${station.id}:${booth.password}`)}${meta}&${name}`, other: icecast };
}

export type BoothState = "waiting" | "onAir" | "ready" | "stalled";

/** How the booth is doing now, so whoever connects it sees it arrive. */
export function boothState(station: Pick<RadioStationView, "live">, booth: Pick<RadioInput, "id">): BoothState {
  const src = station.live.sources.find((x) => !x.hold && x.input === booth.id);
  if (!src) return "waiting";
  if (src.onAir) return "onAir";
  return src.alive ? "ready" : "stalled";
}
