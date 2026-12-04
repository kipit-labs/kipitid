import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, it } from "vitest";

import * as http from "../http.gen.js";
import * as wire from "../types.gen.js";
import { en } from "./en.js";
import { fr } from "./fr.js";

type Catalog = { [key: string]: string | Catalog };

/** Every leaf as a dotted path, with its interpolated variables. */
function leaves(catalog: Catalog, prefix = ""): Map<string, string[]> {
  const out = new Map<string, string[]>();
  for (const [key, value] of Object.entries(catalog)) {
    const path = prefix ? `${prefix}.${key}` : key;
    if (typeof value === "string") out.set(path, [...value.matchAll(/\{\{\s*(\w+)/g)].map((m) => m[1]).sort());
    else for (const [k, v] of leaves(value, path)) out.set(k, v);
  }
  return out;
}

const pluralBase = (key: string) => key.replace(/_(zero|one|two|few|many|other)$/, "");
const src = join(import.meta.dirname, "..");
const english = leaves(en);
const french = leaves(fr);
const exists = (key: string) => english.has(key) || english.has(`${key}_one`);

/** The package's source files but the tests, by path. */
function* sources(): Generator<[string, string]> {
  for (const file of readdirSync(src, { recursive: true, encoding: "utf8" }))
    if (/\.tsx?$/.test(file) && !file.includes(".test.")) yield [file, readFileSync(join(src, file), "utf8")];
}

/** The keys t("...") asks for. */
const keysAskedFor = (source: string) => [...source.matchAll(/\bt\(\s*"([\w.]+)"/g)].map((m) => m[1]);

/** The lines calling t() with anything but a string literal first, unless marked i18n-dynamic. */
const dynamicCalls = (source: string) => source.split("\n").filter((line) => /\bt\(\s*[^"\s)]/.test(line) && !line.includes("i18n-dynamic"));

describe("accounts catalogs", () => {
  it("has every English key in French, and nothing more", () => {
    expect([...english.keys()].filter((k) => !french.has(k))).toEqual([]);
    const bases = new Set([...english.keys()].map(pluralBase));
    expect([...french.keys()].filter((k) => !english.has(k) && !bases.has(pluralBase(k)))).toEqual([]);
  });

  it("has the French _many plural wherever there is an _other", () => {
    const missing = [...french.keys()]
      .filter((k) => k.endsWith("_other"))
      .map((k) => k.replace(/_other$/, "_many"))
      .filter((k) => !french.has(k));
    expect(missing).toEqual([]);
  });

  it("uses the same variables in both languages", () => {
    const vars = (k: string) => english.get(k) ?? english.get(k.replace(/_many$/, "_other"));
    expect([...french].filter(([k, v]) => vars(k)?.join() !== v.join()).map(([k]) => k)).toEqual([]);
  });

  it("translates every error code of the Go module and its routes", () => {
    // The Code* consts of accounts/wire.go and accounts/accountshttp/wire.go, generated.
    const codes = Object.entries({ ...wire, ...http }).flatMap(([name, value]) => (name.startsWith("Code") ? [String(value)] : []));
    expect(codes.length).toBeGreaterThan(0);
    expect(codes.filter((c) => !english.has(`errors.${c}`) || !french.has(`errors.${c}`))).toEqual([]);
  });

  it("translates every error code of the client module, which the apps send the sign-in page (?external_error=)", () => {
    // client.Codes are its Err*'s codes, set as Code: "…" in client/client.go.
    const client = readFileSync(join(src, "../../../client/client.go"), "utf8");
    const codes = [...client.matchAll(/\bCode:\s*"(\w+)"/g)].map((m) => m[1]);
    expect(codes.length).toBeGreaterThan(0);
    expect(codes.filter((c) => !english.has(`errors.${c}`) || !french.has(`errors.${c}`))).toEqual([]);
  });

  it("has every key the code asks for", () => {
    const missing: string[] = [];
    for (const [file, source] of sources()) for (const key of keysAskedFor(source)) if (!exists(key)) missing.push(`${file}: ${key}`);
    expect(missing).toEqual([]);
  });

  it("asks for every key by its literal name", () => {
    // A key built at run time (a ternary or a template inside t()) escapes the check above: write cond ? t("a") : t("b").
    const dynamic = [...sources()].flatMap(([file, source]) => dynamicCalls(source).map((line) => `${file}: ${line}`));
    expect(dynamic).toEqual([]);
  });

  it("catches a renamed key, a ternary inside t() too", () => {
    const signIn = readFileSync(join(src, "signin/sign-in.tsx"), "utf8");
    const renamed = signIn.replace('t("auth.loginSubtitlePasskey")', 't("auth.loginSubtitlePasskeyRenamed")');
    expect(renamed).not.toBe(signIn);
    expect(keysAskedFor(renamed).filter((k) => !exists(k))).toEqual(["auth.loginSubtitlePasskeyRenamed"]);
    expect(dynamicCalls('t(passwordsOff ? "auth.loginSubtitlePasskey" : "auth.loginSubtitle")')).toHaveLength(1);
  });
});
