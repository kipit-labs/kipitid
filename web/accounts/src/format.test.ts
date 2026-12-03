import { describe, expect, it } from "vitest";

import { formatDate, formatDateTime, formatRelative } from "./format.js";

describe("formatRelative", () => {
  const now = Date.parse("2026-11-29T12:00:00Z");
  it.each([
    ["2026-11-29T11:59:30Z", "just now"],
    ["2026-11-29T11:55:00Z", "5 minutes ago"],
    ["2026-11-29T09:00:00Z", "3 hours ago"],
    ["2026-11-28T12:00:00Z", "yesterday"],
    ["2026-11-01T12:00:00Z", "4 weeks ago"],
  ])("%s", (iso, want) => {
    expect(formatRelative(iso, "en", "just now", now)).toBe(want);
  });

  it("follows the language", () => {
    expect(formatRelative("2026-11-29T11:55:00Z", "fr", "à l'instant", now)).toBe("il y a 5 minutes");
    expect(formatDateTime("2026-11-29T12:00:00Z", "fr")).toMatch(/2026/);
    expect(formatDate("2026-11-29T12:00:00Z", "fr")).toBe("29 nov. 2026");
    expect(formatDate("2026-11-29T12:00:00Z", "en")).toBe("Nov 29, 2026");
  });
});
