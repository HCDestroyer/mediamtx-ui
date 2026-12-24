// Imports: lines from another panel and catalog files. Part of the IPTV module of the agent (src/core/agent/iptv.ts).

export interface IptvImportReport {
  dryRun: boolean;
  categories: number;
  bouquets: number;
  channelsMatched: number;
  lines: number;
  linesSkipped: number;
  unmatched: Array<{ id: string; name: string }>;
  matches: Record<string, string>;
  /** Every old live stream not matched exactly: by a similar name, by hand, or with no service. Older agents omit it. */
  review?: IptvReviewStream[];
  /** The panel users of the dump that own lines, with their credits; they become resellers. Older agents omit it. */
  resellers?: Array<{ username: string; credits: number; lines: number; exists?: boolean }>;
  errors: string[];
}

export interface IptvReviewStream {
  id: string;
  name: string;
  /** The service it goes to; absent: left out. */
  service?: string;
  why?: "similar" | "manual";
  /** How alike the names are, in percent, for why = "similar". */
  score?: number;
}

/** What the operator chose for a stream to review: a service id, "-" to leave it out, or nothing (as reported). */
export function reviewChoice(row: IptvReviewStream, map: Record<string, string>): string {
  return map[row.id] ?? row.service ?? "";
}

/**
 * The services already given to a stream: matched exactly, or chosen for a review row. A row may still take any
 * other service, or keep its own.
 */
export function takenServices(rows: IptvReviewStream[], matches: Record<string, string>, map: Record<string, string>): Set<string> {
  const reviewed = new Set(rows.map((r) => r.id));
  const taken = new Set<string>();
  for (const [old, svc] of Object.entries(matches)) if (!reviewed.has(old)) taken.add(svc);
  for (const r of rows) {
    const c = reviewChoice(r, map);
    if (c && c !== "-") taken.add(c);
  }
  return taken;
}

/** Counts of one kind of item in a catalog import. */
export interface CatalogCounts {
  created: number;
  updated: number;
  unchanged: number;
  skipped: number;
  removed: number;
}

/** What importing a catalog file did, or would do (dryRun). */
export interface CatalogReport {
  dryRun: boolean;
  mode: "merge" | "replace";
  categories: CatalogCounts;
  channels: CatalogCounts;
  bouquets: CatalogCounts;
  packages: CatalogCounts;
  logos: CatalogCounts;
  radios: CatalogCounts;
  /** Channels whose service id is not here, given to the service of the most similar name. */
  matched: Array<{ serviceId: string; name: string; service: string; serviceName: string; score: number }>;
  /** Channels whose service is not here: left out. */
  missing: Array<{ serviceId: string; name: string }>;
  warnings: string[];
}

/** The parts of a catalog file the panel reads before sending it. */
export interface CatalogFile {
  format?: string;
  categories?: unknown[];
  channels?: unknown[];
  bouquets?: unknown[];
  packages?: unknown[];
  logos?: unknown[];
  radios?: unknown[];
}

export const CATALOG_KINDS = ["categories", "channels", "bouquets", "packages", "logos", "radios"] as const;

/** How many items a report would add, change or remove. */
export function catalogChanges(rep: CatalogReport): number {
  return CATALOG_KINDS.reduce((n, k) => n + rep[k].created + rep[k].updated + rep[k].removed, 0);
}
