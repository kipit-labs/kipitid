import { expect, it } from "vitest";

import i18n from "@/i18n";

import { formatDateTime } from "./format";

it("formats a date and time in the language", () => {
  void i18n.changeLanguage("fr");
  expect(formatDateTime("2026-11-29T12:00:00Z")).toMatch(/^29 nov\. 2026/);
  void i18n.changeLanguage("en");
  expect(formatDateTime("2026-11-29T12:00:00Z")).toMatch(/^Nov 29, 2026/);
});
