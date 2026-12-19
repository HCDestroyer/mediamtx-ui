// The TV apps (Nodo TV served by Nodo, and the LG/Samsung launcher) run on 2020 TVs whose browser is Chrome 68.
// A newer piece of syntax or a newer built-in breaks the whole page there, and no desktop browser shows it. This test
// reads the scripts as a parser does (the one Vite already brings) and fails on what Chrome 68 lacks.
import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { parseAst } from "rolldown/parseAst";
import { describe, expect, it } from "vitest";

const FILES = ["agent/modules/iptv/tv/tv.js", "agent/modules/iptv/tv/qrcode.js", "tv-apps/launcher/launcher.js"];

// Built-ins added after Chrome 68, called as methods or read as names.
const METHODS: Record<string, string> = {
  flat: "Array.prototype.flat (Chrome 69)",
  flatMap: "Array.prototype.flatMap (Chrome 69)",
  fromEntries: "Object.fromEntries (Chrome 73)",
  matchAll: "String.prototype.matchAll (Chrome 73)",
  replaceAll: "String.prototype.replaceAll (Chrome 85)",
  allSettled: "Promise.allSettled (Chrome 76)",
  any: "Promise.any (Chrome 85)",
  at: ".at() (Chrome 92)",
  hasOwn: "Object.hasOwn (Chrome 93)",
  findLast: "findLast (Chrome 97)",
  findLastIndex: "findLastIndex (Chrome 97)",
  toSorted: "toSorted (Chrome 110)",
  toReversed: "toReversed (Chrome 110)",
};
const NAMES: Record<string, string> = {
  globalThis: "globalThis (Chrome 71)",
  structuredClone: "structuredClone (Chrome 98)",
  queueMicrotask: "queueMicrotask (Chrome 71)",
};

const own = (o: Record<string, string>, k: string): string => (Object.prototype.hasOwnProperty.call(o, k) ? (o[k] ?? "") : "");

type Node = { type: string; start: number; [k: string]: unknown };
const isNode = (v: unknown): v is Node => !!v && typeof v === "object" && typeof (v as Node).type === "string";

function problems(file: string, text = readFileSync(resolve(__dirname, "../..", file), "utf8")): string[] {
  const out: string[] = [];
  const at = (n: Node, what: string) => out.push(`${file}:${text.slice(0, n.start).split("\n").length} ${what}`);
  const visit = (n: Node, parent: Node | null, depth: number) => {
    switch (n.type) {
      case "ChainExpression":
        at(n, "?. (Chrome 80)");
        break;
      case "LogicalExpression":
        if (n.operator === "??") at(n, "?? (Chrome 80)");
        break;
      case "AssignmentExpression":
        if (n.operator === "??=" || n.operator === "||=" || n.operator === "&&=") at(n, "??= ||= &&= (Chrome 85)");
        break;
      case "PropertyDefinition":
        at(n, "class field (Chrome 72)");
        break;
      case "PrivateIdentifier":
        at(n, "#private (Chrome 74)");
        break;
      case "StaticBlock":
        at(n, "static block (Chrome 94)");
        break;
      case "Literal":
        if (typeof n.bigint === "string") at(n, "BigInt literal");
        else if (typeof n.value === "number" && String(n.raw).includes("_")) at(n, "numeric separator (Chrome 75)");
        else if (n.regex && /[dv]/.test((n.regex as { flags: string }).flags)) at(n, "regex flag d or v");
        break;
      case "AwaitExpression":
        if (depth === 0) at(n, "top-level await");
        break;
      case "CallExpression": {
        const c = n.callee as Node;
        const name = c.type === "MemberExpression" && !c.computed ? (c.property as { name: string }).name : "";
        if (own(METHODS, name)) at(c, own(METHODS, name));
        break;
      }
      case "Identifier": {
        const name = n.name as string;
        const asProperty = parent?.type === "MemberExpression" && parent.property === n && !parent.computed;
        const asKey = parent?.type === "Property" && parent.key === n && !parent.computed;
        if (own(NAMES, name) && !asProperty && !asKey) at(n, own(NAMES, name));
        break;
      }
    }
    const inner = /Function/.test(n.type) ? depth + 1 : depth;
    for (const [k, v] of Object.entries(n)) {
      if (k === "type") continue;
      if (Array.isArray(v)) v.forEach((c) => isNode(c) && visit(c, n, inner));
      else if (isNode(v)) visit(v, n, inner);
    }
  };
  visit(parseAst(text, { lang: "js" }) as unknown as Node, null, 0);
  return out;
}

describe("TV apps run on Chrome 68 (2020 LG and Samsung TVs)", () => {
  for (const f of FILES) {
    it(f, () => expect(problems(f)).toEqual([]));
  }

  it("catches what Chrome 68 lacks, and leaves the rest", () => {
    const bad = "a?.b;\na ?? b;\nx.flat();\n[].at(-1);\nglobalThis.y = 1;\nclass K { f = 1 }\nvar n = 1_000;\nx ||= 2;";
    expect(problems("x.js", bad).map((p) => p.replace(/ \(.*$/, ""))).toEqual([
      "x.js:1 ?.", "x.js:2 ??", "x.js:3 Array.prototype.flat", "x.js:4 .at()", "x.js:5 globalThis",
      "x.js:6 class field", "x.js:7 numeric separator", "x.js:8 ??= ||= &&=",
    ]);
    const fine = "var a = { at: 1, flat: true, globalThis: 0 }; a.at; a.toString(); String(constructor); a.globalThis; s.replace(/x/g, 'y'); async function f() { await g(); } let o = { ...p };";
    expect(problems("y.js", fine)).toEqual([]);
  });
});
