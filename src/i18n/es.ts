import { app, home, appearance, crash, signIn, states, common, nav, network, connection, probeFailure, probeFailureShort, serverSelector, notFound } from "./es/app";
import { channels, detail, edit, transcode, del, forward, unsaved } from "./es/channels";
import { routes } from "./es/routes";
import { connections, entry, connect, servers, addressOptions } from "./es/connections";
import { services, astraImport, agentAccount } from "./es/services";
import { play, system, binaries, config, help, nodeName, settings } from "./es/system";
import { videos } from "./es/videos";
import { slate, tunnels, nodeConfig, auth, twoFactor, confirmPassword, account, profile } from "./es/node";
import { softcam, multicast, satellite, inputPids } from "./es/sources";
import { iptv } from "./es/iptv";
import { resellers, users, audit } from "./es/admin";
import { svc } from "./es/svc";
import { radio } from "./es/radio";
import { bonded } from "./es/bonded";
import { restreamStudio } from "./es/restreamStudio";
import { restream } from "./es/restream";
import { licenses } from "./es/licenses";
import { landing } from "./es/landing";

/**
 * All user-facing text lives here so the UI can be translated later.
 * Keep keys grouped by screen; use `fmt` for interpolation.
 * The groups live in ./es/ (one file per family of screens); this file only composes them.
 */
export const es = {
  app,
  home,
  appearance,
  crash,
  signIn,
  states,
  common,
  nav,
  network,
  connection,
  probeFailure,
  probeFailureShort,
  serverSelector,
  channels,
  detail,
  routes,
  edit,
  transcode,
  del,
  forward,
  unsaved,
  connections,
  entry,
  connect,
  servers,
  services,
  astraImport,
  agentAccount,
  play,
  system,
  binaries,
  config,
  help,
  nodeName,
  settings,
  slate,
  videos,
  tunnels,
  nodeConfig,
  auth,
  twoFactor,
  confirmPassword,
  account,
  profile,
  softcam,
  multicast,
  iptv,
  satellite,
  resellers,
  users,
  audit,
  notFound,
  inputPids,
  addressOptions,
  svc,
  radio,
  restream,
  bonded,
  restreamStudio,
  licenses,
  landing,
} as const;

export const t = es;

/** Replaces `{key}` placeholders. */
export function fmt(template: string, values: Record<string, string | number>): string {
  return template.replace(/\{(\w+)\}/g, (_, key: string) => String(values[key] ?? ""));
}
