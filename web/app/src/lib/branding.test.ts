import { describe, expect, it } from "vitest";

import i18n from "@/i18n";

import { applyName, brandStyle, logoURL } from "./branding";

describe("brandStyle", () => {
  it.each([
    [{}, ""],
    [{ accent: "#0b5394" }, ":root{--primary:#0b5394;--ring:#0b5394}"],
    [{ accent: "#0b5394", accentDark: "#6fa8dc" }, ":root{--primary:#0b5394;--ring:#0b5394}.dark{--primary:#6fa8dc;--ring:#6fa8dc}"],
    // Never anything but a colour, whatever comes.
    [{ accent: "red", accentDark: "#fff}body{display:none" }, ""],
  ])("%j", (b, css) => expect(brandStyle(b)).toBe(css));
});

describe("applyName", () => {
  it("names the instance in the strings, kipitid's own when unnamed", () => {
    applyName("Acme ID");
    expect(i18n.t("auth.signOutTitle")).toBe("Sign out of Acme ID?");
    applyName("");
    expect(i18n.t("auth.signOutTitle")).toBe("Sign out of kipitid?");
  });
});

describe("logoURL", () => {
  it.each([
    [{}, "/logo.svg"],
    [{ logo: "ab12" }, "/api/branding/logo?v=ab12"],
  ])("%j", (b, url) => expect(logoURL(b)).toBe(url));
});
