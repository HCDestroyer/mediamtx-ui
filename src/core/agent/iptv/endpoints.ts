import type { AgentClient } from "../api";
import type { IptvBilling, IptvReport, PayMethod } from "./billing";
import type { AppRelease, DeviceConfig, IptvDevice } from "./devices";
import type { CatalogFile, CatalogReport, IptvImportReport } from "./importing";
import type { AutoLogoReport, IptvBouquet, IptvCategory, IptvChannel, IptvLogo, IptvPackage } from "./lineup";
import type { IptvMessage } from "./messages";
import type { IptvRadio, RadioProbe } from "./radios";
import type { ArgosOutbox, ArgosSync, AudienceReport, AvailabilityReport, IptvSite, LiveAudience, PackageGroups, QualityHistory } from "./reports";
import type { BlockHit, GuideState, IptvConfig, IptvSession, IptvSubscriber, IptvSummary, ListLinks } from "./subscribers";

// The agent's IPTV endpoints. Part of the IPTV module of the agent (src/core/agent/iptv.ts).

const enc = encodeURIComponent;
const base = "/api/v1/iptv";

export function iptvApi(client: AgentClient) {
  const r = client.request.bind(client);
  return {
    config: () => r<IptvConfig>("GET", `${base}/config`),
    saveConfig: (c: IptvConfig) => r<IptvConfig>("PUT", `${base}/config`, c),
    /** The Nodo service's catalog for the saved license: names and logos, never addresses. */
    relayCatalog: () => r<{ servers: { id: string; name: string; logo?: string }[]; error?: string }>("GET", `${base}/relay-catalog`),
    /** New token and secret for Argos → Nodo, returned this once. */
    rotateArgos: () => r<{ token: string; secret: string }>("POST", `${base}/argos/secrets`),
    summary: () => r<IptvSummary>("GET", `${base}/summary`),
    sessions: () => r<IptvSession[]>("GET", `${base}/sessions`),
    kick: (subscriberId: number) => r<void>("DELETE", `${base}/sessions/${subscriberId}`),
    channels: () => r<IptvChannel[]>("GET", `${base}/channels`),
    /** A subscriber's playlist links, with the list key in place of the password (made the first time). */
    blockHits: () => r<BlockHit[]>("GET", `${base}/blocks/hits`),
    lists: (id: number, origin = 0) => r<ListLinks>("GET", `${base}/subscribers/${id}/lists?origin=${origin}`),
    /** A new list key: lists downloaded before stop working. */
    rotateListKey: (id: number, origin = 0) => r<ListLinks>("POST", `${base}/subscribers/${id}/lists/key?origin=${origin}`),
    /** The playlist itself, as text. */
    listFile: (id: number, type: "m3u_plus" | "m3u", output: "ts" | "m3u8" = "ts", origin = 0) => r<string>("GET", `${base}/subscribers/${id}/lists/file?type=${type}&output=${output}&origin=${origin}`),
    logos: () => r<IptvLogo[]>("GET", `${base}/logos`),
    /** Uploads up to 40 pictures (base64 or data: URLs); each answers with its logo or why it was refused. */
    uploadLogos: (files: Array<{ name: string; data: string }>) => r<Array<{ name: string; logo?: IptvLogo; error?: string }>>("POST", `${base}/logos`, { files }, 120_000),
    renameLogo: (id: number, name: string) => r<void>("PUT", `${base}/logos/${id}`, { name }),
    deleteLogo: (id: number) => r<void>("DELETE", `${base}/logos/${id}`),
    autoLogos: (o: { template?: string; overwrite?: boolean; dryRun: boolean; exclude?: string[] }) => r<AutoLogoReport>("POST", `${base}/logos/auto`, o, 150_000),
    saveChannel: (c: Pick<IptvChannel, "serviceId" | "streamId" | "categoryId" | "epgId" | "logo">) => r<IptvChannel>("PUT", `${base}/channels/${enc(c.serviceId)}`, c),
    categories: () => r<IptvCategory[]>("GET", `${base}/categories`),
    saveCategory: (c: Partial<IptvCategory> & { name: string }) => (c.id ? r<IptvCategory>("PUT", `${base}/categories/${c.id}`, c) : r<IptvCategory>("POST", `${base}/categories`, c)),
    deleteCategory: (id: number) => r<void>("DELETE", `${base}/categories/${id}`),
    bouquets: () => r<IptvBouquet[]>("GET", `${base}/bouquets`),
    saveBouquet: (b: Partial<IptvBouquet> & { name: string; channels: string[] }) => (b.id ? r<IptvBouquet>("PUT", `${base}/bouquets/${b.id}`, b) : r<IptvBouquet>("POST", `${base}/bouquets`, b)),
    deleteBouquet: (id: number) => r<void>("DELETE", `${base}/bouquets/${id}`),
    packages: () => r<IptvPackage[]>("GET", `${base}/packages`),
    savePackage: (p: Partial<IptvPackage> & { name: string }) => (p.id ? r<IptvPackage>("PUT", `${base}/packages/${p.id}`, p) : r<IptvPackage>("POST", `${base}/packages`, p)),
    deletePackage: (id: number) => r<void>("DELETE", `${base}/packages/${id}`),
    /** Allowed on Argos packages too: the start channel belongs to Nodo. */
    setPackageStart: (id: number, startChannel: string, startAlways: boolean) => r<IptvPackage>("PUT", `${base}/packages/${id}/start`, { startChannel, startAlways }),
    setPackagePrice: (id: number, price: number) => r<IptvPackage>("PUT", `${base}/packages/${id}/price`, { price }),
    billing: (id: number) => r<IptvBilling>("GET", `${base}/subscribers/${id}/billing`),
    /** The month's collections; month is YYYY-MM, empty for this month. */
    report: (month = "") => r<IptvReport>("GET", `${base}/billing/report${month ? `?month=${enc(month)}` : ""}`),
    /** day 1 to 28 turns billing on; 0 turns it off (the ledger stays). */
    setBilling: (id: number, day: number, grace: number) => r<IptvBilling>("PUT", `${base}/subscribers/${id}/billing`, { day, grace }),
    addMovement: (id: number, m: { kind: "pago" | "ajuste"; amount: number; method?: PayMethod; note?: string }) => r<IptvBilling>("POST", `${base}/subscribers/${id}/movements`, m),
    /** owner: a reseller's user, "@operador" (the operator's own lines) or "@revendedores" (any reseller's); "" for all. */
    subscribers: (q = "", state = "", limit = 500, owner = "") =>
      r<IptvSubscriber[]>("GET", `${base}/subscribers?q=${enc(q)}&state=${enc(state)}&limit=${limit}${owner ? `&owner=${enc(owner)}` : ""}`),
    createSubscriber: (s: Partial<IptvSubscriber> & { username: string; password: string }) => r<IptvSubscriber>("POST", `${base}/subscribers`, s),
    updateSubscriber: (s: IptvSubscriber) => r<IptvSubscriber>("PUT", `${base}/subscribers/${s.id}`, s),
    /** Gives a line to a reseller, or back to the operator with "" (no credits move). */
    handOver: (id: number, owner: string) => r<IptvSubscriber>("PUT", `${base}/subscribers/${id}/owner`, { owner }),
    /** The resellers a line can go to. */
    resellerChoices: async () => (await r<Array<{ username: string; name?: string; disabled: boolean; maxLines: number; lines: number }> | null>("GET", `${base}/resellers`)) ?? [],
    setPassword: (id: number, password: string, username?: string) => r<void>("POST", `${base}/subscribers/${id}/password`, { password, ...(username ? { username } : {}) }),
    deleteSubscriber: (id: number) => r<void>("DELETE", `${base}/subscribers/${id}`),
    devices: (state = "") => r<IptvDevice[]>("GET", `${base}/devices${state ? `?state=${enc(state)}` : ""}`),
    presetDevice: (mac: string, c: DeviceConfig) => r<IptvDevice>("POST", `${base}/devices`, { mac, ...c }),
    importDevices: (data: string) => r<{ added: number; errors: string[] }>("POST", `${base}/devices/import`, { data }, 60_000),
    configureDevice: (id: number, c: DeviceConfig) => r<IptvDevice>("PUT", `${base}/devices/${id}`, c),
    deleteDevice: (id: number) => r<void>("DELETE", `${base}/devices/${id}`),
    linkSubscriber: (id: number, service: string) => r<IptvSubscriber>("POST", `${base}/subscribers/${id}/link`, { service }),
    askArgosPassword: (id: number) => r<{ queued: boolean }>("POST", `${base}/subscribers/${id}/argos-password`),
    argosSync: () => r<ArgosSync>("GET", `${base}/argos/sync`),
    syncArgosNow: () => r<ArgosSync>("POST", `${base}/argos/sync`),
    argosOutbox: () => r<ArgosOutbox>("GET", `${base}/argos/outbox`),
    retryArgosOutbox: () => r<{ retried: number }>("POST", `${base}/argos/outbox/retry`),
    packageGroups: (id: number) => r<PackageGroups>("GET", `${base}/packages/${id}/groups`),
    messages: () => r<IptvMessage[]>("GET", `${base}/messages`),
    qualityHistory: (days = 14) => r<QualityHistory>("GET", `${base}/quality?days=${days}`),
    availability: (days = 7) => r<AvailabilityReport>("GET", `${base}/availability?dias=${days}`),
    liveAudience: () => r<LiveAudience>("GET", `${base}/audience/now`),
    audience: (days = 7) => r<AudienceReport>("GET", `${base}/audience?dias=${days}`),
    saveMessage: (m: Partial<IptvMessage> & Pick<IptvMessage, "kind" | "title" | "target" | "active">) => (m.id ? r<IptvMessage>("PUT", `${base}/messages/${m.id}`, m) : r<IptvMessage>("POST", `${base}/messages`, m)),
    deleteMessage: (id: number) => r<void>("DELETE", `${base}/messages/${id}`),
    radios: () => r<IptvRadio[]>("GET", `${base}/radios`),
    saveRadio: (x: Omit<IptvRadio, "id"> & { id?: number }) => (x.id ? r<IptvRadio>("PUT", `${base}/radios/${x.id}`, x) : r<IptvRadio>("POST", `${base}/radios`, x)),
    deleteRadio: (id: number) => r<void>("DELETE", `${base}/radios/${id}`),
    /** Opens the station from this Nodo for a moment, as a TV would hear it. */
    probeRadio: (id: number) => r<RadioProbe>("POST", `${base}/radios/${id}/probe`),
    /** A message's picture as a data: URL, for the preview. */
    messageImage: (id: number) => r<{ image: string }>("GET", `${base}/messages/${id}/image`).then((v) => v.image),
    /** Uploads a JPEG, PNG or WebP (up to 1 MB) as a data: URL or base64. */
    saveMessageImage: (id: number, data: string) => r<{ image: string }>("PUT", `${base}/messages/${id}/image`, { data }),
    deleteMessageImage: (id: number) => r<void>("DELETE", `${base}/messages/${id}/image`),
    guide: () => r<GuideState>("GET", `${base}/guide`),
    alerts: () => r<{ lastSent?: number; lastError?: string; errorAt?: number }>("GET", `${base}/alerts`),
    /** Sends a test message with the saved settings. */
    testAlert: () => r<void>("POST", `${base}/alerts/test`),
    /** Imports the guides now; read guide() again to see it finish. */
    refreshGuide: () => r<void>("POST", `${base}/guide/refresh`),
    /** The APK on offer; versionCode 0 when there is none. */
    app: async () => ({ package: "", versionCode: 0, versionName: "", size: 0, sha256: "", uploaded: 0, ...(await r<Partial<AppRelease>>("GET", `${base}/app`)) }) as AppRelease,
    /** Uploads an APK (base64 or a data: URL); the node reads its package and version. Large: a long timeout. */
    saveApp: (data: string) => r<AppRelease>("PUT", `${base}/app`, { data }, 300_000),
    deleteApp: () => r<void>("DELETE", `${base}/app`),
    sites: () => r<IptvSite[]>("GET", `${base}/sites`),
    saveSite: (s: Pick<IptvSite, "subscriberId" | "networks" | "autoEnable" | "welcome">) => r<IptvSite>("PUT", `${base}/sites/${s.subscriberId}`, s),
    siteKey: () => r<{ publicKey: string; keyId: string }>("GET", `${base}/site-key`),
    saveSiteKey: (privateKey: string) => r<{ publicKey: string; keyId: string }>("PUT", `${base}/site-key`, { privateKey }),
    /** The catalog file: categories, channels, bouquets, packages and logos with their pictures. Admins only. */
    exportCatalog: () => r<CatalogFile>("GET", `${base}/catalog/export`, undefined, 120_000),
    importCatalog: (file: unknown, o: { replace: boolean; dryRun: boolean; byName: boolean; packages: boolean }) =>
      r<CatalogReport>("POST", `${base}/catalog/import?mode=${o.replace ? "replace" : "merge"}&dryRun=${o.dryRun ? 1 : 0}&byName=${o.byName ? 1 : 0}&packages=${o.packages ? 1 : 0}${o.replace && !o.dryRun ? "&confirm=1" : ""}`, file, 300_000),
    importLines: (data: string, dryRun: boolean, map?: Record<string, string>, format?: "sql" | "csv") =>
      r<IptvImportReport>("POST", `${base}/import`, { data, dryRun, ...(map ? { map } : {}), ...(format ? { format } : {}) }, 120_000),
  };
}

export type IptvApi = ReturnType<typeof iptvApi>;
