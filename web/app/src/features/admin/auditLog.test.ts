import { describe, expect, it } from "vitest";

import i18n from "@/i18n";
import { auditCategories, type AuditEvent } from "@/lib/api";
import en from "@/locales/en.json";

import { activeFilters, alarming, apiQuery, byDay, describeDetail, noFilters, readFilters, writeFilters } from "./auditLog";

describe("auditCategories", () => {
  it("holds every kind the server logs, once", () => {
    const kinds = Object.values(auditCategories).flat();
    expect([...kinds].sort()).toEqual(Object.keys(en.audit.kinds).sort());
  });
});

describe("filters in the query string", () => {
  it("reads what it wrote", () => {
    const f = { ...noFilters, kind: ["banned" as const, "locked" as const], email: "ana@b.c", from: "2026-11-01", q: "50%" };
    expect(writeFilters(f).toString()).toBe("kind=banned%2Clocked&email=ana%40b.c&from=2026-11-01&q=50%25");
    expect(readFilters(writeFilters(f))).toEqual(f);
  });

  it("drops what it can't use", () => {
    expect(readFilters(new URLSearchParams("kind=banned,nope&from=yesterday&to=2026-11-31x&ip=%20"))).toEqual({ ...noFilters, kind: ["banned"] });
  });

  it("counts the filters on, Alarming only as one", () => {
    expect(activeFilters(noFilters)).toBe(0);
    expect(activeFilters({ ...noFilters, kind: [...alarming], ip: "192.0.2.1" })).toBe(2);
    expect(activeFilters({ ...noFilters, kind: ["banned", "locked"] })).toBe(2);
  });

  it("asks the server for whole local days", () => {
    const q = apiQuery({ ...noFilters, from: "2026-11-01", to: "2026-11-02", ip: "192.0.2.1" }, "01ABC");
    expect(q.get("from")).toBe(new Date(2026, 10, 1).toISOString());
    expect(q.get("to")).toBe(new Date(2026, 10, 3, 0, 0, 0, -1).toISOString());
    expect(q.get("ip")).toBe("192.0.2.1");
    expect(q.get("before")).toBe("01ABC");
    expect(apiQuery(noFilters, "").toString()).toBe("");
  });
});

describe("describeDetail", () => {
  const event = (kind: AuditEvent["kind"], detail?: string): AuditEvent => ({ id: "1", at: "", kind, email: "", ip: "", userAgent: "", detail });
  it.each([
    [event("sign_in", "pwd otp mfa"), "Password + authenticator code"],
    [event("sign_in", "swk"), "Synced passkey"],
    [event("sign_in", "hwk mfa"), "Passkey on a device"],
    [event("sign_in", "ext Pocket ID"), "With Pocket ID"],
    [event("step_up", "otp"), "Authenticator code"],
    [event("sign_in_pending", "reset"), "Reset link"],
    [event("sign_in_pending", "ext"), "Provider"],
    [event("sign_in_failed", "passkey"), "Passkey"],
    [event("sign_in", "pwd future"), "Password + future"],
    [event("banned", "pwd spam"), "pwd spam"],
    [event("sign_in"), ""],
  ])("%o", (e, want) => {
    void i18n.changeLanguage("en");
    expect(describeDetail(e, i18n.t)).toBe(want);
  });

  it("follows the language", () => {
    void i18n.changeLanguage("fr");
    expect(describeDetail(event("sign_in", "pwd otp mfa"), i18n.t)).toBe("Mot de passe + code d'authentification");
    void i18n.changeLanguage("en");
  });
});

describe("byDay", () => {
  it("groups events by their local day, in order", () => {
    const at = (d: number, h: number) => new Date(2026, 10, d, h).toISOString();
    const evs = [at(29, 23), at(29, 1), at(28, 12), at(20, 0)].map((a, i) => ({ id: `${i}`, at: a }) as AuditEvent);
    expect(byDay(evs).map((g) => [g.day.getDate(), g.events.map((e) => e.id).join("")])).toEqual([
      [29, "01"],
      [28, "2"],
      [20, "3"],
    ]);
  });
});
