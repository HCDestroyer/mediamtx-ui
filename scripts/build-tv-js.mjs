#!/usr/bin/env node
// Writes agent/modules/iptv/tv/tv.js, the Nodo TV web app, from its pieces in agent/modules/iptv/tvsrc/: every
// *.js file there, in file-name order, concatenated as is. tv.js stays one file because the agent serves it and the
// TV apps package it that way to old TV browsers, with no build step on their side.
//
//   node scripts/build-tv-js.mjs          write tv.js
//   node scripts/build-tv-js.mjs --check  exit 1 when tv.js is not what the pieces make
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const srcDir = path.join(root, "agent", "modules", "iptv", "tvsrc");
const out = path.join(root, "agent", "modules", "iptv", "tv", "tv.js");

const pieces = fs
  .readdirSync(srcDir)
  .filter((name) => name.endsWith(".js"))
  .sort((a, b) => (a < b ? -1 : a > b ? 1 : 0));
if (pieces.length === 0) {
  console.error("build-tv-js: no pieces in " + srcDir);
  process.exit(1);
}
const built = Buffer.concat(pieces.map((name) => fs.readFileSync(path.join(srcDir, name))));

if (process.argv.includes("--check")) {
  const current = fs.existsSync(out) ? fs.readFileSync(out) : Buffer.alloc(0);
  // Compared with LF line ends: a Windows checkout (core.autocrlf) may hold some files with CRLF.
  const lf = (b) => b.toString("utf8").replace(/\r\n/g, "\n");
  if (lf(current) !== lf(built)) {
    console.error("build-tv-js: tv.js is out of date with tvsrc/; run: node scripts/build-tv-js.mjs");
    process.exit(1);
  }
  console.log("build-tv-js: tv.js matches the " + pieces.length + " pieces in tvsrc/");
} else {
  fs.writeFileSync(out, built);
  console.log("build-tv-js: wrote tv.js from " + pieces.length + " pieces (" + built.length + " bytes)");
}
