import { describe, expect, it } from "vitest";

import i18n from "@/i18n";

import { formatDate, formatDateTime, formatRelative } from "./format";

describe("formatRelative", () => {
  const now = Date.parse("2026-11-29T12:00:00Z");
  it.each([
    ["2026-11-29T11:59:30Z", "just now"],
    ["2026-11-29T11:55:00Z", "5 minutes ago"],
    ["2026-11-29T09:00:00Z", "3 hours ago"],
    ["2026-11-28T12:00:00Z", "yesterday"],
    ["2026-11-01T12:00:00Z", "4 weeks ago"],
  ])("%s", (iso, want) => {
    void i18n.changeLanguage("en");
    expect(formatRelative(iso, now)).toBe(want);
  });

  it("follows the language", () => {
    void i18n.changeLanguage("fr");
    expect(formatRelative("2026-11-29T11:55:00Z", now)).toBe("il y a 5 minutes");
    expect(formatDateTime("2026-11-29T12:00:00Z")).toMatch(/2026/);
    expect(formatDate("2026-11-29T12:00:00Z")).toBe("29 nov. 2026");
    void i18n.changeLanguage("en");
    expect(formatDate("2026-11-29T12:00:00Z")).toBe("Nov 29, 2026");
  });
});
