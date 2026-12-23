import type { TFunction } from "i18next";

import type { AuditEvent, AuditKind } from "../types.gen.js";

/** The filters of the audit log as the page's query string holds them; from and to are local days (YYYY-MM-DD). */
export type AuditFilters = { kind: AuditKind[]; email: string; actor: string; ip: string; from: string; to: string; q: string };

export const noFilters: AuditFilters = { kind: [], email: "", actor: "", ip: "", from: "", to: "", q: "" };

const textFilters = ["email", "actor", "ip", "from", "to", "q"] as const;
const isDay = (s: string) => /^\d{4}-\d{2}-\d{2}$/.test(s) && !Number.isNaN(new Date(`${s}T00:00:00`).getTime());

/** The filters in params, without what the server would refuse (a kind it doesn't know, a day that isn't one). */
export function readFilters(params: URLSearchParams, known: readonly AuditKind[]): AuditFilters {
  const f = { ...noFilters };
  for (const k of textFilters) f[k] = params.get(k)?.trim() ?? "";
  for (const k of ["from", "to"] as const) if (!isDay(f[k])) f[k] = "";
  f.kind = (params.get("kind") ?? "").split(",").filter((k) => known.includes(k));
  return f;
}

/** The query string for f, with only the filters set. */
export function writeFilters(f: AuditFilters): URLSearchParams {
  const params = new URLSearchParams();
  if (f.kind.length) params.set("kind", f.kind.join(","));
  for (const k of textFilters) if (f[k]) params.set(k, f[k]);
  return params;
}

export const isAlarmingOnly = (kinds: AuditKind[], alarming: readonly AuditKind[]) => kinds.length === alarming.length && alarming.every((k) => kinds.includes(k));

/** How many filters are on, as their chips show them: "Alarming only" is one. */
export const countFilters = (f: AuditFilters, alarming: readonly AuditKind[]) => (isAlarmingOnly(f.kind, alarming) ? 1 : f.kind.length) + textFilters.filter((k) => f[k]).length;

/** What to ask the server for: f, its days as their first and last instant here, and the page after before. */
export function apiQuery(f: AuditFilters, before: string): URLSearchParams {
  const params = writeFilters(f);
  if (f.from) params.set("from", new Date(`${f.from}T00:00:00`).toISOString());
  if (f.to) params.set("to", new Date(`${f.to}T23:59:59.999`).toISOString());
  if (before) params.set("before", before);
  return params;
}

// The kinds whose detail is how someone signed in: amr values (RFC 8176), "ext <provider>", "reset" or "passkey".
const signIns = new Set<AuditKind>(["sign_in", "step_up", "sign_in_pending", "sign_in_failed"]);
const methodsIn = (t: TFunction): Record<string, string> => ({
  pwd: t("audit.methods.pwd"),
  otp: t("audit.methods.otp"),
  hwk: t("audit.methods.hwk"),
  swk: t("audit.methods.swk"),
  ext: t("audit.methods.ext"),
  reset: t("audit.methods.reset"),
  passkey: t("audit.methods.passkey"),
});

/** An event's detail in words: how a sign-in went, translated; anything else (a ban reason, a group) as logged. */
export function describeDetail(e: AuditEvent, t: TFunction): string {
  const detail = e.detail ?? "";
  if (!signIns.has(e.kind) || !detail) return detail;
  if (detail.startsWith("ext ")) return capitalize(t("audit.methods.with", { name: detail.slice(4) }));
  const methods = methodsIn(t);
  const words = detail
    .split(" ")
    .filter((w) => w !== "mfa") // it says a second factor passed, which the others show
    .map((w) => methods[w] ?? w);
  return capitalize(words.join(" + "));
}

const capitalize = (s: string) => s.charAt(0).toUpperCase() + s.slice(1);

/** events, newest first, split by the local day they happened on. */
export function byDay(events: AuditEvent[]): { day: Date; events: AuditEvent[] }[] {
  const out: { day: Date; events: AuditEvent[] }[] = [];
  for (const e of events) {
    const at = new Date(e.at);
    const day = new Date(at.getFullYear(), at.getMonth(), at.getDate());
    const last = out[out.length - 1];
    if (last?.day.getTime() === day.getTime()) last.events.push(e);
    else out.push({ day, events: [e] });
  }
  return out;
}
